package service

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/rom/timetracker/internal/auth"
	"github.com/rom/timetracker/internal/domain"
	"github.com/rom/timetracker/internal/store"
)

// StartTimer begins a new running entry on an assignment.
//
// It deliberately does not stop anything else. Several timers may run at once,
// because work genuinely happens in parallel - a build running for one client
// while a meeting for another is under way. See docs/adr/0004-concurrent-timers.md.
func (s *Service) StartTimer(ctx context.Context, assignmentID int64, note string) (domain.TimeEntry, error) {
	actor, err := auth.MustUser(ctx)
	if err != nil {
		return domain.TimeEntry{}, err
	}

	assignment, err := s.db.GetAssignment(ctx, assignmentID)
	if err != nil {
		return domain.TimeEntry{}, err
	}
	if assignment.Archived() {
		return domain.TimeEntry{}, fmt.Errorf("%w: %q has been archived", ErrValidation, assignment.Name)
	}

	if err := s.authz.Can(ctx, auth.ActionCreate, auth.Resource{
		Type: "time_entry", OwnerID: actor.ID,
		ProjectID: assignment.ProjectID, CustomerID: assignment.CustomerID,
	}); err != nil {
		return domain.TimeEntry{}, err
	}
	// A timer started now lands in the current week, so a locked week refuses it
	// like any other new time. Catching it here rather than at Stop means the
	// person is told before they work rather than after.
	if err := s.checkPeriodOpen(ctx, actor.ID, s.now()); err != nil {
		return domain.TimeEntry{}, err
	}
	// And the same for a weekend the instance does not work. Told at the start
	// for the same reason: refusing at Stop would be refusing after the fact,
	// with an hour of work already done and nowhere to put it.
	if err := s.checkWeekendAllowed(ctx, actor.ID, s.now()); err != nil {
		return domain.TimeEntry{}, err
	}

	entry := domain.TimeEntry{
		UserID:       actor.ID,
		EnteredBy:    actor.ID,
		AssignmentID: assignmentID,
		StartedAt:    s.now(),
		Note:         note,
		Billable:     assignment.BillableDefault,
		Status:       domain.StatusConfirmed,
		TimeZone:     userZone(actor),
	}
	if err := entry.Validate(); err != nil {
		return domain.TimeEntry{}, err
	}

	var created domain.TimeEntry
	err = s.db.InTx(ctx, func(tx *sql.Tx) error {
		var txErr error
		if created, txErr = createEntryTx(ctx, tx, entry); txErr != nil {
			return txErr
		}
		return s.audit(ctx, tx, "time_entry.start", "time_entry", created.ID, 0, map[string]any{
			"assignment": assignment.Label(),
			"started_at": created.StartedAt,
		})
	})
	if err != nil {
		return domain.TimeEntry{}, err
	}

	s.auditLog(ctx, "time_entry.start", "time_entry", created.ID)
	return s.db.GetEntry(ctx, created.ID)
}

// StopTimer stops a running entry and computes its duration.
//
// Stopping is idempotent: a double-click, or two browser tabs racing, results in
// one stop and one duration. The conditional update in the store is what makes
// that true; here we simply report the already-stopped entry rather than treating
// it as an error the user has to understand.
func (s *Service) StopTimer(ctx context.Context, entryID int64) (domain.TimeEntry, error) {
	entry, err := s.db.GetEntry(ctx, entryID)
	if err != nil {
		return domain.TimeEntry{}, err
	}
	if err := s.canModify(ctx, entry); err != nil {
		return domain.TimeEntry{}, notFoundFor(err)
	}
	if !entry.Running() {
		return entry, nil
	}
	// A timer started before the week was submitted would otherwise add its
	// hours to a locked week when it stopped.
	if err := s.checkPeriodOpen(ctx, entry.UserID, entry.StartedAt); err != nil {
		return domain.TimeEntry{}, err
	}

	endedAt := s.now()
	seconds := domain.SecondsBetween(entry.StartedAt, endedAt)
	clamped := seconds < 0
	if clamped {
		// The clock moved backwards, or the entry was edited to start in the
		// future. Recording a negative duration would poison every total, so
		// clamp and flag it for a human instead.
		//
		// The flag is the half that was missing. A zero-second entry on a day
		// somebody worked is not a plausible record, and the clamp made it look
		// like one: the only way to find out that an hour had gone missing was
		// to notice the day was short. It is flagged below with the long-timer
		// case, which keeps it out of totals until a human says what the
		// interval should have been.
		seconds = 0
	}

	settings, err := s.db.GetSettings(ctx)
	if err != nil {
		return domain.TimeEntry{}, err
	}

	// Resolve the rate and rounding rule now, while stopping, and store the
	// result on the entry. Doing it here rather than at report time is what
	// makes an invoiced figure stable against a later rate change.
	billed := entry
	billed.DurationSeconds = seconds
	if err := s.applyBillingTo(ctx, &billed); err != nil {
		return domain.TimeEntry{}, err
	}
	snapshot := store.BillingSnapshot{
		RoundingRule:    billed.RoundingRuleApplied,
		BillableSeconds: billed.BillableSeconds,
		RateMinor:       billed.RateMinor,
		AmountMinor:     billed.AmountMinor,
		Currency:        billed.Currency,
	}
	// A timer left running overnight is the dominant failure mode of any tracker.
	// Rather than silently billing it, mark it for review; flagged entries are
	// excluded from totals until a human resolves them. A clamped interval is
	// the other case: both are "this duration is not what was worked".
	tooLong := settings.MaxTimerSeconds > 0 && seconds > settings.MaxTimerSeconds
	flagged := tooLong || clamped

	err = s.db.InTx(ctx, func(tx *sql.Tx) error {
		stopped, txErr := store.StopEntryTx(ctx, tx, entryID, endedAt, seconds, snapshot)
		if txErr != nil {
			return txErr
		}
		if !stopped {
			// Another request stopped it between our read and our write. That is
			// a success, not a conflict - but we must not write an audit row for
			// a change we did not make.
			return nil
		}
		if flagged {
			if _, txErr = tx.ExecContext(ctx,
				`UPDATE time_entries SET flagged = 1 WHERE id = ?`, entryID); txErr != nil {
				return txErr
			}
		}
		return s.audit(ctx, tx, "time_entry.stop", "time_entry", entryID, 0, map[string]any{
			"duration_seconds": seconds,
			"billable_seconds": snapshot.BillableSeconds,
			"amount_minor":     snapshot.AmountMinor,
			"currency":         snapshot.Currency,
			"flagged":          flagged,
			// Why it was flagged, which is the difference between "this timer
			// ran for three days" and "this timer ended before it started".
			// The second needs the start time corrected and the first does not.
			"clamped": clamped,
		})
	})
	if err != nil {
		return domain.TimeEntry{}, err
	}

	s.auditLog(ctx, "time_entry.stop", "time_entry", entryID)
	return s.db.GetEntry(ctx, entryID)
}

// StopAllTimers stops every running timer for the acting user, for the
// end-of-day case where several were left going.
func (s *Service) StopAllTimers(ctx context.Context) (int, error) {
	actor, err := auth.MustUser(ctx)
	if err != nil {
		return 0, err
	}
	running, err := s.db.ListRunningEntries(ctx, actor.ID)
	if err != nil {
		return 0, err
	}
	stopped := 0
	for _, entry := range running {
		if _, err := s.StopTimer(ctx, entry.ID); err != nil {
			return stopped, err
		}
		stopped++
	}
	return stopped, nil
}

// EntryInput is the data a user supplies when creating or editing an entry by
// hand, as opposed to running a timer.
type EntryInput struct {
	AssignmentID int64
	StartedAt    time.Time
	// DurationSeconds is used when EndedAt is not given, which is the common case
	// for manual entry ("2h on the migration").
	DurationSeconds int64
	EndedAt         *time.Time
	Note            string
	Billable        bool
	// BillableFromAssignment ignores Billable and takes the answer from the
	// assignment's own default instead.
	//
	// A checkbox cannot say "I have no opinion": unticked and never-looked-at
	// arrive identically. The add form on Today has no assignment chosen when
	// it is drawn, so whatever it renders is a guess about an assignment the
	// person has not picked yet - and it guessed "billable" for years, which
	// put internal time into the Amount column of a client's export. The form
	// says so now, and the assignment that was actually chosen answers.
	//
	// The correction form does not set this: editing an entry is a statement
	// about that entry, and reverting it to the assignment's default on every
	// save would be a different feature.
	BillableFromAssignment bool
	// Kind is work, overtime or travel. Empty means work, so a caller that does
	// not know about kinds records ordinary work rather than nothing.
	Kind domain.EntryKind
	// Tags are the complete set for the entry: what is saved replaces what was
	// there, because the form shows every tag and a removed one has to go.
	Tags []string
	// OnBehalfOf, when set to another user, makes this a proxy proposal that
	// requires that user's confirmation before it counts.
	OnBehalfOf int64
}

// billableFor answers whether this time is chargeable.
//
// The assignment is the authority when the caller has not stated one, which is
// what the timer and quick-add have always done - this only gives the manual
// form the same answer.
func billableFor(in EntryInput, assignment domain.Assignment) bool {
	if in.BillableFromAssignment {
		return assignment.BillableDefault
	}
	return in.Billable
}

// CreateEntry records time that has already happened.
func (s *Service) CreateEntry(ctx context.Context, in EntryInput) (domain.TimeEntry, error) {
	entry, assignment, err := s.prepareEntry(ctx, in)
	if err != nil {
		return domain.TimeEntry{}, err
	}

	var created domain.TimeEntry
	err = s.db.InTx(ctx, func(tx *sql.Tx) error {
		var txErr error
		created, txErr = s.writeEntryTx(ctx, tx, entry, assignment)
		return txErr
	})
	if err != nil {
		return domain.TimeEntry{}, err
	}

	s.auditLog(ctx, "time_entry.create", "time_entry", created.ID)
	return s.db.GetEntry(ctx, created.ID)
}

// prepareEntry does everything CreateEntry does before it writes anything.
//
// Split out for the importers. A CSV or a calendar writes many entries at once
// and has to do it in one transaction - all of them or none - and that is only
// possible if the deciding is separable from the writing. Everything here reads
// or computes: resolve the actor and the subject, authorise, build the entry,
// validate it, refuse a week that has been submitted, price it.
//
// It is also where an importer's per-row refusals come from. A meeting that
// lands in a locked week is refused here, before the transaction opens, so an
// importer can skip that row and still write the rest atomically.
func (s *Service) prepareEntry(ctx context.Context, in EntryInput) (domain.TimeEntry, domain.Assignment, error) {
	actor, err := auth.MustUser(ctx)
	if err != nil {
		return domain.TimeEntry{}, domain.Assignment{}, err
	}

	assignment, err := s.db.GetAssignment(ctx, in.AssignmentID)
	if err != nil {
		return domain.TimeEntry{}, domain.Assignment{}, err
	}

	// Whose time is this? Time recorded for a colleague names a different
	// subject and asks a different permission.
	//
	// It counts at once. It did not until ADR-0041 superseded ADR-0005, which
	// held it pending until the subject accepted it: the comment that used to
	// be here said "time recorded in someone else's name does not count until
	// they accept it", and that is no longer the rule. What is kept is
	// everything that can be kept beside the new one - entered_by is stored
	// and shown on the entry, the audit row names both people, and the
	// subject is told on their own inbox. See
	// docs/adr/0041-time-recorded-for-a-colleague-counts-at-once.md for what
	// was given up and why.
	subjectID := actor.ID
	status := domain.StatusConfirmed
	action := auth.ActionCreate
	if in.OnBehalfOf != 0 && in.OnBehalfOf != actor.ID {
		subjectID = in.OnBehalfOf
		action = auth.ActionProxy
	}

	if err := s.authz.Can(ctx, action, auth.Resource{
		Type: "time_entry", OwnerID: subjectID,
		ProjectID: assignment.ProjectID, CustomerID: assignment.CustomerID,
	}); err != nil {
		return domain.TimeEntry{}, domain.Assignment{}, err
	}

	subject := actor
	if subjectID != actor.ID {
		if subject, err = s.db.GetUser(ctx, subjectID); err != nil {
			return domain.TimeEntry{}, domain.Assignment{}, err
		}
	}

	entry := domain.TimeEntry{
		UserID:       subjectID,
		EnteredBy:    actor.ID,
		AssignmentID: in.AssignmentID,
		StartedAt:    in.StartedAt,
		Note:         in.Note,
		Billable:     billableFor(in, assignment),
		Kind:         in.Kind,
		Tags:         in.Tags,
		Status:       status,
		// The entry's own zone decides which day it belongs to, so it is the
		// subject's zone rather than the reader's.
		TimeZone: userZone(subject),
	}
	applyEnd(&entry, in)

	if err := entry.Validate(); err != nil {
		return domain.TimeEntry{}, domain.Assignment{}, err
	}
	// Adding work to a week somebody has already declared finished would change
	// a figure that has been submitted or approved.
	if err := s.checkPeriodOpen(ctx, entry.UserID, entry.StartedAt); err != nil {
		return domain.TimeEntry{}, domain.Assignment{}, err
	}
	// New time landing on a weekend the instance does not work. Here rather
	// than in CreateEntry so that every way of making an entry is covered -
	// the quick add, a copied day, a routine, the CSV and calendar importers -
	// and so an importer can skip the row and still write the rest atomically.
	if err := s.checkWeekendAllowed(ctx, entry.UserID, entry.StartedAt); err != nil {
		return domain.TimeEntry{}, domain.Assignment{}, err
	}
	if err := s.applyBillingTo(ctx, &entry); err != nil {
		return domain.TimeEntry{}, domain.Assignment{}, err
	}
	return entry, assignment, nil
}

// writeEntryTx inserts a prepared entry and its audit row on the caller's
// transaction.
//
// The two are one statement pair by construction rather than by convention: a
// caller cannot write the entry without also being handed the audit write, which
// is what ASR-006 asks for. The operational log line is the caller's to emit,
// after the commit.
func (s *Service) writeEntryTx(ctx context.Context, tx *sql.Tx, entry domain.TimeEntry, assignment domain.Assignment) (domain.TimeEntry, error) {
	created, err := createEntryTx(ctx, tx, entry)
	if err != nil {
		return domain.TimeEntry{}, err
	}
	onBehalfOf := int64(0)
	if entry.IsProxy() {
		onBehalfOf = entry.UserID
	}
	err = s.audit(ctx, tx, "time_entry.create", "time_entry", created.ID, onBehalfOf, map[string]any{
		"assignment":       assignment.Label(),
		"duration_seconds": created.DurationSeconds,
		"status":           string(created.Status),
	})
	if err != nil {
		return domain.TimeEntry{}, err
	}
	return created, nil
}

// UpdateEntry saves an edit to an existing entry.
func (s *Service) UpdateEntry(ctx context.Context, entryID int64, in EntryInput) (domain.TimeEntry, error) {
	existing, err := s.db.GetEntry(ctx, entryID)
	if err != nil {
		return domain.TimeEntry{}, err
	}
	if err := s.canModify(ctx, existing); err != nil {
		return domain.TimeEntry{}, notFoundFor(err)
	}
	// Time that has been invoiced does not change under the invoice. The week
	// lock below is the same idea one step earlier in the chain.
	if err := s.checkNotBilled(ctx, existing); err != nil {
		return domain.TimeEntry{}, err
	}
	// Both weeks are checked, because an edit can move an entry between them:
	// taking an hour out of an approved week is as much a change to it as
	// editing one inside it.
	if err := s.checkPeriodOpen(ctx, existing.UserID, existing.StartedAt); err != nil {
		return domain.TimeEntry{}, err
	}
	if !in.StartedAt.IsZero() && !sameWeek(existing.StartedAt, in.StartedAt) {
		if err := s.checkPeriodOpen(ctx, existing.UserID, in.StartedAt); err != nil {
			return domain.TimeEntry{}, err
		}
	}
	// The weekend policy applies to where the entry is going, and only when it
	// is actually going somewhere. An entry that already sits on a Saturday
	// must stay editable - its note corrected, its assignment changed, and
	// above all its date moved to a working day - or turning the policy on
	// would freeze every weekend entry already recorded.
	if !in.StartedAt.IsZero() && !sameDay(existing.StartedAt, in.StartedAt) {
		if err := s.checkWeekendAllowed(ctx, existing.UserID, in.StartedAt); err != nil {
			return domain.TimeEntry{}, err
		}
	}

	assignment, err := s.db.GetAssignment(ctx, in.AssignmentID)
	if err != nil {
		return domain.TimeEntry{}, err
	}

	updated := existing
	updated.AssignmentID = in.AssignmentID
	updated.StartedAt = in.StartedAt
	updated.Note = in.Note
	updated.Billable = in.Billable
	updated.Kind = in.Kind
	updated.Tags = in.Tags
	// Editing an entry clears a review flag: a human has now looked at it, which
	// is exactly what the flag was asking for.
	updated.Flagged = false
	applyEnd(&updated, in)

	if err := updated.Validate(); err != nil {
		return domain.TimeEntry{}, err
	}
	// An edited duration or a changed assignment changes what the entry is
	// worth, so the snapshot is recomputed rather than left stale.
	if err := s.applyBillingTo(ctx, &updated); err != nil {
		return domain.TimeEntry{}, err
	}

	err = s.db.InTx(ctx, func(tx *sql.Tx) error {
		if txErr := updateEntryTx(ctx, tx, updated); txErr != nil {
			return txErr
		}
		// The audit detail records what actually changed rather than the whole
		// row, so the trail stays readable when someone is looking for the edit
		// that altered an invoiced figure.
		return s.audit(ctx, tx, "time_entry.update", "time_entry", entryID, 0,
			entryDiff(existing, updated, assignment.Label()))
	})
	if err != nil {
		return domain.TimeEntry{}, err
	}

	s.auditLog(ctx, "time_entry.update", "time_entry", entryID)
	return s.db.GetEntry(ctx, entryID)
}

// DeleteEntry removes an entry. The prior state is recorded in the audit trail,
// so a deletion is recoverable as information even though the row is gone.
func (s *Service) DeleteEntry(ctx context.Context, entryID int64) error {
	existing, err := s.db.GetEntry(ctx, entryID)
	if err != nil {
		return err
	}
	if err := s.canDelete(ctx, existing); err != nil {
		return notFoundFor(err)
	}
	// Deleting billed time is the sharper half of the same rule: the invoice
	// would then cover an hour that does not exist.
	if err := s.checkNotBilled(ctx, existing); err != nil {
		return err
	}
	if err := s.checkPeriodOpen(ctx, existing.UserID, existing.StartedAt); err != nil {
		return err
	}

	// Captured into the recycle bin before it goes, in the same transaction, so
	// a deletion is recoverable rather than merely recorded. The entry's tags
	// travel with it: an entry without its tags is not the entry that was
	// deleted.
	summary := fmt.Sprintf("%s · %s · %s",
		existing.AssignmentName,
		existing.StartedAt.Format("2006-01-02 15:04"),
		domain.FormatDuration(existing.DurationSeconds))
	if existing.Note != "" {
		summary += " · " + existing.Note
	}

	return s.binDeletion(ctx, "time_entry", entryID, existing.UserID, summary,
		[]store.Capture{
			{Table: "time_entries", Where: "id = ?", Args: []any{entryID}},
			{Table: "entry_tags", Where: "entry_id = ?", Args: []any{entryID}},
		},
		"time_entry.delete", "time_entry", map[string]any{
			"assignment":       existing.AssignmentName,
			"started_at":       existing.StartedAt,
			"duration_seconds": existing.DurationSeconds,
			"note":             existing.Note,
		},
		func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `DELETE FROM time_entries WHERE id = ?`, entryID)
			return err
		})
}

// Entry loads one entry, authorised.
func (s *Service) Entry(ctx context.Context, entryID int64) (domain.TimeEntry, error) {
	entry, err := s.db.GetEntry(ctx, entryID)
	if err != nil {
		return domain.TimeEntry{}, err
	}
	if err := s.authz.Can(ctx, auth.ActionView, entryResource(entry)); err != nil {
		return domain.TimeEntry{}, notFoundFor(err)
	}
	return s.narrowEntry(ctx, entry), nil
}

// EntryForEdit loads an entry for the correction form.
//
// Entry above asks whether the actor may read it, which a colleague on a shared
// project may and a client may over their own customer's work. The form submits
// to UpdateEntry, which asks whether they may change it - only the subject of
// the entry can. So the form was reachable by two people who could not save it,
// and for a client it also carried the whole instance's tag vocabulary in its
// datalist, which the projection strips from their entries on purpose.
//
// Unnarrowed, deliberately: a form whose fields were narrowed would write the
// narrowed values back on save. That is safe only because the check above has
// already established that the actor may change this record, which is the whole
// difference between this and Entry.
func (s *Service) EntryForEdit(ctx context.Context, entryID int64) (domain.TimeEntry, error) {
	entry, err := s.db.GetEntry(ctx, entryID)
	if err != nil {
		return domain.TimeEntry{}, err
	}
	if err := s.canModify(ctx, entry); err != nil {
		return domain.TimeEntry{}, notFoundFor(err)
	}
	return entry, nil
}

// RunningTimers returns every timer currently running for the acting user. The
// header renders this on every page, so losing track of a timer is hard.
func (s *Service) RunningTimers(ctx context.Context) ([]domain.TimeEntry, error) {
	actor, err := auth.MustUser(ctx)
	if err != nil {
		return nil, err
	}
	// clientResource rather than a bare owner, because a client's permission is
	// their customer and not the ownership of a record. Asked the ownership
	// question, the authoriser correctly refuses - and this is called by the
	// page shell, so every screen returned 403 to a client before it rendered
	// anything. A read-only portal that cannot open a page is not a portal.
	if err := s.authz.Can(ctx, auth.ActionView, clientResource(ctx, "time_entry")); err != nil {
		return nil, err
	}
	if actingAsClient(ctx) {
		// A client runs no timers: they may not start one. The header has
		// nothing to show them, and asking the database is a query with a known
		// answer on every page render.
		return nil, nil
	}
	entries, err := s.db.ListRunningEntries(ctx, actor.ID)
	if err != nil {
		return nil, err
	}
	// A client runs no timers, so this is empty for them. Narrowed regardless:
	// every path that can return an entry applies the projection, so the
	// guarantee holds by construction rather than by which filter happens to be
	// in the query today.
	return s.narrowEntries(ctx, entries), nil
}

// ------------------------------------------------------------------ helpers --

// canModify checks whether the actor may change an entry.
func (s *Service) canModify(ctx context.Context, entry domain.TimeEntry) error {
	return s.authz.Can(ctx, auth.ActionUpdate, entryResource(entry))
}

// canDelete checks whether the actor may remove an entry.
func (s *Service) canDelete(ctx context.Context, entry domain.TimeEntry) error {
	return s.authz.Can(ctx, auth.ActionDelete, entryResource(entry))
}

// entryResource describes an entry for an authorisation decision. OwnerID is the
// subject of the entry, not whoever typed it in, which is what stops a proxy
// author from retaining editing rights over someone else's confirmed time.
//
// The project and the customer are named too, which is what scopes a read of
// somebody else's entry. They were missing, and the authoriser permits a
// resource that names no project - correctly, for a global setting - so a
// member asking for a colleague's entry by id got it, with its note and its
// billing snapshot. The fields are on the entry for exactly this: see the
// "denormalised for display and for authorisation scoping" comment on
// domain.TimeEntry.
func entryResource(e domain.TimeEntry) auth.Resource {
	return auth.Resource{
		Type: "time_entry", ID: e.ID, OwnerID: e.UserID,
		ProjectID: e.ProjectID, CustomerID: e.CustomerID,
	}
}

// applyEnd fills in the end time and duration from whichever the caller supplied.
func applyEnd(entry *domain.TimeEntry, in EntryInput) {
	switch {
	case in.EndedAt != nil:
		end := *in.EndedAt
		entry.EndedAt = &end
		entry.DurationSeconds = domain.SecondsBetween(entry.StartedAt, end)
	case in.DurationSeconds > 0:
		end := entry.StartedAt.Add(time.Duration(in.DurationSeconds) * time.Second)
		entry.EndedAt = &end
		entry.DurationSeconds = in.DurationSeconds
	default:
		// Neither given: the entry is left running.
		entry.EndedAt = nil
		entry.DurationSeconds = 0
	}
}

// sameDay reports whether two instants fall on the same calendar day in UTC.
//
// Used to tell an edit that moves an entry from one that merely changes its
// note. The zone is UTC rather than the owner's, which makes it conservative in
// exactly the right direction: two instants that are the same day for the owner
// but straddle midnight in UTC are treated as a move and checked, whereas the
// reverse - calling a real move "unchanged" and skipping the check - cannot
// happen.
func sameDay(a, b time.Time) bool {
	return a.UTC().Truncate(24 * time.Hour).Equal(b.UTC().Truncate(24 * time.Hour))
}

// sameWeek reports whether two instants fall in the same ISO week.
//
// Used to avoid a second period lookup when an edit does not move the entry
// between weeks, which is the overwhelmingly common case.
func sameWeek(a, b time.Time) bool {
	yearA, weekA := a.ISOWeek()
	yearB, weekB := b.ISOWeek()
	return yearA == yearB && weekA == weekB
}

// userZone returns a user's IANA zone, defaulting to UTC. An empty zone would
// otherwise silently attribute entries to the wrong calendar day.
func userZone(u domain.User) string {
	if u.TimeZone == "" {
		return "UTC"
	}
	return u.TimeZone
}

// entryDiff builds the compact description of an edit for the audit trail,
// listing only the fields that actually changed.
func entryDiff(before, after domain.TimeEntry, assignmentLabel string) map[string]any {
	diff := map[string]any{}
	if before.AssignmentID != after.AssignmentID {
		diff["assignment"] = map[string]any{"from": before.AssignmentName, "to": assignmentLabel}
	}
	if !before.StartedAt.Equal(after.StartedAt) {
		diff["started_at"] = map[string]any{"from": before.StartedAt, "to": after.StartedAt}
	}
	if before.DurationSeconds != after.DurationSeconds {
		diff["duration_seconds"] = map[string]any{"from": before.DurationSeconds, "to": after.DurationSeconds}
	}
	if before.Note != after.Note {
		diff["note"] = map[string]any{"from": before.Note, "to": after.Note}
	}
	if before.Billable != after.Billable {
		diff["billable"] = map[string]any{"from": before.Billable, "to": after.Billable}
	}
	if before.Flagged != after.Flagged {
		diff["flagged"] = map[string]any{"from": before.Flagged, "to": after.Flagged}
	}
	return diff
}

// createEntryTx and updateEntryTx insert and update inside the caller's
// transaction, so a change and its audit row commit together.
//
// They delegate to the store rather than carrying their own SQL. They used to
// carry it, and the two copies drifted: a column added to the store's insert
// was silently missing from this one, so a field the application believed it was
// storing was not stored at all. Column knowledge belongs in exactly one
// package, and this is how the service reaches it without keeping a second copy.
func createEntryTx(ctx context.Context, tx *sql.Tx, e domain.TimeEntry) (domain.TimeEntry, error) {
	return store.CreateEntryWithTagsTx(ctx, tx, e)
}

func updateEntryTx(ctx context.Context, tx *sql.Tx, e domain.TimeEntry) error {
	return store.UpdateEntryWithTagsTx(ctx, tx, e)
}
