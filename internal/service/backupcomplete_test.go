package service

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rom/timetracker/internal/domain"
)

// What a backup carries.
//
// It carried the catalogue, the entries, the expenses and the attachments, and
// declared itself complete. Six tables were not in it, and the worst
// consequence was not losing data: it was that restored time which had been
// invoiced came back unbilled, offered itself for billing again, and became
// editable under a customer's invoice. The feature that exists to stop the
// same fortnight going out twice was undone by the recovery path.
//
// These tests are about what survives the round trip, one table at a time,
// because that is how the omissions happened: each was added to the schema
// without being added here.

// fullInstance gives a fixture with one of everything worth backing up.
func fullInstance(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)

	// Time, tagged, so the tags have something to hang on.
	entry, err := f.svc.CreateEntry(f.ctx, EntryInput{
		AssignmentID: f.assignment.ID, StartedAt: f.now,
		DurationSeconds: 7200, Note: "Billable work",
		BillableFromAssignment: true,
		Tags:                   []string{"incident", "migration"},
	})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}
	_ = entry

	// Dated terms, which decide what work was worth.
	if err := f.svc.SaveContractTerms(f.ctx, domain.ContractTerms{
		Scope: domain.TermsForCustomer, ScopeID: f.customer(t),
		EffectiveFrom: "2026-01-01", Note: "Renewal",
		Rules: domain.RateRules{OvertimeMultiplierPct: 150, ExpenseMarkupPct: 10},
	}); err != nil {
		t.Fatalf("save terms: %v", err)
	}

	// Leave, both kinds.
	if _, err := f.svc.RecordAbsence(f.ctx, AbsenceInput{
		Kind: domain.AbsenceHoliday, StartsOn: "2026-03-23", EndsOn: "2026-03-27",
		Note: "Spring week",
	}); err != nil {
		t.Fatalf("record absence: %v", err)
	}
	if _, err := f.svc.RecordAbsence(f.ctx, AbsenceInput{
		Kind: domain.AbsencePublic, StartsOn: "2026-12-25", EndsOn: "2026-12-25",
		Note: "Christmas Day",
	}); err != nil {
		t.Fatalf("record public holiday: %v", err)
	}

	// A weekday template.
	if err := f.svc.SaveRoutine(f.ctx, domain.Routine{
		AssignmentID: f.assignment.ID, Name: "Standup",
		Weekdays: []int{1, 2, 3, 4, 5}, DurationSeconds: 900, Active: true,
	}); err != nil {
		t.Fatalf("save routine: %v", err)
	}

	// And the invoice that went out.
	if _, err := f.svc.RecordBillingRun(f.ctx, BillingInput{
		CustomerID: f.customer(t),
		StartsOn:   f.now.AddDate(0, 0, -3).Format("2006-01-02"),
		EndsOn:     f.now.AddDate(0, 0, 3).Format("2006-01-02"),
		Reference:  "INV-2026-014",
	}); err != nil {
		t.Fatalf("record billing run: %v", err)
	}

	return f
}

// restoreInto writes a backup of one instance and restores it into another.
func restoreInto(t *testing.T, source *fixture) (*fixture, RestoreResult) {
	t.Helper()

	var buf bytes.Buffer
	if err := source.svc.WriteBackup(source.ctx, &buf, BackupOptions{}); err != nil {
		t.Fatalf("write backup: %v", err)
	}
	target := newFixture(t)
	result, err := target.svc.Restore(target.ctx, bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if len(result.Problems) > 0 {
		t.Fatalf("restore reported problems: %v", result.Problems)
	}
	return target, result
}

// The one that matters: time that has been invoiced must not come back
// billable. Without the billing runs in the file, a restore reopens last
// quarter for billing - which is the failure the runs were built to prevent,
// reintroduced through the recovery path.
func TestRestoredTimeThatWasBilledIsStillBilled(t *testing.T) {
	source := fullInstance(t)
	target, result := restoreInto(t, source)

	if result.BillingRuns != 1 {
		t.Fatalf("restored %d billing runs, want 1", result.BillingRuns)
	}

	runs, err := target.svc.BillingRuns(target.ctx, 0, 10)
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	if len(runs) != 1 || runs[0].Reference != "INV-2026-014" {
		t.Fatalf("the invoice reference did not survive: %+v", runs)
	}

	// The entry points at it, which is what makes "unbilled" true of the
	// right rows.
	entries, err := target.svc.Entries(target.ctx, EntryFilter{})
	if err != nil {
		t.Fatalf("entries: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("%d entries restored, want 1", len(entries))
	}
	if entries[0].BillingRunID != runs[0].ID {
		t.Errorf("the restored entry belongs to run %d, want %d: billed time "+
			"came back billable", entries[0].BillingRunID, runs[0].ID)
	}

	// And so it is not offered for billing a second time.
	candidates, err := target.svc.BillingCandidatesFor(target.ctx, target.customer(t),
		source.now.AddDate(0, 0, -30), source.now.AddDate(0, 0, 30))
	if err != nil {
		t.Fatalf("candidates: %v", err)
	}
	if len(candidates.Entries) != 0 {
		t.Errorf("%d entries offered for billing after a restore, want 0",
			len(candidates.Entries))
	}

	// Nor editable under the invoice.
	if _, err := target.svc.UpdateEntry(target.ctx, entries[0].ID, EntryInput{
		AssignmentID: entries[0].AssignmentID, StartedAt: entries[0].StartedAt,
		DurationSeconds: 3600,
	}); err == nil {
		t.Error("restored billed time was editable")
	}
}

func TestABackupCarriesEverythingItClaimsTo(t *testing.T) {
	source := fullInstance(t)
	target, result := restoreInto(t, source)

	for _, c := range []struct {
		what string
		got  int
	}{
		{"tags", result.Tags},
		{"contract terms", result.ContractTerms},
		{"billing runs", result.BillingRuns},
		{"routines", result.Routines},
	} {
		if c.got == 0 {
			t.Errorf("no %s were restored", c.what)
		}
	}
	// Two absences: a week's holiday and a public holiday.
	if result.Absences != 2 {
		t.Errorf("restored %d absences, want 2", result.Absences)
	}

	// The terms came back with their rate, which is what prices old work.
	terms, err := target.svc.ContractTerms(target.ctx, domain.TermsForCustomer, target.customer(t))
	if err != nil {
		t.Fatalf("read terms: %v", err)
	}
	found := false
	for _, t2 := range terms.Terms {
		if t2.EffectiveFrom == "2026-01-01" && t2.Rules.OvertimeMultiplierPct == 150 {
			found = true
		}
	}
	if !found {
		t.Error("the dated terms did not survive the round trip, so restored " +
			"work is priced against today's defaults rather than the terms in force")
	}

	// The entry kept its tags.
	entries, err := target.svc.Entries(target.ctx, EntryFilter{})
	if err != nil {
		t.Fatalf("entries: %v", err)
	}
	if len(entries) != 1 || len(entries[0].Tags) != 2 {
		t.Errorf("the restored entry carries %v, want two tags",
			func() any {
				if len(entries) == 0 {
					return "no entry"
				}
				return entries[0].Tags
			}())
	}

	// And the leave fills its share of the week, which is the thing absence is
	// for: a restored week off must not read as a week nobody filled in.
	away, err := target.svc.absentDaysFor(target.ctx, target.user.ID,
		time.Date(2026, 3, 23, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 27, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("absent days: %v", err)
	}
	if len(away) != 5 {
		t.Errorf("%d days away after the restore, want 5", len(away))
	}
}

// Restoring the same file twice must not double any of it, which is the
// property that makes a mistaken restore safe. It was already true of entries;
// it has to be true of everything now carried beside them.
func TestRestoringTheNewRecordsTwiceChangesNothing(t *testing.T) {
	source := fullInstance(t)

	var buf bytes.Buffer
	if err := source.svc.WriteBackup(source.ctx, &buf, BackupOptions{}); err != nil {
		t.Fatalf("write backup: %v", err)
	}

	target := newFixture(t)
	if _, err := target.svc.Restore(target.ctx, bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatalf("first restore: %v", err)
	}
	second, err := target.svc.Restore(target.ctx, bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("second restore: %v", err)
	}

	for _, c := range []struct {
		what string
		got  int
	}{
		{"tags", second.Tags},
		{"contract terms", second.ContractTerms},
		{"billing runs", second.BillingRuns},
		{"absences", second.Absences},
		{"routines", second.Routines},
	} {
		if c.got != 0 {
			t.Errorf("the second restore created %d %s; restoring twice must "+
				"not double anything", c.got, c.what)
		}
	}

	runs, err := target.svc.BillingRuns(target.ctx, 0, 10)
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	if len(runs) != 1 {
		t.Errorf("%d billing runs after restoring twice, want 1: a duplicated "+
			"run is a customer invoiced twice in the record", len(runs))
	}
}

// A week that was submitted comes back submitted.
//
// Without the periods in the file a restored instance believes nothing was
// ever submitted, so every locked week unlocks and its entries become
// editable - the week lock undone by the recovery path rather than by anybody
// deciding to reopen anything.
func TestARestoredWeekIsStillLocked(t *testing.T) {
	source := newFixture(t)
	if _, err := source.svc.CreateEntry(source.ctx, EntryInput{
		AssignmentID: source.assignment.ID, StartedAt: source.now,
		DurationSeconds: 3600, Note: "Submitted work",
	}); err != nil {
		t.Fatalf("create entry: %v", err)
	}
	if _, err := source.svc.SubmitWeek(source.ctx, source.now); err != nil {
		t.Fatalf("submit: %v", err)
	}

	target, result := restoreInto(t, source)
	if result.Periods != 1 {
		t.Fatalf("restored %d weeks, want 1", result.Periods)
	}

	view, err := target.svc.Period(target.ctx, source.now)
	if err != nil {
		t.Fatalf("period: %v", err)
	}
	if !view.Period.Locked() {
		t.Errorf("the restored week is %q, want a locked one: a submitted "+
			"timesheet that unlocks on restore is the lock undone by the "+
			"recovery path", view.Period.Status)
	}

	// And the entry inside it is refused, which is what the lock is for.
	entries, err := target.svc.Entries(target.ctx, EntryFilter{})
	if err != nil {
		t.Fatalf("entries: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("%d entries, want 1", len(entries))
	}
	if _, err := target.svc.UpdateEntry(target.ctx, entries[0].ID, EntryInput{
		AssignmentID: entries[0].AssignmentID, StartedAt: entries[0].StartedAt,
		DurationSeconds: 7200,
	}); err == nil {
		t.Error("an entry in a restored submitted week was editable")
	}
}

// A retainer survives a backup, and so does the fact that it was billed.
//
// The same failure the billing runs had: a restored instance that had
// forgotten a fee would not invoice it, and one that had forgotten it was
// billed would invoice it twice. Written as soon as fees existed, because
// adding a table and not adding it here is exactly the omission this file was
// created to fix.
func TestARestoredFeeKeepsItsInvoice(t *testing.T) {
	source := newFixture(t)

	// One billed and one not, so both halves are checked.
	source.retainer(t, "2026-03-01", 50000)
	if _, err := source.svc.RecordBillingRun(source.ctx, BillingInput{
		CustomerID: source.customer(t), StartsOn: "2026-03-01", EndsOn: "2026-03-31",
		Reference: "INV-2026-003",
	}); err != nil {
		t.Fatalf("record run: %v", err)
	}
	source.retainer(t, "2026-04-01", 50000)

	target, result := restoreInto(t, source)
	if result.Fees != 2 {
		t.Fatalf("restored %d fees, want 2", result.Fees)
	}

	fees, err := target.svc.Fees(target.ctx, FeeQuery{})
	if err != nil {
		t.Fatalf("list fees: %v", err)
	}
	if len(fees) != 2 {
		t.Fatalf("%d fees after the restore, want 2", len(fees))
	}

	var billed, unbilled int
	for _, fee := range fees {
		if fee.Billed() {
			billed++
		} else {
			unbilled++
		}
	}
	if billed != 1 || unbilled != 1 {
		t.Errorf("%d billed and %d unbilled after the restore, want one of each: "+
			"a fee that comes back unbilled is a retainer invoiced twice",
			billed, unbilled)
	}

	// And only the unbilled one is offered for the next invoice.
	candidates, err := target.svc.BillingCandidatesFor(target.ctx, target.customer(t),
		time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("candidates: %v", err)
	}
	if len(candidates.Fees) != 1 {
		t.Errorf("%d fees offered after the restore, want the one that was not billed",
			len(candidates.Fees))
	}
}

// TestARestoredCustomerKeepsWhoToAddressItTo.
//
// The client information an export header is addressed with - the point of
// contact, the billing address, the purchase-order reference - travels with
// the customer. An instance restored without it produces timesheets addressed
// to nobody, and somebody edits every one by hand, which is how a wrong
// reference reaches a client.
func TestARestoredCustomerKeepsWhoToAddressItTo(t *testing.T) {
	source := newFixture(t)

	// A customer the target does not already have, so the restore creates it
	// rather than skipping it. Restoring merges by name and leaves an existing
	// record alone - which is the documented behaviour and the right one, but
	// it means the fixture's own customer would prove nothing here.
	if _, err := source.svc.CreateCustomer(source.ctx, domain.Customer{
		Name: "Åkesson & Söner AB", Currency: "SEK",
		ContactName: "Ingrid Åkesson", ContactEmail: "ingrid@example.com",
		ContactPhone:   "+46 8 555 0100",
		BillingAddress: "Box 12, 114 51 Stockholm", Reference: "PO-2026-4471",
	}); err != nil {
		t.Fatalf("create the customer: %v", err)
	}

	target, _ := restoreInto(t, source)

	restored, err := target.svc.Customers(target.ctx, true)
	if err != nil {
		t.Fatalf("list customers: %v", err)
	}
	var got domain.Customer
	for _, c := range restored {
		if c.Name == "Åkesson & Söner AB" {
			got = c
		}
	}
	if got.ID == 0 {
		t.Fatalf("the customer did not come back at all; %d came back", len(restored))
	}

	for _, field := range []struct{ name, want, got string }{
		{"point of contact", "Ingrid Åkesson", got.ContactName},
		{"contact email", "ingrid@example.com", got.ContactEmail},
		{"contact phone", "+46 8 555 0100", got.ContactPhone},
		{"billing address", "Box 12, 114 51 Stockholm", got.BillingAddress},
		{"reference", "PO-2026-4471", got.Reference},
	} {
		if field.got != field.want {
			t.Errorf("the %s did not survive the restore: got %q, want %q",
				field.name, field.got, field.want)
		}
	}
}

// TestARestoredHourStillKnowsWhoseItIs.
//
// Found by round-tripping two installations: every record came back attributed
// to whoever restored it, because nothing in the file said whose it was. That
// did not merely lose information - it asserted something false, and it
// defeated the main reason to hand the file to somebody else, which is for
// them to invoice from it.
func TestARestoredHourStillKnowsWhoseItIs(t *testing.T) {
	source := newServerFixture(t)
	assignment, colleague := source.team(t)

	// An hour of the administrator's own, and an hour of the colleague's.
	if _, err := source.svc.CreateEntry(source.ctx, EntryInput{
		AssignmentID: assignment.ID, StartedAt: source.now,
		DurationSeconds: 3600, Billable: true, Note: "Mine",
	}); err != nil {
		t.Fatalf("record mine: %v", err)
	}
	if _, err := source.svc.CreateEntry(source.asUser(colleague), EntryInput{
		AssignmentID: assignment.ID, StartedAt: source.now.Add(2 * time.Hour),
		DurationSeconds: 7200, Billable: true, Note: "Theirs",
	}); err != nil {
		t.Fatalf("record theirs: %v", err)
	}

	var buf bytes.Buffer
	if err := source.svc.WriteBackup(source.ctx, &buf, BackupOptions{}); err != nil {
		t.Fatalf("write backup: %v", err)
	}

	// The file names both people.
	var carried Backup
	if err := json.Unmarshal(buf.Bytes(), &carried); err != nil {
		t.Fatalf("parse the backup: %v", err)
	}
	roster := map[string]bool{}
	for _, person := range carried.People {
		roster[person.Name] = true
	}
	if !roster[colleague.DisplayName] {
		t.Errorf("the roster does not name the colleague: %+v", carried.People)
	}
	for _, entry := range carried.TimeEntries {
		if entry.Person == "" {
			t.Errorf("an entry carries no person: %+v", entry)
		}
	}

	// Into a second, separate installation.
	target := newServerFixture(t)
	result, err := target.svc.Restore(target.ctx, bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("restore: %v", err)
	}

	// The colleague exists there now, as a name rather than as a way in.
	people, err := target.db.ListUsers(target.ctx)
	if err != nil {
		t.Fatalf("list users: %v", err)
	}
	var restored *domain.User
	for i := range people {
		if people[i].DisplayName == colleague.DisplayName {
			restored = &people[i]
		}
	}
	if restored == nil {
		t.Fatalf("the colleague was not restored; %d people exist: %+v", len(people), people)
	}
	if restored.Active {
		t.Error("a restored person is active, so a backup file has created a " +
			"login where there was none")
	}
	if result.People == 0 {
		t.Error("the restore reports adding nobody")
	}

	// And the hours are theirs, not the restoring user's.
	entries, err := target.svc.Entries(target.ctx, EntryFilter{
		From: source.now.AddDate(0, 0, -1), To: source.now.AddDate(0, 0, 2),
		UserID: restored.ID,
	})
	if err != nil {
		t.Fatalf("their entries: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("%d entries attributed to the colleague, want 1", len(entries))
	}
	if entries[0].DurationSeconds != 7200 {
		t.Errorf("the colleague's entry is %ds, want 7200 - the wrong hour was "+
			"attributed to them", entries[0].DurationSeconds)
	}
	if entries[0].Note != "Theirs" {
		t.Errorf("the colleague's entry reads %q", entries[0].Note)
	}
}

// A file written before attribution travelled still restores, with its records
// attributed to whoever restores it - and says so rather than leaving somebody
// to discover it on an invoice.
func TestAFileWithNoAttributionSaysWhereItsHoursWent(t *testing.T) {
	source := newFixture(t)
	source.record(t, "2026-03-10", 2*3600)

	var buf bytes.Buffer
	if err := source.svc.WriteBackup(source.ctx, &buf, BackupOptions{}); err != nil {
		t.Fatalf("write backup: %v", err)
	}

	// Strip the roster, as an older file has none, but leave the records'
	// person names in place: that is exactly the shape that cannot be
	// resolved.
	var carried Backup
	if err := json.Unmarshal(buf.Bytes(), &carried); err != nil {
		t.Fatalf("parse: %v", err)
	}
	carried.People = nil
	for i := range carried.TimeEntries {
		carried.TimeEntries[i].Person = "Somebody Else"
	}
	stripped, err := json.Marshal(carried)
	if err != nil {
		t.Fatalf("re-encode: %v", err)
	}

	target := newFixture(t)
	result, err := target.svc.Restore(target.ctx, bytes.NewReader(stripped))
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if result.Entries == 0 {
		t.Fatal("the hours did not come back at all")
	}

	var said bool
	for _, problem := range result.Problems {
		if strings.Contains(problem, "Somebody Else") {
			said = true
		}
	}
	if !said {
		t.Errorf("the restore did not say whose records it reattributed: %v",
			result.Problems)
	}
}

// TestABackupOfATeamHoldsTheWholeTeamsWork.
//
// The bug this is named after: every personal record type defaulted to the
// backing-up user's own, so an administrator's backup of a two-person instance
// held one person's hours - while the file declared its scope "everything".
//
// It survived the completeness work because every test of that work used a
// single-user fixture, where own-only and everybody's are the same set. This
// one uses a team on purpose.
func TestABackupOfATeamHoldsTheWholeTeamsWork(t *testing.T) {
	f := newServerFixture(t)
	assignment, colleague := f.team(t)
	theirs := f.asUser(colleague)

	if _, err := f.svc.CreateEntry(f.ctx, EntryInput{
		AssignmentID: assignment.ID, StartedAt: f.now,
		DurationSeconds: 3600, Note: "Mine",
	}); err != nil {
		t.Fatalf("record mine: %v", err)
	}
	if _, err := f.svc.CreateEntry(theirs, EntryInput{
		AssignmentID: assignment.ID, StartedAt: f.now.Add(2 * time.Hour),
		DurationSeconds: 7200, Note: "Theirs",
	}); err != nil {
		t.Fatalf("record theirs: %v", err)
	}

	// An expense and a week of theirs too, since each record type had its own
	// copy of the same mistake.
	if _, err := f.svc.CreateExpense(theirs, ExpenseInput{
		ProjectID: assignment.ProjectID, SpentOn: f.now.Format("2006-01-02"),
		Category: "travel", Description: "Their taxi", Amount: "100",
	}); err != nil {
		t.Fatalf("their expense: %v", err)
	}

	backup, err := f.svc.CreateBackup(f.ctx, BackupOptions{})
	if err != nil {
		t.Fatalf("backup: %v", err)
	}

	if len(backup.TimeEntries) != 2 {
		notes := make([]string, 0, len(backup.TimeEntries))
		for _, entry := range backup.TimeEntries {
			notes = append(notes, entry.Note)
		}
		t.Errorf("the backup holds %d entries (%v), want both people's - a file "+
			"that says its scope is everything and carries one person's hours is "+
			"the failure this test is named after", len(backup.TimeEntries), notes)
	}

	var theirExpense bool
	for _, expense := range backup.Expenses {
		if expense.Description == "Their taxi" {
			theirExpense = true
		}
	}
	if !theirExpense {
		t.Errorf("the backup holds %d expenses and none of them is the "+
			"colleague's", len(backup.Expenses))
	}

	// And the scope it declares is the scope it has.
	if !backup.Scope.Everything {
		t.Errorf("the backup does not declare itself complete: %+v", backup.Scope)
	}
}
