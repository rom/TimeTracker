package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rom/timetracker/internal/archive"
	"github.com/rom/timetracker/internal/auth"
	"github.com/rom/timetracker/internal/domain"
	"github.com/rom/timetracker/internal/store"
)

// Backup and restore.
//
// A backup is a single JSON file. Not a database copy: a copy of the SQLite file
// is opaque, cannot be partial, and cannot be restored into an instance that has
// moved on. JSON can be inspected, diffed, kept in version control if someone
// wants to, and merged rather than replacing everything.
//
// The decision that shapes restore: it **merges**. A record already present is
// skipped rather than duplicated, so restoring the same file twice is harmless
// and restoring an old backup does not delete newer work. The alternative -
// replace everything - turns a mistaken restore into data loss, which is exactly
// the situation someone reaching for a backup is already in.

// BackupFormatVersion identifies the shape of the file. Bumped only when a field
// changes meaning or disappears, never when one is added.
const BackupFormatVersion = 1

// Names inside the archive.
//
// A backup is now a zip holding the document plus every attachment in its
// original bytes. The reason is blunt: a receipt is the evidence behind a
// billed expense, and a "backup" that saved the row and left the photograph on
// a disk that has since died has saved the wrong half.
const (
	// ArchiveDocument is the JSON document, at the root so it is the first
	// thing anybody opening the archive sees.
	ArchiveDocument = "backup.json"
	// ArchiveAttachmentDir holds the blobs, named by content hash. The hash
	// rather than the original filename, for the same reason the blob store
	// uses it: two receipts called "scan.pdf" would otherwise collide, and a
	// filename from a user must never become a path component.
	ArchiveAttachmentDir = "attachments/"
	// ArchiveReadme explains the archive to somebody who opens it in five
	// years with no copy of this application to hand.
	ArchiveReadme = "README.txt"
)

// Backup is the file's contents.
type Backup struct {
	FormatVersion int       `json:"format_version"`
	CreatedAt     time.Time `json:"created_at"`
	// Application records which version wrote it, which matters when a restore
	// goes wrong months later.
	Application string `json:"application"`
	// Scope describes what was included, so a partial backup announces itself
	// rather than looking like a complete one that lost most of its data.
	Scope BackupScope `json:"scope"`

	Customers   []domain.Customer   `json:"customers"`
	Projects    []domain.Project    `json:"projects"`
	Assignments []domain.Assignment `json:"assignments"`
	TimeEntries []BackupEntry       `json:"time_entries"`
	Expenses    []BackupExpense     `json:"expenses"`

	// The rest of what an instance is. Each of these was missing while the
	// file declared itself complete, and each loses something different when
	// it is: the dated terms decide what work was worth (ASR-021), the billing
	// runs decide what has already been invoiced, the periods decide which
	// weeks are locked, and the leave register decides whose week was a week
	// off rather than a week nobody filled in.
	//
	// Omitted deliberately, and listed here so the omission is a decision
	// rather than an oversight: accounts and their password hashes, sessions,
	// the audit trail, idle observations and dismissed reminders. The first
	// two are credentials, which a backup file should not multiply; the third
	// is append-only and belongs with the operational log; the last two are
	// about one person's browser on one afternoon.
	// People is the roster the records are attributed to: enough of each
	// person to say whose time an hour was, and nothing that could sign in as
	// them.
	//
	// Added because a round-trip between two installations showed that a
	// multi-person instance collapsed everybody's time onto whoever restored
	// it. That did not merely lose information, it asserted something false -
	// and it defeated the main reason to hand the file to somebody else, which
	// is for them to invoice from it.
	People        []BackupPerson     `json:"people,omitempty"`
	Tags          []BackupTag        `json:"tags,omitempty"`
	ContractTerms []BackupTerms      `json:"contract_terms,omitempty"`
	BillingRuns   []BackupBillingRun `json:"billing_runs,omitempty"`
	Absences      []BackupAbsence    `json:"absences,omitempty"`
	Fees          []BackupFee        `json:"fees,omitempty"`
	Routines      []BackupRoutine    `json:"routines,omitempty"`
	Periods       []BackupPeriod     `json:"timesheet_periods,omitempty"`
	// Attachments describes the files carried alongside in the archive. The
	// bytes are not in this document - base64 inside JSON would triple the size
	// of a backup whose bulk is photographs - so a bare .json file lists them
	// and cannot restore them, which the restore reports rather than hides.
	Attachments []BackupAttachment `json:"attachments,omitempty"`
}

// BackupAttachment is one file in the archive, and what it belongs to.
//
// The owner is named rather than numbered, for the same reason catalogue
// records are: an id from another instance points at somebody else's data. The
// key is whatever identifies the owning record uniquely within a backup - the
// same identity the restore uses to decide a record is already present.
type BackupAttachment struct {
	// Path is the entry's name inside the archive.
	Path string `json:"path"`
	// OwnerType is "time_entry" or "expense".
	OwnerType string `json:"owner_type"`
	// OwnerKey identifies the owning record. See entryOwnerKey and
	// expenseOwnerKey for how each is composed.
	OwnerKey  string `json:"owner_key"`
	SHA256    string `json:"sha256"`
	Filename  string `json:"filename"`
	MIME      string `json:"mime"`
	SizeBytes int64  `json:"size_bytes"`
}

// BackupExpense is an expense in the backup file.
//
// Like BackupEntry it names its project rather than numbering it, and carries
// the frozen billing figures so a restored expense is still worth what it was
// worth rather than being recomputed against today's rules.
type BackupExpense struct {
	// Person is whose claim this is. See BackupEntry.Person.
	Person        string `json:"person,omitempty"`
	Customer      string `json:"customer"`
	Project       string `json:"project"`
	SpentOn       string `json:"spent_on"`
	Category      string `json:"category,omitempty"`
	Description   string `json:"description,omitempty"`
	AmountMinor   int64  `json:"amount_minor"`
	Currency      string `json:"currency"`
	Billable      bool   `json:"billable"`
	Reimbursable  bool   `json:"reimbursable"`
	MarkupPercent int64  `json:"markup_percent,omitempty"`
	QuantityMilli int64  `json:"quantity_milli,omitempty"`
	Unit          string `json:"unit,omitempty"`
	UnitRateMinor int64  `json:"unit_rate_minor,omitempty"`
	BilledMinor   int64  `json:"billed_minor"`
	Status        string `json:"status"`
}

// BackupScope records what a backup covers.
type BackupScope struct {
	Everything bool   `json:"everything"`
	CustomerID int64  `json:"customer_id,omitempty"`
	ProjectID  int64  `json:"project_id,omitempty"`
	From       string `json:"from,omitempty"`
	To         string `json:"to,omitempty"`
	// Description is a human-readable summary, for the file listing.
	Description string `json:"description"`
}

// BackupEntry is a time entry in the backup file.
//
// It is a separate shape from domain.TimeEntry because a backup refers to
// catalogue records by *name*, not by database id. Ids are meaningless in
// another instance, and restoring by id would either collide with existing
// records or silently attach work to the wrong customer.
type BackupEntry struct {
	// Person is whose time this is and EnteredBy who wrote it down, both by
	// display name, resolved against this file's people on restore. Empty in a
	// file written before attribution travelled, which restores as it always
	// did - to whoever is restoring.
	Person     string     `json:"person,omitempty"`
	EnteredBy  string     `json:"entered_by,omitempty"`
	Customer   string     `json:"customer"`
	Project    string     `json:"project"`
	Assignment string     `json:"assignment"`
	StartedAt  time.Time  `json:"started_at"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
	Seconds    int64      `json:"duration_seconds"`
	Note       string     `json:"note,omitempty"`
	Billable   bool       `json:"billable"`
	Status     string     `json:"status"`
	TimeZone   string     `json:"time_zone"`
	// The billing snapshot travels with the entry, so a restored timesheet
	// still says what it was worth rather than being recomputed against
	// today's rates.
	RoundingRule    string `json:"rounding_rule,omitempty"`
	BillableSeconds int64  `json:"billable_seconds,omitempty"`
	RateMinor       int64  `json:"rate_minor,omitempty"`
	AmountMinor     int64  `json:"amount_minor,omitempty"`
	Currency        string `json:"currency,omitempty"`
	// Tags are part of the entry. The recycle bin already says so - an entry
	// without its tags is not the entry that was deleted - and a backup is the
	// same claim over a longer interval.
	Tags []string `json:"tags,omitempty"`
	// BillingRun names the run this entry went out on, by the key in this
	// file's billing_runs. Empty means it has not been billed.
	BillingRun string `json:"billing_run,omitempty"`
}

// BackupPerson is somebody a record is attributed to.
//
// Deliberately not an account. There is no password hash here, no session and
// no OIDC subject, and a person restored from one of these is created
// inactive: a backup file multiplying credentials is the thing the omissions
// above exist to prevent, and carrying a name is a different act from carrying
// a way in. An administrator who wants the person to be able to sign in gives
// them a password on the users screen, which is where that decision belongs.
//
// Email is the identity a restore matches on, because a display name is not
// unique and people change theirs. It may be empty in a local-mode instance,
// which has one user and no accounts at all; then the display name is all
// there is, and all that is needed.
type BackupPerson struct {
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
	Role  string `json:"role,omitempty"`
	// TimeZone is carried because it decides which local day an hour falls in,
	// and a restored timesheet read in the wrong zone shows the wrong days.
	TimeZone string `json:"time_zone,omitempty"`
}

// BackupTag is one tag in the vocabulary.
type BackupTag struct {
	Name      string `json:"name"`
	ColourKey string `json:"colour_key,omitempty"`
}

// BackupTerms is one set of dated contract terms.
//
// The scope is named rather than numbered, like everything else here: an id
// from another instance points at somebody else's customer.
type BackupTerms struct {
	Scope     string `json:"scope"`
	ScopeName string `json:"scope_name"`
	// CustomerName is set for terms on a project, because two customers may
	// each have a project of the same name and the pair is what identifies it.
	CustomerName  string `json:"customer_name,omitempty"`
	EffectiveFrom string `json:"effective_from,omitempty"`
	Note          string `json:"note,omitempty"`
	// Rules is the rate card itself, carried as the domain value so a field
	// added to it travels without this file being edited.
	Rules domain.RateRules `json:"rules"`
}

// BackupBillingRun is one invoice's worth of time, as recorded here.
//
// Carried for the reason the whole feature exists: without it a restored
// instance believes nothing has been invoiced, offers last quarter for billing
// again, and lets time that is on a customer's invoice be edited.
type BackupBillingRun struct {
	// Key identifies this run within the file, so an entry can point at it.
	// Composed by billingRunKey from the customer and the period, because an
	// id from another instance means nothing here.
	Key             string    `json:"key"`
	Customer        string    `json:"customer"`
	StartsOn        string    `json:"starts_on"`
	EndsOn          string    `json:"ends_on"`
	Reference       string    `json:"reference,omitempty"`
	Note            string    `json:"note,omitempty"`
	Currency        string    `json:"currency,omitempty"`
	EntryCount      int       `json:"entry_count"`
	BillableSeconds int64     `json:"billable_seconds"`
	AmountMinor     int64     `json:"amount_minor"`
	CreatedAt       time.Time `json:"created_at"`
	// Voided is carried rather than dropped: a credited invoice is part of the
	// account's history, and a restore that quietly un-voided one would make
	// its time unbillable again.
	VoidedAt *time.Time `json:"voided_at,omitempty"`
}

// BackupAbsence is one span of days away.
//
// Whose it is travels as a flag rather than as a name: a personal absence is
// restored as the restoring user's, the same convention entries follow, and a
// public holiday is the instance's and belongs to nobody.
type BackupAbsence struct {
	// Person is whose absence this is, except for an instance-wide one, which
	// is nobody's. See BackupEntry.Person.
	Person     string `json:"person,omitempty"`
	Kind       string `json:"kind"`
	StartsOn   string `json:"starts_on"`
	EndsOn     string `json:"ends_on"`
	Note       string `json:"note,omitempty"`
	Everybodys bool   `json:"everybodys,omitempty"`
}

// BackupFee is one charge that is not an hour.
//
// Carried for the same reason the billing runs are: a restored instance that
// had forgotten a retainer would not invoice it, and one that had forgotten it
// was already billed would invoice it twice. The scope is named rather than
// numbered, as everything else here is.
type BackupFee struct {
	Customer string `json:"customer"`
	// Project is empty for a fee on the whole customer.
	Project     string `json:"project,omitempty"`
	ChargedOn   string `json:"charged_on"`
	Description string `json:"description,omitempty"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	// BillingRun names the run it went out on, by the key in this file's
	// billing_runs. Empty means it has not been billed.
	BillingRun string `json:"billing_run,omitempty"`
}

// BackupRoutine is one weekday template.
type BackupRoutine struct {
	Customer        string   `json:"customer"`
	Project         string   `json:"project"`
	Assignment      string   `json:"assignment"`
	Name            string   `json:"name"`
	Note            string   `json:"note,omitempty"`
	Weekdays        []int    `json:"weekdays"`
	StartTime       string   `json:"start_time,omitempty"`
	DurationSeconds int64    `json:"duration_seconds"`
	Billable        bool     `json:"billable"`
	Kind            string   `json:"kind,omitempty"`
	Tags            []string `json:"tags,omitempty"`
	Active          bool     `json:"active"`
	SortOrder       int      `json:"sort_order,omitempty"`
}

// BackupPeriod is one week's submission state.
//
// Without it a restored instance believes no week was ever submitted, so every
// approved week unlocks and becomes editable again - which is the week lock
// undone by the recovery path rather than by anybody deciding.
type BackupPeriod struct {
	// Person is whose week this is. See BackupEntry.Person.
	Person           string     `json:"person,omitempty"`
	WeekStart        string     `json:"week_start"`
	Status           string     `json:"status"`
	SubmittedAt      *time.Time `json:"submitted_at,omitempty"`
	DecidedAt        *time.Time `json:"decided_at,omitempty"`
	Note             string     `json:"note,omitempty"`
	SubmittedSeconds int64      `json:"submitted_seconds,omitempty"`
}

// BackupOptions narrows what a backup covers.
type BackupOptions struct {
	CustomerID int64
	ProjectID  int64
	// From is inclusive and To is exclusive, matching the entry filter these
	// are handed to - the store's bound is `started_at < ?`. Callers that take
	// a date from somebody add a day to it, and nameScope takes one back off
	// for the description, so the file says the day that was asked for.
	From time.Time
	To   time.Time
}

// CreateBackup assembles a backup of the acting user's data.
// AuthorizeBackup answers whether the actor may take a backup, without building
// one.
//
// Separate from CreateBackup because the download route commits to a response
// before it writes: it sets the content type and the filename, then streams. A
// refusal discovered inside the writer arrives after the status line, so the
// caller gets a 200 and an empty file - which reads as a broken feature rather
// than as a refusal, and is how the first version of this refusal behaved.
func (s *Service) AuthorizeBackup(ctx context.Context) error {
	actor, err := auth.MustUser(ctx)
	if err != nil {
		return err
	}
	// A backup is an administrative artefact of the instance, not a report. It
	// carries the catalogue whole - including the customer's negotiated hourly
	// rate - and "you may back up what you can see" is the wrong rule for
	// somebody whose whole role is defined by not seeing that
	// (docs/adr/0008-rbac-model.md). Anybody's route to their own data is the
	// export, which is narrowed.
	//
	// Kept as an explicit refusal ahead of the check below, for the message: a
	// client told "you may not administer the instance" has been answered a
	// question they did not ask. Found by a test that asked what a client
	// actually receives, rather than by reading the check.
	if actor.Role == domain.RoleClient {
		return fmt.Errorf("%w: a backup is not a client report", ErrForbidden)
	}
	// Administered, not viewed. This asked whether the actor may view time
	// entries, which a member with no project memberships may - so the whole
	// backup screen, including the list of archives on the server's disk, was
	// open to somebody the instance shows nothing else to. What they could
	// *take* was narrowed by their scope, which is why this was a weak gate
	// rather than a disclosure; the preview of a stored archive, which is not
	// narrowed by anybody's scope, is what made the difference matter.
	return s.authz.Can(ctx, auth.ActionManage, auth.Resource{Type: "backup"})
}

// CreateBackup writes a backup archive of the database and the attachments.
//
// Authorised through AuthorizeBackup rather than through the ordinary view
// check, for the reason stated there: a backup is the whole catalogue, including
// the commercial data the narrowed client projection exists to withhold.
func (s *Service) CreateBackup(ctx context.Context, opts BackupOptions) (Backup, error) {
	actor, err := auth.MustUser(ctx)
	if err != nil {
		return Backup{}, err
	}
	if err := s.AuthorizeBackup(ctx); err != nil {
		return Backup{}, err
	}

	backup := Backup{
		FormatVersion: BackupFormatVersion,
		CreatedAt:     s.now().UTC(),
		Application:   "timetracker",
		Scope:         describeScope(opts),
	}

	// The catalogue is included whole where the scope allows, because a backup
	// missing the customer its entries refer to cannot be restored.
	if backup.Customers, err = s.Customers(ctx, true); err != nil {
		return Backup{}, err
	}
	if backup.Projects, err = s.Projects(ctx, opts.CustomerID, true); err != nil {
		return Backup{}, err
	}
	if backup.Assignments, err = s.Assignments(ctx, opts.ProjectID, true); err != nil {
		return Backup{}, err
	}

	// Narrow the catalogue to the scope, so a single-customer backup does not
	// carry every other client's project names.
	if opts.CustomerID != 0 {
		backup.Customers = filterCustomers(backup.Customers, opts.CustomerID)
	}

	// Now that the names are known, say what the scope covers in them.
	backup.Scope = nameScope(backup.Scope, opts, backup.Customers, backup.Projects)

	entries, err := s.Entries(ctx, EntryFilter{
		From:       opts.From,
		To:         opts.To,
		CustomerID: opts.CustomerID,
		ProjectID:  opts.ProjectID,
		// Everybody's, not the backing-up user's own. Without this an
		// administrator's backup of a two-person instance held one person's
		// hours while declaring its scope "everything".
		AllUsers: true,
		// A backup is not a screen: no limit, because a truncated backup is
		// worse than a slow one.
		Limit: 0,
	})
	if err != nil {
		return Backup{}, err
	}
	for _, entry := range entries {
		backup.TimeEntries = append(backup.TimeEntries, BackupEntry{
			Person:          entry.UserName,
			EnteredBy:       entry.EnteredByName,
			Customer:        entry.CustomerName,
			Project:         entry.ProjectName,
			Assignment:      entry.AssignmentName,
			StartedAt:       entry.StartedAt,
			EndedAt:         entry.EndedAt,
			Seconds:         entry.DurationSeconds,
			Note:            entry.Note,
			Billable:        entry.Billable,
			Status:          string(entry.Status),
			TimeZone:        entry.TimeZone,
			RoundingRule:    entry.RoundingRuleApplied,
			BillableSeconds: entry.BillableSeconds,
			RateMinor:       entry.RateMinor,
			AmountMinor:     entry.AmountMinor,
			Currency:        entry.Currency,
			Tags:            entry.Tags,
		})
	}

	expenses, err := s.Expenses(ctx, ExpenseFilter{
		From: opts.From, To: opts.To,
		CustomerID: opts.CustomerID, ProjectID: opts.ProjectID,
		AllUsers: true,
	})
	if err != nil {
		return Backup{}, err
	}
	for _, expense := range expenses {
		backup.Expenses = append(backup.Expenses, BackupExpense{
			Person:   expense.UserName,
			Customer: expense.CustomerName, Project: expense.ProjectName,
			SpentOn: expense.SpentOn, Category: expense.Category,
			Description: expense.Description, AmountMinor: expense.AmountMinor,
			Currency: expense.Currency, Billable: expense.Billable,
			Reimbursable: expense.Reimbursable, MarkupPercent: expense.MarkupPercent,
			QuantityMilli: expense.QuantityMilli, Unit: string(expense.Unit),
			UnitRateMinor: expense.UnitRateMinor, BilledMinor: expense.BilledMinor,
			Status: string(expense.Status),
		})
	}

	// What is attached to all of it. Metadata only: the bytes go into the
	// archive beside this document.
	if backup.Attachments, err = s.collectAttachments(ctx, entries, expenses); err != nil {
		return Backup{}, err
	}

	// Everything else an instance is. Collected after the entries because the
	// billing runs have to be keyed before the entries can point at them.
	if err := s.collectTheRest(ctx, &backup, opts, entries); err != nil {
		return Backup{}, err
	}

	s.auditLog(ctx, "backup.create", "backup", 0)
	_ = actor
	return backup, nil
}

// collectTheRest gathers the parts of an instance that are not entries.
//
// Each of these was missing while the file called itself complete. They are
// gathered together rather than inline above because they share one property
// worth stating once: some belong to the instance and some to a person.
//
// The instance's - tags, contract terms, billing runs, public holidays - travel
// whole. A person's - their routines, their weeks' submission state, their own
// leave - travel with the person they belong to, and are collected for
// everybody rather than for the backing-up user.
//
// That last part is a correction. Each of these used to be read as the actor's
// own, which made a backup a single-person document in a multi-person instance
// - an administrator's backup of a two-person team held one person's hours
// while the file declared its scope "everything". The old comment here said so
// and treated it as the convention the entries set; it was a bug in all of
// them, and the entries had it too.
func (s *Service) collectTheRest(ctx context.Context, backup *Backup, opts BackupOptions, entries []domain.TimeEntry) error {
	// Nothing here is read as the actor any more: every personal record type
	// is collected for everybody, which is what a backup declaring its scope
	// "everything" has to mean. The identity check stays, because a caller
	// with no user has no business building one.
	if _, err := auth.MustUser(ctx); err != nil {
		return err
	}

	// The roster, so the records' attribution means something on the other
	// side. Everybody named by anything in the file, rather than every account
	// in the instance: a backup narrowed to one customer should not carry the
	// whole staff list.
	backup.People = s.rosterFor(ctx, backup)

	tags, err := s.TagsForAdmin(ctx)
	if err != nil {
		return err
	}
	for _, tag := range tags {
		backup.Tags = append(backup.Tags, BackupTag{Name: tag.Name, ColourKey: tag.ColourKey})
	}

	// The dated terms, per customer and per project in scope. One query each
	// rather than one query: there are dozens of these, not thousands, and the
	// store's reader is written per scope because that is how they are read.
	for _, customer := range backup.Customers {
		terms, termsErr := s.db.ListContractTerms(ctx, domain.TermsForCustomer, customer.ID)
		if termsErr != nil {
			return termsErr
		}
		backup.ContractTerms = append(backup.ContractTerms,
			backupTermsFor(string(domain.TermsForCustomer), customer.Name, "", terms)...)
	}
	for _, project := range backup.Projects {
		terms, termsErr := s.db.ListContractTerms(ctx, domain.TermsForProject, project.ID)
		if termsErr != nil {
			return termsErr
		}
		backup.ContractTerms = append(backup.ContractTerms,
			backupTermsFor(string(domain.TermsForProject), project.Name,
				project.CustomerName, terms)...)
	}

	// The billing history, and the link from each entry to the run it went out
	// on. Without the link a restored instance offers invoiced time for
	// billing again, which is the failure the runs exist to prevent.
	runs, err := s.db.ListBillingRuns(ctx, opts.CustomerID, 0)
	if err != nil {
		return err
	}
	runKeys := make(map[int64]string, len(runs))
	for _, run := range runs {
		key := billingRunKey(run)
		runKeys[run.ID] = key
		carried := BackupBillingRun{
			Key: key, Customer: run.CustomerName,
			StartsOn: run.StartsOn, EndsOn: run.EndsOn,
			Reference: run.Reference, Note: run.Note, Currency: run.Currency,
			EntryCount: run.EntryCount, BillableSeconds: run.BillableSeconds,
			AmountMinor: run.AmountMinor, CreatedAt: run.CreatedAt,
		}
		if run.Voided() {
			voided := run.VoidedAt
			carried.VoidedAt = &voided
		}
		backup.BillingRuns = append(backup.BillingRuns, carried)
	}
	// The carried entries were appended from this same slice, in order, so the
	// indexes line up. Guarded anyway: a future reordering above would
	// otherwise put one customer's invoice number on another's hour.
	for i := range backup.TimeEntries {
		if i >= len(entries) {
			break
		}
		backup.TimeEntries[i].BillingRun = runKeys[entries[i].BillingRunID]
	}

	// What is charged beyond the hours, with the run each went out on, for the
	// reason the entries carry theirs: a restored fee that reads as unbilled
	// is a retainer invoiced twice.
	fees, err := s.db.ListFees(ctx, store.FeeFilter{
		CustomerID: opts.CustomerID, ProjectID: opts.ProjectID,
		Scope: store.UnrestrictedScope(),
	})
	if err != nil {
		return err
	}
	for _, fee := range fees {
		backup.Fees = append(backup.Fees, BackupFee{
			Customer: fee.CustomerName, Project: fee.ProjectName,
			ChargedOn: fee.ChargedOn, Description: fee.Description,
			AmountMinor: fee.AmountMinor, Currency: fee.Currency,
			BillingRun: runKeys[fee.BillingRunID],
		})
	}

	// A person's own leave, and the instance's public holidays. The range is
	// the backup's where it has one, and everything otherwise.
	from, to := opts.From, opts.To
	if from.IsZero() {
		from = time.Date(1970, time.January, 1, 0, 0, 0, 0, time.UTC)
	}
	if to.IsZero() {
		to = s.now().AddDate(5, 0, 0)
	}
	// Everybody's leave, not the backing-up user's own - and
	// ListAbsencesForEveryone was already here, used by the calendar, so this
	// was a missing call rather than a missing query.
	absences, err := s.db.ListAbsencesForEveryone(ctx,
		from.Format("2006-01-02"), to.Format("2006-01-02"))
	if err != nil {
		return err
	}
	for _, absence := range absences {
		backup.Absences = append(backup.Absences, BackupAbsence{
			Person: absence.UserName,
			Kind:   string(absence.Kind), StartsOn: absence.StartsOn,
			EndsOn: absence.EndsOn, Note: absence.Note,
			Everybodys: absence.Kind.Everybodys(),
		})
	}

	routines, err := s.db.ListRoutinesForEveryone(ctx)
	if err != nil {
		return err
	}
	for _, routine := range routines {
		backup.Routines = append(backup.Routines, BackupRoutine{
			Customer: routine.CustomerName, Project: routine.ProjectName,
			Assignment: routine.AssignmentName,
			Name:       routine.Name, Note: routine.Note,
			Weekdays: routine.Weekdays, StartTime: routine.StartTime,
			DurationSeconds: routine.DurationSeconds, Billable: routine.Billable,
			Kind: string(routine.Kind), Tags: routine.Tags,
			Active: routine.Active, SortOrder: routine.SortOrder,
		})
	}

	periods, err := s.db.ListPeriodsForEveryone(ctx)
	if err != nil {
		return err
	}
	for _, period := range periods {
		carried := BackupPeriod{
			Person:    period.UserName,
			WeekStart: period.WeekStart, Status: string(period.Status),
			Note: period.Note, SubmittedSeconds: period.SubmittedSeconds,
		}
		if !period.SubmittedAt.IsZero() {
			at := period.SubmittedAt
			carried.SubmittedAt = &at
		}
		if !period.DecidedAt.IsZero() {
			at := period.DecidedAt
			carried.DecidedAt = &at
		}
		backup.Periods = append(backup.Periods, carried)
	}

	return nil
}

// backupTermsFor turns stored terms into the carried shape.
func backupTermsFor(scope, scopeName, customerName string, terms []domain.ContractTerms) []BackupTerms {
	out := make([]BackupTerms, 0, len(terms))
	for _, t := range terms {
		out = append(out, BackupTerms{
			Scope: scope, ScopeName: scopeName, CustomerName: customerName,
			EffectiveFrom: t.EffectiveFrom, Note: t.Note, Rules: t.Rules,
		})
	}
	return out
}

// billingRunKey identifies a run within a backup file.
//
// The customer and the period rather than the id, for the reason every other
// reference here is named: an id from another instance points at somebody
// else's invoice. The reference is included because a customer can be invoiced
// twice for one month - a credit and a re-issue - and those are two runs.
func billingRunKey(run domain.BillingRun) string {
	return strings.Join([]string{
		run.CustomerName, run.StartsOn, run.EndsOn, run.Reference,
	}, "\x1f")
}

// collectAttachments lists what is attached to the records in a backup.
func (s *Service) collectAttachments(ctx context.Context, entries []domain.TimeEntry, expenses []domain.Expense) ([]BackupAttachment, error) {
	var out []BackupAttachment

	add := func(ownerType, ownerKey string, ownerID int64) error {
		attachments, err := s.db.ListAttachments(ctx, ownerType, ownerID)
		if err != nil {
			return err
		}
		for _, attachment := range attachments {
			out = append(out, BackupAttachment{
				Path:      archivePathFor(attachment),
				OwnerType: ownerType,
				OwnerKey:  ownerKey,
				SHA256:    attachment.SHA256,
				Filename:  attachment.Filename,
				MIME:      attachment.MIME,
				SizeBytes: attachment.SizeBytes,
			})
		}
		return nil
	}

	for _, entry := range entries {
		if entry.AttachmentCount == 0 {
			continue
		}
		if err := add(domain.AttachmentOwnerTimeEntry, entryOwnerKey(
			entry.CustomerName, entry.ProjectName, entry.AssignmentName, entry.StartedAt,
		), entry.ID); err != nil {
			return nil, err
		}
	}
	for _, expense := range expenses {
		if expense.AttachmentCount == 0 {
			continue
		}
		if err := add(domain.AttachmentOwnerExpense, expenseOwnerKey(
			expense.CustomerName, expense.ProjectName, expense.SpentOn,
			expense.Description, expense.AmountMinor,
		), expense.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// archivePathFor names an attachment's entry inside the archive.
//
// The content hash, plus whatever extension the original filename had. The hash
// makes the name unique and keeps a user's filename out of the path; the
// extension is pure courtesy, so somebody who unzips the archive by hand can
// double-click a receipt instead of guessing what it is.
func archivePathFor(a domain.Attachment) string {
	extension := strings.ToLower(filepath.Ext(a.Filename))
	// Anything unusual is dropped rather than sanitised. The name only has to
	// be unique and harmless, and the hash on its own already is - so the
	// extension is a convenience that is never worth a moment's doubt.
	if len(extension) > 6 || strings.ContainsAny(extension, `/\`) ||
		strings.Contains(extension, "..") || !isSimpleExtension(extension) {
		extension = ""
	}
	return ArchiveAttachmentDir + a.SHA256 + extension
}

// isSimpleExtension reports whether an extension is a dot and letters or
// digits, which every extension worth keeping is.
func isSimpleExtension(extension string) bool {
	if len(extension) < 2 || extension[0] != '.' {
		return false
	}
	for _, r := range extension[1:] {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// entryOwnerKey identifies a time entry across instances.
//
// Deliberately the same identity restoreEntries uses to decide an entry is
// already present: assignment plus start instant. If two records answer to this
// key they are the same entry, and an attachment attached to either is attached
// to the right one.
func entryOwnerKey(customer, project, assignment string, startedAt time.Time) string {
	return strings.Join([]string{
		strings.ToLower(customer), strings.ToLower(project),
		strings.ToLower(assignment), startedAt.UTC().Format(time.RFC3339),
	}, "\x00")
}

// expenseOwnerKey identifies an expense across instances.
//
// An expense has no start instant to be unique by, so this uses everything that
// distinguishes one receipt from another on the same day: the project, the
// date, the description and the amount. Two identical expenses on one day with
// the same description and amount are indistinguishable, and treating them as
// one is the safer error - it attaches a receipt to a duplicate rather than
// creating a second copy of it.
func expenseOwnerKey(customer, project, spentOn, description string, amountMinor int64) string {
	return strings.Join([]string{
		strings.ToLower(customer), strings.ToLower(project), spentOn,
		strings.ToLower(strings.TrimSpace(description)),
		strconv.FormatInt(amountMinor, 10),
	}, "\x00")
}

// WriteBackup streams a backup as a bare JSON document.
//
// Kept alongside WriteArchive because a JSON document is still the thing worth
// having when somebody wants to read, diff or grep a backup, and because it is
// what the format tests assert against. It carries no attachments; WriteArchive
// is what the interface offers.
func (s *Service) WriteBackup(ctx context.Context, w io.Writer, opts BackupOptions) error {
	backup, err := s.CreateBackup(ctx, opts)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(w)
	// Indented: a backup someone may need to inspect by hand at three in the
	// morning is worth the extra bytes.
	encoder.SetIndent("", "  ")
	return encoder.Encode(backup)
}

// WriteArchive streams a backup as a zip: the document, a readme, and every
// attachment in its original bytes.
//
// Encrypted when a backup password is set in the settings. What that password
// defends against is a copy of the archive that has left this machine - mailed
// to an accountant, synced to a cloud drive - and not the database it was made
// from, which anybody who could read the password already has
// (docs/adr/0030-encrypted-backup-archives.md).
func (s *Service) WriteArchive(ctx context.Context, w io.Writer, opts BackupOptions) error {
	backup, err := s.CreateBackup(ctx, opts)
	if err != nil {
		return err
	}

	password, err := s.backupPassword(ctx)
	if err != nil {
		return err
	}

	document, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return fmt.Errorf("encode backup: %w", err)
	}

	now := s.now().UTC()
	writer := archive.NewWriter(w, password)

	if err := writer.Add(ArchiveReadme, now,
		strings.NewReader(archiveReadme(backup, writer.Encrypted()))); err != nil {
		return err
	}
	if err := writer.Add(ArchiveDocument, now, bytes.NewReader(document)); err != nil {
		return err
	}

	// The blobs. A missing one is reported in the readme rather than failing
	// the whole backup: a backup of everything that still exists is worth
	// having, and refusing to write one because a file was swept is the wrong
	// answer to somebody who is trying to protect what is left.
	written := map[string]bool{}
	for _, attachment := range backup.Attachments {
		// Content addressing means two records can share one file. It goes in
		// once.
		if written[attachment.Path] {
			continue
		}
		written[attachment.Path] = true

		if s.blobs == nil {
			continue
		}
		reader, err := s.blobs.Get(attachment.SHA256)
		if err != nil {
			if s.log != nil {
				s.log.WarnContext(ctx, "a backup could not include an attachment",
					"sha256", attachment.SHA256, "filename", attachment.Filename)
			}
			continue
		}
		addErr := writer.Add(attachment.Path, now, reader)
		_ = reader.Close()
		if addErr != nil {
			return addErr
		}
	}

	return writer.Close()
}

// backupPassword reads the configured archive password.
func (s *Service) backupPassword(ctx context.Context) (string, error) {
	settings, err := s.db.GetSettings(ctx)
	if err != nil {
		return "", err
	}
	return settings.BackupPassword, nil
}

// archiveReadme explains the archive to whoever opens it without this
// application to hand - which, for a backup, is the situation it exists for.
func archiveReadme(backup Backup, encrypted bool) string {
	var out strings.Builder
	out.WriteString("TimeTracker backup\n")
	out.WriteString("==================\n\n")
	fmt.Fprintf(&out, "Created:  %s\n", backup.CreatedAt.Format(time.RFC3339))
	fmt.Fprintf(&out, "Covers:   %s\n", backup.Scope.Description)
	fmt.Fprintf(&out, "Format:   version %d\n\n", backup.FormatVersion)

	fmt.Fprintf(&out, "%-24s the data, as JSON\n", ArchiveDocument)
	fmt.Fprintf(&out, "%-24s attachments, named by SHA-256 of their contents\n\n",
		strings.TrimSuffix(ArchiveAttachmentDir, "/")+"/")

	fmt.Fprintf(&out, "Contents: %d customers, %d projects, %d assignments,\n",
		len(backup.Customers), len(backup.Projects), len(backup.Assignments))
	fmt.Fprintf(&out, "          %d time entries, %d expenses, %d attachments,\n",
		len(backup.TimeEntries), len(backup.Expenses), len(backup.Attachments))
	// The rest, listed rather than implied. Somebody reading this file months
	// later is deciding whether it is enough to restore from, and a contents
	// line that stops at the entries invites the answer the omission used to
	// make true.
	fmt.Fprintf(&out, "          %d tags, %d sets of contract terms, %d billing runs,\n",
		len(backup.Tags), len(backup.ContractTerms), len(backup.BillingRuns))
	fmt.Fprintf(&out, "          %d absences, %d fees, %d routines, %d submitted weeks,\n",
		len(backup.Absences), len(backup.Fees), len(backup.Routines), len(backup.Periods))
	fmt.Fprintf(&out, "          %d people the records are attributed to\n\n",
		len(backup.People))
	out.WriteString(
		"Not carried: passwords, sessions, the audit trail. The people listed\n" +
			"above are names, not accounts: restoring one creates somebody who\n" +
			"cannot sign in until an administrator gives them a password.\n" +
			"A record whose person is not in that list is attributed to whoever\n" +
			"runs the restore, which the restore reports.\n\n")

	if encrypted {
		out.WriteString(
			"This archive is encrypted with AES-256 (WinZip AE-2). Any archiver that\n" +
				"supports encrypted zip files will open it with the password - 7-Zip,\n" +
				"WinZip, Keka, and most desktop archive managers. Info-ZIP's `unzip`\n" +
				"does not support AES and will report method 99.\n\n")
	}
	out.WriteString(
		"To restore, use Admin -> Backup -> Restore in TimeTracker. A restore\n" +
			"merges: records already present are skipped rather than duplicated, so\n" +
			"restoring the same archive twice is harmless.\n")
	return out.String()
}

// RestoreResult reports what a restore did.
type RestoreResult struct {
	Customers   int
	Projects    int
	Assignments int
	Entries     int
	Expenses    int
	// Attachments counts files put back into the blob store and re-linked.
	Attachments int
	// What the rest of an instance is made of, each counted so a restore
	// reports what it actually put back rather than only its entries.
	Tags          int
	ContractTerms int
	BillingRuns   int
	Absences      int
	Fees          int
	Routines      int
	Periods       int
	// People counts those added so their records keep their attribution. Each
	// is inactive and has no password: a name, not a way in.
	People int
	// Skipped counts records that were already present. A high number here is
	// normal and expected when restoring a file that overlaps existing data.
	Skipped int
	// Problems lists what could not be restored, so a partial result is visible.
	Problems []string

	// pendingAttachments and attachmentOwners carry the state between restoring
	// the records and restoring the files. Unexported: they are working notes,
	// not part of what the screen reports.
	pendingAttachments []BackupAttachment
	attachmentOwners   map[string]int64
}

// noteOwner records the new id of a restored record, so an attachment listed
// against it can find it again.
func (r *RestoreResult) noteOwner(ownerType, ownerKey string, id int64) {
	if r.attachmentOwners == nil {
		r.attachmentOwners = map[string]int64{}
	}
	r.attachmentOwners[ownerType+"\x00"+ownerKey] = id
}

// Total returns how many records were created.
func (r RestoreResult) Total() int {
	return r.Customers + r.Projects + r.Assignments + r.Entries + r.Expenses + r.Attachments
}

// RestoreArchive merges an uploaded backup, in whichever form it arrives.
//
// Three forms are accepted: an encrypted zip, a plain zip, and a bare JSON
// document from before archives existed. Sniffing rather than trusting the file
// extension, because the extension is whatever the browser or the user's mail
// client last called it.
func (s *Service) RestoreArchive(ctx context.Context, r io.ReaderAt, size int64) (RestoreResult, error) {
	if _, err := auth.MustUser(ctx); err != nil {
		return RestoreResult{}, err
	}

	// Not a zip at all: the bare JSON path, which is what every backup taken
	// before this release looks like. Reading those has to keep working - a
	// backup format that abandons its own old files is not a backup format.
	if !looksLikeZip(r) {
		return s.Restore(ctx, io.NewSectionReader(r, 0, size))
	}

	password, err := s.backupPassword(ctx)
	if err != nil {
		return RestoreResult{}, err
	}
	reader, err := archive.NewReader(r, size, password)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("%w: this file is not a readable archive: %s",
			ErrValidation, err)
	}

	document, err := reader.ReadFile(ArchiveDocument)
	if err != nil {
		switch {
		case errors.Is(err, archive.ErrPasswordRequired):
			return RestoreResult{}, fmt.Errorf(
				"%w: this archive is encrypted. Set the backup password in Settings to "+
					"the one it was written with, then restore again", ErrValidation)
		case errors.Is(err, archive.ErrWrongPassword), errors.Is(err, archive.ErrCorrupt):
			return RestoreResult{}, fmt.Errorf(
				"%w: the backup password in Settings does not open this archive", ErrValidation)
		}
		return RestoreResult{}, fmt.Errorf(
			"%w: the archive has no %s in it: %s", ErrValidation, ArchiveDocument, err)
	}

	result, err := s.restoreDocument(ctx, document)
	if err != nil {
		return result, err
	}

	// The blobs, after the records they belong to exist.
	s.restoreAttachments(ctx, reader, &result)
	return result, nil
}

// looksLikeZip reads the first four bytes rather than trusting a file name.
func looksLikeZip(r io.ReaderAt) bool {
	var magic [4]byte
	if _, err := r.ReadAt(magic[:], 0); err != nil {
		return false
	}
	// "PK\x03\x04" is a local file header; the other two are an empty archive
	// and a spanned one, neither of which we write but both of which are zips.
	return magic == [4]byte{'P', 'K', 3, 4} ||
		magic == [4]byte{'P', 'K', 5, 6} ||
		magic == [4]byte{'P', 'K', 7, 8}
}

// Restore merges a bare JSON backup document into the acting user's data.
func (s *Service) Restore(ctx context.Context, r io.Reader) (RestoreResult, error) {
	if _, err := auth.MustUser(ctx); err != nil {
		return RestoreResult{}, err
	}
	document, err := io.ReadAll(io.LimitReader(r, 256<<20))
	if err != nil {
		return RestoreResult{}, fmt.Errorf("%w: the backup file could not be read: %s",
			ErrValidation, err)
	}
	result, err := s.restoreDocument(ctx, document)
	if err != nil {
		return result, err
	}

	// A document is not an archive: the bytes of a receipt are not in it, by
	// design, because base64 inside JSON would triple the size of a backup
	// whose bulk is photographs. So the files it lists cannot come back, and
	// saying so is the whole of what the Attachments field promises - "a bare
	// .json file lists them and cannot restore them, which the restore reports
	// rather than hides". It did not: the reporting lived in restoreAttachments,
	// which is only reached when there is an archive to read the files out of,
	// so this path put the records back and left the evidence silently absent.
	result.noteUncarriedAttachments()
	return result, nil
}

// noteUncarriedAttachments reports the files a document lists and cannot hold.
func (r *RestoreResult) noteUncarriedAttachments() {
	if len(r.pendingAttachments) == 0 {
		return
	}
	// Named individually up to a handful, and counted past that: "receipt.txt
	// and 400 others" is a sentence somebody can act on, and four hundred
	// filenames is not.
	const named = 3
	names := make([]string, 0, named)
	for _, attachment := range r.pendingAttachments {
		if len(names) == named {
			break
		}
		names = append(names, strconv.Quote(attachment.Filename))
	}
	listed := strings.Join(names, ", ")
	if rest := len(r.pendingAttachments) - len(names); rest > 0 {
		listed = fmt.Sprintf("%s and %d more", listed, rest)
	}

	subject := fmt.Sprintf("the %d attachments it lists (%s)",
		len(r.pendingAttachments), listed)
	if len(r.pendingAttachments) == 1 {
		subject = fmt.Sprintf("the attachment it lists (%s)", listed)
	}
	r.Problems = append(r.Problems, fmt.Sprintf(
		"this backup is a document rather than an archive, so %s could not be "+
			"restored - the records they belong to are back, without their "+
			"files. A .zip backup carries them", subject))
}

// restoreDocument is the merge itself, once the document has been obtained.
func (s *Service) restoreDocument(ctx context.Context, document []byte) (RestoreResult, error) {
	var backup Backup
	if err := json.Unmarshal(document, &backup); err != nil {
		return RestoreResult{}, fmt.Errorf("%w: the backup file could not be read: %s",
			ErrValidation, err)
	}
	if backup.FormatVersion == 0 {
		return RestoreResult{}, fmt.Errorf(
			"%w: this does not look like a TimeTracker backup", ErrValidation)
	}
	if backup.FormatVersion > BackupFormatVersion {
		// Refusing is the honest answer: a newer file may carry fields this
		// version would silently drop, and a restore that quietly loses data is
		// the worst possible outcome for a backup.
		return RestoreResult{}, fmt.Errorf(
			"%w: this backup was written by a newer version (format %d, this understands %d); "+
				"upgrade before restoring", ErrValidation, backup.FormatVersion, BackupFormatVersion)
	}

	// The attachment list travels with the result, because restoring the files
	// needs the ids the records were given, which only exist once the records
	// below have been created.
	result := RestoreResult{pendingAttachments: backup.Attachments}

	// The roster first, so every record below can be attributed to the person
	// it belongs to rather than to whoever is restoring.
	people, err := s.restorePeople(ctx, backup, &result)
	if err != nil {
		return result, err
	}

	// Catalogue next, and by name: ids from another instance mean nothing here.
	customerIDs, err := s.restoreCustomers(ctx, backup, &result)
	if err != nil {
		return result, err
	}
	projectIDs, err := s.restoreProjects(ctx, backup, customerIDs, &result)
	if err != nil {
		return result, err
	}
	assignmentIDs, err := s.restoreAssignments(ctx, backup, projectIDs, &result)
	if err != nil {
		return result, err
	}
	// The instance's own records, before the entries, because an entry is
	// attached to the billing run it went out on and the run has to exist
	// first. Getting this order wrong would restore invoiced time as unbilled,
	// which is the failure this whole set of fields exists to prevent.
	runIDs, err := s.restoreInstanceRecords(ctx, backup, customerIDs, projectIDs, &result)
	if err != nil {
		return result, err
	}
	// Every name the file attributes something to, that the roster could not
	// resolve. Reported once here rather than once per record: four thousand
	// identical problems is not a report, and the fallback - the restoring
	// user - is the same for all of them.
	reportUnresolvedAttribution(backup, people, &result)

	if err := s.restoreEntries(ctx, backup, assignmentIDs, runIDs, people, &result); err != nil {
		return result, err
	}
	if err := s.restoreExpenses(ctx, backup, projectIDs, people, &result); err != nil {
		return result, err
	}
	// A person's own records last: they refer to the assignments above and to
	// nothing that refers back to them.
	if err := s.restorePersonalRecords(ctx, backup, assignmentIDs, people, &result); err != nil {
		return result, err
	}

	// The one audit row in the application that is written beside the change
	// rather than with it, and the one whose failure does not fail the caller.
	//
	// A restore is not a change. It is a sequence of them - every customer,
	// project, assignment, entry and expense above goes through the ordinary
	// audited path, each committing with its own record of who created it - and
	// it merges into an existing instance by name, skipping what is already
	// there, which is what makes it safe to run twice. There is no single
	// transaction this summary could join without holding the write connection
	// for the length of a restore of somebody's whole history.
	//
	// So the trail is already complete without this row: it says what the
	// operation was, not what changed. Failing the call over it would report a
	// failed restore to somebody whose data is in fact restored and fully
	// recorded, which is the worse of the two lies.
	if err := s.recordAudit(ctx, "backup.restore", "backup", 0, map[string]any{
		"customers": result.Customers, "projects": result.Projects,
		"assignments": result.Assignments, "entries": result.Entries,
		"skipped": result.Skipped,
	}); err != nil && s.log != nil {
		s.log.ErrorContext(ctx, "the restore summary could not be recorded",
			"error", err.Error(),
			"note", "the restored records are individually audited; this is the summary only")
	}
	return result, nil
}

// restoreCustomers creates missing customers and returns a name-to-id map.
func (s *Service) restoreCustomers(ctx context.Context, backup Backup, result *RestoreResult) (map[string]int64, error) {
	existing, err := s.Customers(ctx, true)
	if err != nil {
		return nil, err
	}
	ids := map[string]int64{}
	for _, c := range existing {
		ids[strings.ToLower(c.Name)] = c.ID
	}

	for _, c := range backup.Customers {
		key := strings.ToLower(c.Name)
		if _, present := ids[key]; present {
			result.Skipped++
			continue
		}
		created, err := s.CreateCustomer(ctx, domain.Customer{
			Name: c.Name, Code: c.Code, Currency: c.Currency,
			ColourKey: c.ColourKey, Icon: c.Icon, Notes: c.Notes, RateMinor: c.RateMinor,
			// The client information an export header is addressed with. A
			// restored instance that lost the point of contact would produce
			// documents addressed to nobody, and the customer is exactly the
			// record it belongs to.
			ContactName: c.ContactName, ContactEmail: c.ContactEmail,
			ContactPhone: c.ContactPhone, BillingAddress: c.BillingAddress,
			Reference: c.Reference,
		})
		if err != nil {
			result.Problems = append(result.Problems,
				fmt.Sprintf("customer %q: %s", c.Name, err))
			continue
		}
		ids[key] = created.ID
		result.Customers++
	}
	return ids, nil
}

// restoreProjects creates missing projects, keyed by customer and name.
func (s *Service) restoreProjects(ctx context.Context, backup Backup, customerIDs map[string]int64, result *RestoreResult) (map[string]int64, error) {
	existing, err := s.Projects(ctx, 0, true)
	if err != nil {
		return nil, err
	}
	ids := map[string]int64{}
	for _, p := range existing {
		ids[projectKey(p.CustomerName, p.Name)] = p.ID
	}

	for _, p := range backup.Projects {
		key := projectKey(p.CustomerName, p.Name)
		if _, present := ids[key]; present {
			result.Skipped++
			continue
		}
		customerID, ok := customerIDs[strings.ToLower(p.CustomerName)]
		if !ok {
			result.Problems = append(result.Problems,
				fmt.Sprintf("project %q refers to a customer that is not in the backup", p.Name))
			continue
		}
		created, err := s.CreateProject(ctx, domain.Project{
			CustomerID: customerID, Name: p.Name, Code: p.Code,
			ColourKey: p.ColourKey, Icon: p.Icon, BillableDefault: p.BillableDefault,
			RateMinor: p.RateMinor, RoundingRule: p.RoundingRule,
			BudgetSeconds: p.BudgetSeconds, BudgetMinor: p.BudgetMinor,
		})
		if err != nil {
			result.Problems = append(result.Problems, fmt.Sprintf("project %q: %s", p.Name, err))
			continue
		}
		ids[key] = created.ID
		result.Projects++
	}
	return ids, nil
}

// restoreAssignments creates missing assignments.
func (s *Service) restoreAssignments(ctx context.Context, backup Backup, projectIDs map[string]int64, result *RestoreResult) (map[string]int64, error) {
	existing, err := s.Assignments(ctx, 0, true)
	if err != nil {
		return nil, err
	}
	ids := map[string]int64{}
	for _, a := range existing {
		ids[assignmentKey(a.CustomerName, a.ProjectName, a.Name)] = a.ID
	}

	for _, a := range backup.Assignments {
		key := assignmentKey(a.CustomerName, a.ProjectName, a.Name)
		if _, present := ids[key]; present {
			result.Skipped++
			continue
		}
		projectID, ok := projectIDs[projectKey(a.CustomerName, a.ProjectName)]
		if !ok {
			result.Problems = append(result.Problems,
				fmt.Sprintf("assignment %q refers to a project that is not in the backup", a.Name))
			continue
		}
		created, err := s.CreateAssignment(ctx, domain.Assignment{
			ProjectID: projectID, Name: a.Name, Code: a.Code,
			ColourKey: a.ColourKey, Icon: a.Icon, BillableDefault: a.BillableDefault,
			RateMinor: a.RateMinor, SortOrder: a.SortOrder, Favourite: a.Favourite,
		})
		if err != nil {
			result.Problems = append(result.Problems, fmt.Sprintf("assignment %q: %s", a.Name, err))
			continue
		}
		ids[key] = created.ID
		result.Assignments++
	}
	return ids, nil
}

// restoreEntries creates time entries that are not already present.
//
// "Already present" is decided by the subject, the assignment and the start
// instant: two entries at the same second on the same assignment for the same
// person are the same entry, and restoring a file twice must not double
// somebody's week.
func (s *Service) restoreEntries(ctx context.Context, backup Backup, assignmentIDs, runIDs, people map[string]int64, result *RestoreResult) error {
	actor, err := auth.MustUser(ctx)
	if err != nil {
		return err
	}

	existing, err := s.Entries(ctx, EntryFilter{})
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, e := range existing {
		seen[entryKey(e.AssignmentID, e.StartedAt)] = true
	}

	for _, e := range backup.TimeEntries {
		assignmentID, ok := assignmentIDs[assignmentKey(e.Customer, e.Project, e.Assignment)]
		if !ok {
			result.Problems = append(result.Problems, fmt.Sprintf(
				"an entry refers to %s / %s / %s, which is not in the backup",
				e.Customer, e.Project, e.Assignment))
			continue
		}
		if seen[entryKey(assignmentID, e.StartedAt)] {
			result.Skipped++
			continue
		}

		entry := domain.TimeEntry{
			// Whose time it is, and who wrote it down. Both resolved from
			// the file's roster, falling back to the restoring user with the
			// fallback reported once rather than per entry.
			UserID:    personOr(people, e.Person, actor.ID),
			EnteredBy: personOr(people, e.EnteredBy, actor.ID),

			AssignmentID: assignmentID,
			StartedAt:    e.StartedAt, EndedAt: e.EndedAt, DurationSeconds: e.Seconds,
			Note: e.Note, Billable: e.Billable, TimeZone: e.TimeZone,
			Status:              domain.EntryStatus(e.Status),
			RoundingRuleApplied: e.RoundingRule, BillableSeconds: e.BillableSeconds,
			RateMinor: e.RateMinor, AmountMinor: e.AmountMinor, Currency: e.Currency,
		}
		if entry.Status == "" {
			entry.Status = domain.StatusConfirmed
		}
		if entry.TimeZone == "" {
			entry.TimeZone = "UTC"
		}
		if err := entry.Validate(); err != nil {
			result.Problems = append(result.Problems, fmt.Sprintf("an entry was invalid: %s", err))
			continue
		}

		// The invoice it went out on, where the file names one. An entry
		// restored without it reads as unbilled, is offered for billing again
		// and is editable under a customer's invoice.
		entry.BillingRunID = runIDs[e.BillingRun]

		created, err := s.db.CreateEntry(ctx, entry)
		if err != nil {
			return err
		}
		// Its tags, which are part of the entry rather than decoration: the
		// recycle bin already carries them for the same reason.
		if len(e.Tags) > 0 {
			if tagErr := s.db.InTx(ctx, func(tx *sql.Tx) error {
				return store.SetEntryTagsTx(ctx, tx, created.ID, e.Tags)
			}); tagErr != nil {
				result.Problems = append(result.Problems, fmt.Sprintf(
					"an entry came back without its tags: %s", tagErr))
			}
		}
		result.noteOwner(domain.AttachmentOwnerTimeEntry,
			entryOwnerKey(e.Customer, e.Project, e.Assignment, e.StartedAt), created.ID)
		seen[entryKey(assignmentID, e.StartedAt)] = true
		result.Entries++
	}
	return nil
}

// restoreInstanceRecords puts back what belongs to the instance rather than to
// a person: the tag vocabulary, the dated terms and the billing history.
//
// Returns the new id of each billing run, keyed as the file keys them, so the
// entries restored next can be re-attached to the invoices they went out on.
func (s *Service) restoreInstanceRecords(ctx context.Context, backup Backup, customerIDs, projectIDs map[string]int64, result *RestoreResult) (map[string]int64, error) {
	actor, err := auth.MustUser(ctx)
	if err != nil {
		return nil, err
	}

	// Tags, by name. The vocabulary is shared by every project, so a tag that
	// is already here is the same tag.
	if len(backup.Tags) > 0 {
		names := make([]string, 0, len(backup.Tags))
		for _, tag := range backup.Tags {
			names = append(names, tag.Name)
		}
		// Counted by name rather than by how long the list got: the listing
		// is scoped and joined to usage, so its length answers a different
		// question from "how many of these did this file bring".
		before, listErr := s.db.AllTagNames(ctx)
		if listErr != nil {
			return nil, listErr
		}
		known := map[string]bool{}
		for _, name := range before {
			known[domain.NormaliseTag(name)] = true
		}
		if err := s.db.InTx(ctx, func(tx *sql.Tx) error {
			_, txErr := store.EnsureTagsTx(ctx, tx, names)
			return txErr
		}); err != nil {
			return nil, err
		}
		for _, name := range names {
			if known[domain.NormaliseTag(name)] {
				result.Skipped++
				continue
			}
			known[domain.NormaliseTag(name)] = true
			result.Tags++
		}
	}

	// The dated terms. Skipped where the same scope already has terms starting
	// on the same day, which is the same "merge, never overwrite" rule the
	// catalogue follows: a restore must not quietly reprice existing work.
	for _, carried := range backup.ContractTerms {
		scope := domain.TermsScope(carried.Scope)
		var scopeID int64
		switch scope {
		case domain.TermsForCustomer:
			scopeID = customerIDs[strings.ToLower(carried.ScopeName)]
		case domain.TermsForProject:
			// Keyed by customer and project together, because two customers
			// may each have a project called "Migration".
			scopeID = projectIDs[projectKey(carried.CustomerName, carried.ScopeName)]
		}
		if scopeID == 0 {
			result.Problems = append(result.Problems, fmt.Sprintf(
				"terms refer to %s %q, which is not in the backup",
				carried.Scope, carried.ScopeName))
			continue
		}

		existing, termsErr := s.db.ListContractTerms(ctx, scope, scopeID)
		if termsErr != nil {
			return nil, termsErr
		}
		already := false
		for _, t := range existing {
			if t.EffectiveFrom == carried.EffectiveFrom {
				already = true
				break
			}
		}
		if already {
			result.Skipped++
			continue
		}

		terms := domain.ContractTerms{
			Scope: scope, ScopeID: scopeID,
			EffectiveFrom: carried.EffectiveFrom, Rules: carried.Rules,
			Note: carried.Note,
		}
		if err := terms.Validate(); err != nil {
			result.Problems = append(result.Problems, fmt.Sprintf("terms were invalid: %s", err))
			continue
		}
		if _, err := s.db.CreateContractTerms(ctx, terms); err != nil {
			return nil, err
		}
		result.ContractTerms++
	}

	// The billing history. Matched on the same key the file uses, so restoring
	// twice does not produce two invoices for one month.
	runIDs := map[string]int64{}
	if len(backup.BillingRuns) > 0 {
		existing, runErr := s.db.ListBillingRuns(ctx, 0, 0)
		if runErr != nil {
			return nil, runErr
		}
		for _, run := range existing {
			runIDs[billingRunKey(run)] = run.ID
		}

		for _, carried := range backup.BillingRuns {
			if _, there := runIDs[carried.Key]; there {
				result.Skipped++
				continue
			}
			customerID := customerIDs[strings.ToLower(carried.Customer)]
			if customerID == 0 {
				result.Problems = append(result.Problems, fmt.Sprintf(
					"a billing run refers to customer %q, which is not in the backup",
					carried.Customer))
				continue
			}

			run := domain.BillingRun{
				CustomerID: customerID, StartsOn: carried.StartsOn, EndsOn: carried.EndsOn,
				Reference: carried.Reference, Note: carried.Note, Currency: carried.Currency,
				EntryCount: carried.EntryCount, BillableSeconds: carried.BillableSeconds,
				AmountMinor: carried.AmountMinor,
				CreatedBy:   actor.ID, CreatedAt: carried.CreatedAt,
			}
			if run.CreatedAt.IsZero() {
				run.CreatedAt = s.now()
			}

			var written domain.BillingRun
			if err := s.db.InTx(ctx, func(tx *sql.Tx) error {
				var txErr error
				written, txErr = store.CreateBillingRunTx(ctx, tx, run)
				if txErr != nil {
					return txErr
				}
				// A run that was voided comes back voided. Un-voiding one on
				// restore would make credited time billable again, which is
				// the opposite of what its record says.
				if carried.VoidedAt != nil {
					return store.VoidBillingRunTx(ctx, tx, written.ID, actor.ID,
						carried.VoidedAt.UTC().Format(time.RFC3339))
				}
				return nil
			}); err != nil {
				return nil, err
			}
			runIDs[carried.Key] = written.ID
			result.BillingRuns++
		}
	}

	// The fees, after the runs so each can be re-attached to the invoice it
	// went out on. Matched on scope, day and amount, so restoring twice does
	// not charge a retainer twice.
	if len(backup.Fees) > 0 {
		existing, feeErr := s.db.ListFees(ctx, store.FeeFilter{Scope: store.UnrestrictedScope()})
		if feeErr != nil {
			return nil, feeErr
		}
		seen := map[string]bool{}
		for _, fee := range existing {
			seen[feeKey(fee.CustomerName, fee.ProjectName, fee.ChargedOn, fee.AmountMinor)] = true
		}

		for _, carried := range backup.Fees {
			key := feeKey(carried.Customer, carried.Project, carried.ChargedOn, carried.AmountMinor)
			if seen[key] {
				result.Skipped++
				continue
			}

			fee := domain.Fee{
				ChargedOn: carried.ChargedOn, Description: carried.Description,
				AmountMinor: carried.AmountMinor, Currency: carried.Currency,
				BillingRunID: runIDs[carried.BillingRun],
				CreatedBy:    actor.ID, CreatedAt: s.now(),
			}
			// A fee belongs to a project or to the whole customer, never both.
			if carried.Project != "" {
				fee.ProjectID = projectIDs[projectKey(carried.Customer, carried.Project)]
			} else {
				fee.CustomerID = customerIDs[strings.ToLower(carried.Customer)]
			}
			if fee.CustomerID == 0 && fee.ProjectID == 0 {
				result.Problems = append(result.Problems, fmt.Sprintf(
					"a fee refers to %s, which is not in the backup", carried.Customer))
				continue
			}
			if err := fee.Validate(); err != nil {
				result.Problems = append(result.Problems,
					fmt.Sprintf("a fee was invalid: %s", err))
				continue
			}
			if err := s.db.InTx(ctx, func(tx *sql.Tx) error {
				_, txErr := store.CreateFeeTx(ctx, tx, fee)
				return txErr
			}); err != nil {
				return nil, err
			}
			seen[key] = true
			result.Fees++
		}
	}

	return runIDs, nil
}

// feeKey identifies a charge within a restore: where it is charged, the day,
// and how much. Two identical retainers on one day are indistinguishable and
// restore as one, which is the safer error - the alternative doubles somebody's
// invoice every time they restore.
func feeKey(customer, project, chargedOn string, amountMinor int64) string {
	return strings.Join([]string{
		strings.ToLower(customer), strings.ToLower(project), chargedOn,
		strconv.FormatInt(amountMinor, 10),
	}, "\x1f")
}

// restorePersonalRecords puts back what belongs to a person: their leave,
// their weekday templates and the submission state of their weeks.
//
// They come back as the restoring person's, which is the convention the
// entries already set. See collectTheRest for why, and for what that means in
// a multi-person instance.
func (s *Service) restorePersonalRecords(ctx context.Context, backup Backup, assignmentIDs, people map[string]int64, result *RestoreResult) error {
	actor, err := auth.MustUser(ctx)
	if err != nil {
		return err
	}
	now := s.now()

	// Leave. Matched on kind and span, so restoring twice is harmless.
	if len(backup.Absences) > 0 {
		existing, absErr := s.db.ListAbsences(ctx, actor.ID, "0001-01-01", "9999-12-31")
		if absErr != nil {
			return absErr
		}
		seen := map[string]bool{}
		for _, a := range existing {
			seen[absenceKey(string(a.Kind), a.StartsOn, a.EndsOn)] = true
		}
		for _, carried := range backup.Absences {
			key := absenceKey(carried.Kind, carried.StartsOn, carried.EndsOn)
			if seen[key] {
				result.Skipped++
				continue
			}
			absence := domain.Absence{
				Kind: domain.AbsenceKind(carried.Kind), StartsOn: carried.StartsOn,
				EndsOn: carried.EndsOn, Note: carried.Note,
				CreatedBy: actor.ID, CreatedAt: now,
			}
			// A public holiday belongs to the instance and so to nobody; any
			// other leave belongs to the person it was recorded for, resolved
			// from the file's roster and falling back to the restoring user.
			if !absence.Kind.Everybodys() {
				absence.UserID = personOr(people, carried.Person, actor.ID)
			}
			if err := absence.Validate(); err != nil {
				result.Problems = append(result.Problems, fmt.Sprintf("leave was invalid: %s", err))
				continue
			}
			if err := s.db.InTx(ctx, func(tx *sql.Tx) error {
				_, txErr := store.CreateAbsenceTx(ctx, tx, absence)
				return txErr
			}); err != nil {
				return err
			}
			seen[key] = true
			result.Absences++
		}
	}

	// Weekday templates.
	if len(backup.Routines) > 0 {
		existing, routineErr := s.Routines(ctx, false)
		if routineErr != nil {
			return routineErr
		}
		seen := map[string]bool{}
		for _, r := range existing {
			seen[r.Name] = true
		}
		for _, carried := range backup.Routines {
			if seen[carried.Name] {
				result.Skipped++
				continue
			}
			assignmentID := assignmentIDs[assignmentKey(carried.Customer, carried.Project, carried.Assignment)]
			if assignmentID == 0 {
				result.Problems = append(result.Problems, fmt.Sprintf(
					"the routine %q refers to %s / %s / %s, which is not in the backup",
					carried.Name, carried.Customer, carried.Project, carried.Assignment))
				continue
			}
			routine := domain.Routine{
				UserID: actor.ID, AssignmentID: assignmentID,
				Name: carried.Name, Note: carried.Note, Weekdays: carried.Weekdays,
				StartTime: carried.StartTime, DurationSeconds: carried.DurationSeconds,
				Billable: carried.Billable, Kind: domain.EntryKind(carried.Kind),
				Tags: carried.Tags, Active: carried.Active, SortOrder: carried.SortOrder,
			}
			if err := routine.Validate(); err != nil {
				result.Problems = append(result.Problems, fmt.Sprintf(
					"the routine %q was invalid: %s", carried.Name, err))
				continue
			}
			if _, err := s.db.CreateRoutine(ctx, routine); err != nil {
				return err
			}
			seen[carried.Name] = true
			result.Routines++
		}
	}

	// Which weeks were submitted and approved. Without these a restored
	// instance believes nothing was ever submitted, so every locked week
	// unlocks - the week lock undone by the recovery path rather than by
	// anybody deciding.
	for _, carried := range backup.Periods {
		existing, periodErr := s.db.GetPeriod(ctx, actor.ID, carried.WeekStart)
		if periodErr != nil {
			return periodErr
		}
		// GetPeriod invents an open week for one that has never been stored,
		// so "already there" means one that is not open.
		if existing.Status != "" && existing.Status != domain.PeriodOpen {
			result.Skipped++
			continue
		}
		status := domain.PeriodStatus(carried.Status)
		if status == "" || status == domain.PeriodOpen {
			// An open week is the default state; writing one back says
			// nothing and would overwrite a week that has since been
			// submitted here.
			continue
		}
		period := domain.TimesheetPeriod{
			UserID: personOr(people, carried.Person, actor.ID), WeekStart: carried.WeekStart, Status: status,
			Note: carried.Note, SubmittedSeconds: carried.SubmittedSeconds,
		}
		if carried.SubmittedAt != nil {
			period.SubmittedAt = *carried.SubmittedAt
		}
		if carried.DecidedAt != nil {
			period.DecidedAt = *carried.DecidedAt
			period.DecidedBy = actor.ID
		}
		if err := s.db.UpsertPeriod(ctx, period); err != nil {
			return err
		}
		result.Periods++
	}

	return nil
}

// absenceKey identifies a span of leave within a restore.
func absenceKey(kind, from, to string) string {
	return strings.Join([]string{kind, from, to}, "\x1f")
}

// restoreExpenses creates expenses that are not already present.
//
// "Already present" is the same key an attachment is matched on: project, date,
// description and amount. Two identical receipts on one day are
// indistinguishable and restore as one, which is the safer error - the
// alternative doubles somebody's expense claim every time they restore.
func (s *Service) restoreExpenses(ctx context.Context, backup Backup, projectIDs, people map[string]int64, result *RestoreResult) error {
	if len(backup.Expenses) == 0 {
		return nil
	}
	actor, err := auth.MustUser(ctx)
	if err != nil {
		return err
	}

	existing, err := s.Expenses(ctx, ExpenseFilter{})
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, e := range existing {
		seen[expenseOwnerKey(e.CustomerName, e.ProjectName, e.SpentOn,
			e.Description, e.AmountMinor)] = true
	}

	for _, e := range backup.Expenses {
		key := expenseOwnerKey(e.Customer, e.Project, e.SpentOn, e.Description, e.AmountMinor)
		if seen[key] {
			result.Skipped++
			continue
		}
		projectID, ok := projectIDs[projectKey(e.Customer, e.Project)]
		if !ok {
			result.Problems = append(result.Problems, fmt.Sprintf(
				"an expense refers to %s / %s, which is not in the backup", e.Customer, e.Project))
			continue
		}

		expense := domain.Expense{
			UserID:    personOr(people, e.Person, actor.ID),
			EnteredBy: personOr(people, e.Person, actor.ID),
			ProjectID: projectID,
			SpentOn:   e.SpentOn, Category: e.Category, Description: e.Description,
			AmountMinor: e.AmountMinor, Currency: e.Currency,
			Billable: e.Billable, Reimbursable: e.Reimbursable,
			MarkupPercent: e.MarkupPercent, QuantityMilli: e.QuantityMilli,
			Unit: domain.ExpenseUnit(e.Unit), UnitRateMinor: e.UnitRateMinor,
			// The billed figure travels with the expense rather than being
			// recomputed, so a restored claim is worth what it was worth.
			BilledMinor: e.BilledMinor,
			Status:      domain.EntryStatus(e.Status),
		}
		if expense.Status == "" {
			expense.Status = domain.StatusConfirmed
		}
		if err := expense.Validate(); err != nil {
			result.Problems = append(result.Problems,
				fmt.Sprintf("an expense was invalid: %s", err))
			continue
		}
		created, err := s.db.CreateExpense(ctx, expense)
		if err != nil {
			return err
		}
		result.noteOwner(domain.AttachmentOwnerExpense, key, created.ID)
		seen[key] = true
		result.Expenses++
	}
	return nil
}

// restoreAttachments puts the archived blobs back and re-links them.
//
// Failures here are collected rather than raised. The records have already been
// restored by this point, and abandoning the whole operation because one
// photograph would not decode would leave somebody with a half-finished restore
// and no report of what happened - the worst of both outcomes.
func (s *Service) restoreAttachments(ctx context.Context, reader *archive.Reader, result *RestoreResult) {
	if len(result.attachmentOwners) == 0 {
		return
	}
	if s.blobs == nil {
		result.Problems = append(result.Problems,
			"the archive carries attachments, but attachment storage is not configured")
		return
	}

	actor, err := auth.MustUser(ctx)
	if err != nil {
		result.Problems = append(result.Problems, err.Error())
		return
	}

	for _, wanted := range result.pendingAttachments {
		ownerID, ok := result.attachmentOwners[wanted.OwnerType+"\x00"+wanted.OwnerKey]
		if !ok {
			// The owning record was skipped as already present, or could not be
			// restored. Either way there is nothing to attach to that this
			// restore created.
			result.Skipped++
			continue
		}

		data, err := reader.ReadFile(wanted.Path)
		if err != nil {
			result.Problems = append(result.Problems, fmt.Sprintf(
				"the attachment %q is listed but not in the archive", wanted.Filename))
			continue
		}

		// Through the blob store, so the bytes are hashed and verified on the
		// way in rather than trusted from the archive.
		hash, size, mime, err := s.blobs.Put(bytes.NewReader(data))
		if err != nil {
			result.Problems = append(result.Problems,
				fmt.Sprintf("the attachment %q could not be stored: %s", wanted.Filename, err))
			continue
		}
		if hash != wanted.SHA256 {
			result.Problems = append(result.Problems, fmt.Sprintf(
				"the attachment %q does not match its recorded hash and was not restored",
				wanted.Filename))
			continue
		}

		if _, err := s.db.CreateAttachment(ctx, domain.Attachment{
			OwnerType: wanted.OwnerType, OwnerID: ownerID,
			SHA256: hash, Filename: wanted.Filename, MIME: mime,
			SizeBytes: size, UploadedBy: actor.ID,
		}); err != nil {
			result.Problems = append(result.Problems,
				fmt.Sprintf("the attachment %q could not be linked: %s", wanted.Filename, err))
			continue
		}
		result.Attachments++
	}
}

// --------------------------------------------------------------- files ------

// BackupFile describes a backup on disk.
type BackupFile struct {
	Name      string
	Path      string
	SizeBytes int64
	CreatedAt time.Time
}

// WriteBackupFile writes a backup into the backup directory and returns it.
func (s *Service) WriteBackupFile(ctx context.Context, dir string, opts BackupOptions) (BackupFile, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return BackupFile{}, fmt.Errorf("create backup directory: %w", err)
	}

	name := fmt.Sprintf("timetracker-%s.zip", s.now().UTC().Format("20060102-150405"))
	path := filepath.Join(dir, name)

	// Written to a temporary file and renamed, so an interrupted run never
	// leaves a truncated file that looks like a usable backup.
	temp, err := os.CreateTemp(dir, ".backup-*")
	if err != nil {
		return BackupFile{}, fmt.Errorf("create backup file: %w", err)
	}
	tempName := temp.Name()
	defer func() {
		_ = temp.Close()
		_ = os.Remove(tempName)
	}()

	if err := s.WriteArchive(ctx, temp, opts); err != nil {
		return BackupFile{}, err
	}
	// A backup still in the page cache is no protection against the crash it
	// exists for.
	if err := temp.Sync(); err != nil {
		return BackupFile{}, fmt.Errorf("flush backup: %w", err)
	}
	if err := temp.Close(); err != nil {
		return BackupFile{}, fmt.Errorf("close backup: %w", err)
	}
	if err := os.Chmod(tempName, 0o600); err != nil {
		return BackupFile{}, err
	}
	if err := os.Rename(tempName, path); err != nil {
		return BackupFile{}, fmt.Errorf("store backup: %w", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		return BackupFile{}, err
	}
	return BackupFile{
		Name: name, Path: path, SizeBytes: info.Size(), CreatedAt: info.ModTime(),
	}, nil
}

// ListBackupFiles returns the backups on disk, newest first.
func (s *Service) ListBackupFiles(dir string) ([]BackupFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var files []BackupFile
	for _, entry := range entries {
		// Both extensions: archives written from this release on, and the bare
		// JSON files written before it, which are still perfectly good backups
		// and should not vanish from the listing because the format moved on.
		name := entry.Name()
		if entry.IsDir() {
			continue
		}
		if !strings.HasSuffix(name, ".zip") && !strings.HasSuffix(name, ".json") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, BackupFile{
			Name: entry.Name(), Path: filepath.Join(dir, entry.Name()),
			SizeBytes: info.Size(), CreatedAt: info.ModTime(),
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].CreatedAt.After(files[j].CreatedAt) })
	return files, nil
}

// PruneBackups keeps the newest n backups and removes the rest.
func (s *Service) PruneBackups(dir string, keep int) (int, error) {
	if keep < 1 {
		// Never interpret a misconfiguration as "delete everything".
		return 0, nil
	}
	files, err := s.ListBackupFiles(dir)
	if err != nil || len(files) <= keep {
		return 0, err
	}
	removed := 0
	for _, file := range files[keep:] {
		if err := os.Remove(file.Path); err == nil {
			removed++
		}
	}
	return removed, nil
}

// --------------------------------------------------------------- helpers ----

// describeScope records what a backup covers, as ids and dates.
//
// The readable half is nameScope's, which runs once the catalogue is in hand.
func describeScope(opts BackupOptions) BackupScope {
	scope := BackupScope{
		CustomerID: opts.CustomerID,
		ProjectID:  opts.ProjectID,
	}
	if !opts.From.IsZero() {
		scope.From = opts.From.Format("2006-01-02")
	}
	if !opts.To.IsZero() {
		scope.To = opts.To.Format("2006-01-02")
	}
	scope.Everything = scope.CustomerID == 0 && scope.ProjectID == 0 &&
		scope.From == "" && scope.To == ""
	return scope
}

// nameScope writes the human-readable half of a scope, using the catalogue the
// backup carries.
//
// Separate from describeScope, and called after the catalogue is read, because
// the ids a scope is built from mean nothing to a reader: "customer 1" is not
// an answer to "which backup is this", and the id is not even the same number
// in the instance a backup is restored into. The names come from the document
// itself, so a file read years later still says who it is about.
func nameScope(scope BackupScope, opts BackupOptions,
	customers []domain.Customer, projects []domain.Project) BackupScope {
	if scope.Everything {
		scope.Description = "everything"
		return scope
	}

	var parts []string
	if scope.CustomerID != 0 {
		parts = append(parts, nameOrID("customer", scope.CustomerID, func() string {
			for _, customer := range customers {
				if customer.ID == scope.CustomerID {
					return customer.Name
				}
			}
			return ""
		}))
	}
	if scope.ProjectID != 0 {
		parts = append(parts, nameOrID("project", scope.ProjectID, func() string {
			for _, project := range projects {
				if project.ID == scope.ProjectID {
					return project.Name
				}
			}
			return ""
		}))
	}
	if scope.From != "" {
		parts = append(parts, "from "+scope.From)
	}
	if !opts.To.IsZero() {
		// The last day the backup covers, rather than the exclusive bound the
		// stored field holds: a backup of March that described itself as
		// running "to 2026-04-01" was read as covering a day it does not hold.
		// The stored value stays the bound, so a reader comparing it against an
		// entry's date still gets the right answer.
		parts = append(parts, "to "+opts.To.AddDate(0, 0, -1).Format("2006-01-02"))
	}
	scope.Description = strings.Join(parts, ", ")
	return scope
}

// nameOrID prefers the name and falls back to the id, which is what a scope
// naming a record the backup does not carry leaves to say.
func nameOrID(kind string, id int64, name func() string) string {
	if found := name(); found != "" {
		return found
	}
	return fmt.Sprintf("%s %d", kind, id)
}

func filterCustomers(customers []domain.Customer, id int64) []domain.Customer {
	for _, c := range customers {
		if c.ID == id {
			return []domain.Customer{c}
		}
	}
	return nil
}

func projectKey(customer, project string) string {
	return strings.ToLower(customer) + "\x00" + strings.ToLower(project)
}

func assignmentKey(customer, project, assignment string) string {
	return projectKey(customer, project) + "\x00" + strings.ToLower(assignment)
}

func entryKey(assignmentID int64, started time.Time) string {
	return fmt.Sprintf("%d\x00%d", assignmentID, started.UTC().Unix())
}

// rosterFor is everybody the file's records are attributed to.
//
// Built from the records themselves rather than from the account list, so a
// backup narrowed to one customer carries the people who worked for that
// customer and not the whole staff. Best-effort on the account lookup: a name
// with no account behind it still belongs in the roster, because an entry
// refers to it, and a roster entry with nothing but a name is exactly what a
// local-mode instance has.
func (s *Service) rosterFor(ctx context.Context, backup *Backup) []BackupPerson {
	named := map[string]bool{}
	note := func(name string) {
		if strings.TrimSpace(name) != "" {
			named[name] = true
		}
	}
	for _, entry := range backup.TimeEntries {
		note(entry.Person)
		note(entry.EnteredBy)
	}
	for _, expense := range backup.Expenses {
		note(expense.Person)
	}
	for _, absence := range backup.Absences {
		note(absence.Person)
	}
	for _, period := range backup.Periods {
		note(period.Person)
	}
	if len(named) == 0 {
		return nil
	}

	// The details, where there is an account to read them from. Listed once
	// rather than looked up per name: an instance has few users and a backup
	// can have many thousands of entries.
	details := map[string]domain.User{}
	if users, err := s.db.ListUsers(ctx); err == nil {
		for _, user := range users {
			details[user.DisplayName] = user
		}
	}

	roster := make([]BackupPerson, 0, len(named))
	for name := range named {
		person := BackupPerson{Name: name}
		if user, ok := details[name]; ok {
			person.Email = user.Email
			person.Role = string(user.Role)
			person.TimeZone = user.TimeZone
		}
		roster = append(roster, person)
	}
	// Sorted, so two backups of the same instance are the same bytes.
	sort.Slice(roster, func(a, b int) bool { return roster[a].Name < roster[b].Name })
	return roster
}

// ------------------------------------------------------------ attribution --

// restorePeople resolves the file's roster to this instance's users.
//
// Matched on email first, because a display name is not unique and people
// change theirs, then on display name for a file from a local-mode instance
// that has no accounts at all.
//
// Somebody with no match is created: a person record with no password hash, no
// session and no OIDC subject, inactive, who cannot sign in. That distinction
// is the whole of why this is allowed at all - the omissions listed on Backup
// exist so a backup file does not multiply credentials, and carrying a name is
// a different act from carrying a way in. An administrator who wants them to
// sign in gives them a password on the users screen, which is where that
// decision belongs.
//
// Returns a map from the file's display name to a user id. A name it could not
// resolve is absent, and the records fall back to the restoring user with the
// problem reported - never silently.
func (s *Service) restorePeople(ctx context.Context, backup Backup, result *RestoreResult) (map[string]int64, error) {
	people := map[string]int64{}
	if len(backup.People) == 0 {
		return people, nil
	}

	existing, err := s.db.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	byEmail := map[string]domain.User{}
	byName := map[string]domain.User{}
	for _, user := range existing {
		if user.Email != "" {
			byEmail[strings.ToLower(user.Email)] = user
		}
		byName[user.DisplayName] = user
	}

	for _, carried := range backup.People {
		if strings.TrimSpace(carried.Name) == "" {
			continue
		}
		if carried.Email != "" {
			if user, ok := byEmail[strings.ToLower(carried.Email)]; ok {
				people[carried.Name] = user.ID
				continue
			}
		}
		if user, ok := byName[carried.Name]; ok {
			people[carried.Name] = user.ID
			continue
		}

		created, err := s.db.CreateUser(ctx, domain.User{
			DisplayName: carried.Name,
			Email:       carried.Email,
			Role:        roleOr(carried.Role),
			TimeZone:    timeZoneOr(carried.TimeZone),
			Theme:       "light",
			// Inactive and credential-less: a name, not a way in.
			Active: false,
		})
		if err != nil {
			// Not fatal. An instance that refuses the new person still wants
			// the hours, attributed to the restoring user and reported as
			// such, rather than no restore at all.
			result.Problems = append(result.Problems, fmt.Sprintf(
				"%q could not be added, so their records are attributed to you: %s",
				carried.Name, err))
			continue
		}
		people[carried.Name] = created.ID
		result.People++
		result.Problems = append(result.Problems, fmt.Sprintf(
			"%q was added as an inactive person so their records keep their "+
				"attribution; give them a password on the users screen if they "+
				"should be able to sign in", carried.Name))
	}
	return people, nil
}

// personOr resolves a carried name to a user id, falling back to the actor.
//
// The fallback is reported by the caller rather than here, once per file
// rather than once per entry: four thousand identical problems is not a
// report.
func personOr(people map[string]int64, name string, actor int64) int64 {
	if id, ok := people[name]; ok && id != 0 {
		return id
	}
	return actor
}

// timeZoneOr defaults a restored person's zone.
//
// UTC rather than the restoring user's own: a zone decides which local day an
// hour falls in, and guessing wrong silently moves somebody's days. UTC is
// what the entries themselves carry when they say nothing.
func timeZoneOr(zone string) string {
	if zone == "" {
		return "UTC"
	}
	return zone
}

// roleOr reduces a carried role to one this application knows.
//
// A member by default, which is the least that can do anything: a file naming
// a role this version does not have should not restore somebody as an
// administrator by accident.
func roleOr(role string) domain.Role {
	switch domain.Role(role) {
	case domain.RoleAdmin, domain.RoleManager, domain.RoleMember, domain.RoleClient:
		return domain.Role(role)
	default:
		return domain.RoleMember
	}
}

// reportUnresolvedAttribution names the people a restore could not place.
//
// Their records still come back, attributed to whoever is restoring, which is
// the only honest fallback available: refusing the hours would lose more than
// misplacing them. But it must be said, because an hour in the wrong person's
// timesheet is a figure somebody will invoice from.
func reportUnresolvedAttribution(backup Backup, people map[string]int64, result *RestoreResult) {
	unresolved := map[string]bool{}
	consider := func(name string) {
		if strings.TrimSpace(name) == "" {
			return
		}
		if _, ok := people[name]; !ok {
			unresolved[name] = true
		}
	}
	for _, entry := range backup.TimeEntries {
		consider(entry.Person)
		consider(entry.EnteredBy)
	}
	for _, expense := range backup.Expenses {
		consider(expense.Person)
	}
	for _, absence := range backup.Absences {
		consider(absence.Person)
	}
	for _, period := range backup.Periods {
		consider(period.Person)
	}
	if len(unresolved) == 0 {
		return
	}

	names := make([]string, 0, len(unresolved))
	for name := range unresolved {
		names = append(names, strconv.Quote(name))
	}
	sort.Strings(names)
	result.Problems = append(result.Problems, fmt.Sprintf(
		"the records of %s are attributed to you, because this file does not "+
			"say who they are - a backup written before attribution travelled "+
			"carries the hours without the names", strings.Join(names, ", ")))
}
