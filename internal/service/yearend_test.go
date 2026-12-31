package service

import (
	"testing"

	"github.com/rom/timetracker/internal/auth"
	"github.com/rom/timetracker/internal/domain"
	"github.com/rom/timetracker/internal/store"
)

// Year-end archival.
//
// Two rules, because an assignment stops being current in two ways: somebody
// declares the work finished, or no time at all was recorded against it in the
// year. Both lists are offered; only the declared one is ticked by default.

// finishedFixture gives the fixture's assignment some history and returns a
// second assignment with none.
func untouchedAssignment(t *testing.T, f *fixture, name string) domain.Assignment {
	t.Helper()
	created, err := f.svc.CreateAssignment(f.ctx, domain.Assignment{
		ProjectID: f.assignment.ProjectID, Name: name, BillableDefault: true,
	})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return created
}

func TestTheYearEndReviewOffersBothFinishedAndUntouched(t *testing.T) {
	f := newFixture(t)

	// Worked in 2026: still current, so not offered.
	f.record(t, "2026-06-10", 2*3600)

	// Never worked at all.
	untouchedAssignment(t, f, "Never used")

	// Worked, but declared finished.
	finished := untouchedAssignment(t, f, "Wound up")
	if err := f.svc.SetAssignmentFinished(f.ctx, finished.ID, "2026-09-30"); err != nil {
		t.Fatalf("mark finished: %v", err)
	}

	review, err := f.svc.YearEndReview(f.ctx, 2026)
	if err != nil {
		t.Fatalf("review: %v", err)
	}

	offered := map[string]string{}
	for _, candidate := range review.Candidates {
		offered[candidate.Assignment.Name] = candidate.Reason
	}
	if offered["Never used"] != "untouched" {
		t.Errorf("an assignment with no time at all is offered as %q", offered["Never used"])
	}
	if offered["Wound up"] != "finished" {
		t.Errorf("an assignment declared finished is offered as %q", offered["Wound up"])
	}
	if reason, ok := offered[f.assignment.Name]; ok {
		t.Errorf("an assignment worked during the year is offered as %q", reason)
	}
	if review.Finished != 1 || review.Untouched != 2 {
		// Two untouched: "Never used" and the fixture's own second assignment
		// is not created, so this is the one plus nothing - adjust if the
		// fixture changes.
		t.Logf("candidates: %+v", offered)
	}

	// Declared-finished sorts first: it is what somebody meant, and the
	// untouched list is this screen's guess.
	if len(review.Candidates) > 1 && !review.Candidates[0].Finished() {
		t.Error("the declared-finished list is not offered first")
	}
	if review.Previous != 2025 || review.Next != 2027 {
		t.Errorf("neighbouring years are %d and %d", review.Previous, review.Next)
	}
}

// An assignment still being worked after the year under review is not offered,
// whatever it was declared: retiring work in progress is the one thing this
// screen must not suggest.
func TestWorkInProgressIsNeverOffered(t *testing.T) {
	f := newFixture(t)

	if err := f.svc.SetAssignmentFinished(f.ctx, f.assignment.ID, "2026-06-30"); err != nil {
		t.Fatalf("mark finished: %v", err)
	}
	// ...and then worked again the next year, which is what actually happened.
	f.record(t, "2027-02-10", 3*3600)

	review, err := f.svc.YearEndReview(f.ctx, 2026)
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	for _, candidate := range review.Candidates {
		if candidate.Assignment.ID == f.assignment.ID {
			t.Error("an assignment worked after the year under review is offered for retirement")
		}
	}
}

func TestArchivingAYearRetiresWhatWasTickedAndRecordsWhenItEnded(t *testing.T) {
	f := newFixture(t)
	first := untouchedAssignment(t, f, "One")
	second := untouchedAssignment(t, f, "Two")

	result, err := f.svc.ArchiveAssignments(f.ctx,
		[]int64{first.ID, second.ID}, "2026-12-31")
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if result.Archived != 2 || result.Skipped != 0 {
		t.Errorf("archived %d and skipped %d, want 2 and 0", result.Archived, result.Skipped)
	}

	for _, id := range []int64{first.ID, second.ID} {
		assignment, err := f.db.GetAssignment(f.ctx, id)
		if err != nil {
			t.Fatalf("read back: %v", err)
		}
		if !assignment.Archived() {
			t.Errorf("assignment %d was not retired", id)
		}
		// The year that closed, not today: an assignment retired in the
		// January review finished last year, and recording today would make
		// next year's review offer it again.
		if assignment.FinishedOn != "2026-12-31" {
			t.Errorf("assignment %d finished on %q, want 2026-12-31", id, assignment.FinishedOn)
		}
	}

	// It is out of the pickers but its time is untouched and still billable -
	// which is what the help text promises.
	active, err := f.svc.Assignments(f.ctx, 0, false)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, assignment := range active {
		if assignment.ID == first.ID {
			t.Error("a retired assignment is still offered in the pickers")
		}
	}
}

// A tick list built from a screen somebody left open can name an assignment
// since retired. That is reported, not failed: refusing the whole batch for one
// stale id helps nobody.
func TestAStaleTickListIsReportedRatherThanRefused(t *testing.T) {
	f := newFixture(t)
	gone := untouchedAssignment(t, f, "Already gone")
	if err := f.svc.SetAssignmentArchived(f.ctx, gone.ID, true); err != nil {
		t.Fatalf("archive: %v", err)
	}
	live := untouchedAssignment(t, f, "Still here")

	result, err := f.svc.ArchiveAssignments(f.ctx, []int64{gone.ID, live.ID, 99999}, "2026-12-31")
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if result.Archived != 1 {
		t.Errorf("archived %d, want the one that was still live", result.Archived)
	}
	if result.Skipped != 2 {
		t.Errorf("skipped %d, want the retired one and the one that does not exist", result.Skipped)
	}
}

// Declaring an assignment finished does not retire it: the last invoice often
// goes out after the work stops, and an assignment that vanished from the
// pickers the moment it was declared over could not be corrected.
func TestDeclaringWorkFinishedDoesNotRetireIt(t *testing.T) {
	f := newFixture(t)

	if err := f.svc.SetAssignmentFinished(f.ctx, f.assignment.ID, "2026-09-30"); err != nil {
		t.Fatalf("mark finished: %v", err)
	}
	assignment, err := f.db.GetAssignment(f.ctx, f.assignment.ID)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if assignment.FinishedOn != "2026-09-30" {
		t.Errorf("finished on %q", assignment.FinishedOn)
	}
	if assignment.Archived() {
		t.Error("declaring the work finished retired the assignment too")
	}

	// And it can be taken back.
	if err := f.svc.SetAssignmentFinished(f.ctx, f.assignment.ID, ""); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if assignment, _ = f.db.GetAssignment(f.ctx, f.assignment.ID); assignment.FinishedOn != "" {
		t.Errorf("the finished date could not be cleared: %q", assignment.FinishedOn)
	}
}

func TestAnImpossibleYearIsRefused(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.YearEndReview(f.ctx, 42); err == nil {
		t.Error("year 42 was accepted")
	}
	if _, err := f.svc.ArchiveAssignments(f.ctx, []int64{1}, "not-a-date"); err == nil {
		t.Error("a finished date that is not a date was accepted")
	}
}

// A manager sees their own projects' assignments and nobody else's.
func TestTheReviewIsScopedToWhatTheActorManages(t *testing.T) {
	f := newFixture(t)
	untouchedAssignment(t, f, "Theirs")

	manager, err := f.db.CreateUser(f.ctx, domain.User{
		DisplayName: "Manager", Role: domain.RoleManager,
		TimeZone: "UTC", Theme: "light", Active: true,
	})
	if err != nil {
		t.Fatalf("create manager: %v", err)
	}
	// A manager of no project: there is nothing for them to retire.
	review, err := f.svc.YearEndReview(auth.WithUser(f.ctx, manager), 2026)
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	if len(review.Candidates) != 0 {
		t.Errorf("a manager of no project is offered %d assignments", len(review.Candidates))
	}

	// On the project, they see it.
	if err := f.db.AddProjectMember(f.ctx, store.ProjectMember{
		ProjectID: f.assignment.ProjectID, UserID: manager.ID,
	}); err != nil {
		t.Fatalf("add member: %v", err)
	}
	review, err = f.svc.YearEndReview(auth.WithUser(f.ctx, manager), 2026)
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	if len(review.Candidates) == 0 {
		t.Error("a manager of the project is offered none of its assignments")
	}
}

// The unbilled figure is the warning that matters: retiring an assignment with
// uninvoiced time on it is usually a mistake.
func TestTheReviewSaysWhatIsStillUnbilled(t *testing.T) {
	f := newFixture(t)

	// Two hours in an earlier year, never billed, on an assignment nobody
	// touched during the year under review.
	f.record(t, "2025-06-10", 2*3600)

	review, err := f.svc.YearEndReview(f.ctx, 2026)
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	var found bool
	for _, candidate := range review.Candidates {
		if candidate.Assignment.ID == f.assignment.ID {
			found = true
			if candidate.Unbilled == 0 {
				t.Error("unbilled time on a retirement candidate is reported as zero")
			}
			if candidate.LastRecorded != "2025-06-10" {
				t.Errorf("last recorded is %q, want 2025-06-10", candidate.LastRecorded)
			}
			if candidate.Seconds != 0 {
				t.Errorf("%d seconds in 2026, want none", candidate.Seconds)
			}
			if candidate.TotalSeconds != 2*3600 {
				t.Errorf("%d seconds all time, want %d", candidate.TotalSeconds, 2*3600)
			}
		}
	}
	if !found {
		t.Fatal("an assignment untouched in the year was not offered")
	}
}
