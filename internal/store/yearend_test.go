package store

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/rom/timetracker/internal/domain"
)

// AssignmentActivity is one query rather than three per assignment, so the
// year-end screen for a large instance does not issue a thousand of them.
// These pin what it sums.
func TestAssignmentActivitySumsTheYearAndAllTime(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()

	user, created := seed(t, db)
	// Read back, because CreateAssignment echoes its input and CustomerID is a
	// denormalised display field the joining queries populate - a billing run
	// built from the echoed value names customer 0 and fails the foreign key.
	assignment, err := db.GetAssignment(ctx, created.ID)
	if err != nil {
		t.Fatalf("read assignment: %v", err)
	}

	// A real run, because billing_run_id is a foreign key: an entry cannot
	// claim to have been invoiced by a run that does not exist.
	var runID int64
	if err := db.InTx(ctx, func(tx *sql.Tx) error {
		run, err := CreateBillingRunTx(ctx, tx, domain.BillingRun{
			CustomerID: assignment.CustomerID, StartsOn: "2026-06-01", EndsOn: "2026-06-30",
			Reference: "INV-1", Currency: "SEK", CreatedBy: user.ID,
		})
		runID = run.ID
		return err
	}); err != nil {
		t.Fatalf("billing run: %v", err)
	}

	record := func(day string, seconds int64, status domain.EntryStatus, billed int64) {
		t.Helper()
		started, perr := time.Parse("2006-01-02", day)
		if perr != nil {
			t.Fatalf("parse %s: %v", day, perr)
		}
		ended := started.Add(time.Duration(seconds) * time.Second)
		if _, err := db.CreateEntry(ctx, domain.TimeEntry{
			UserID: user.ID, EnteredBy: user.ID, AssignmentID: assignment.ID,
			StartedAt: started, EndedAt: &ended, DurationSeconds: seconds,
			Billable: true, Status: status, TimeZone: "UTC",
			BillingRunID: billed,
		}); err != nil {
			t.Fatalf("record %s: %v", day, err)
		}
	}

	record("2026-03-10", 3600, domain.StatusConfirmed, 0)     // in year, unbilled
	record("2026-06-10", 7200, domain.StatusConfirmed, runID) // in year, billed
	record("2025-06-10", 1800, domain.StatusConfirmed, 0)     // earlier year
	// Not time anybody worked yet, by the same rule every other total uses: an
	// assignment must not read as busy because somebody proposed hours on it.
	record("2026-09-10", 9999, domain.StatusPending, 0)

	activity, err := db.AssignmentActivity(ctx, UnrestrictedScope(), 2026)
	if err != nil {
		t.Fatalf("activity: %v", err)
	}
	seen, ok := activity[assignment.ID]
	if !ok {
		t.Fatal("the assignment is not in the activity map")
	}

	if seen.Seconds != 3600+7200 {
		t.Errorf("%d seconds in 2026, want %d", seen.Seconds, 3600+7200)
	}
	if seen.TotalSeconds != 3600+7200+1800 {
		t.Errorf("%d seconds all time, want %d", seen.TotalSeconds, 3600+7200+1800)
	}
	if seen.Unbilled != 3600+1800 {
		t.Errorf("%d unbilled, want %d: only time no run has covered", seen.Unbilled, 3600+1800)
	}
	if seen.LastRecorded != "2026-06-10" {
		t.Errorf("last recorded is %q, want the latest confirmed day", seen.LastRecorded)
	}
}

// An assignment nobody ever recorded against is simply absent from the map,
// which is what lets the review read a zero without a second query.
func TestAnAssignmentWithNoTimeIsAbsentFromTheActivity(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()

	activity, err := db.AssignmentActivity(ctx, UnrestrictedScope(), 2026)
	if err != nil {
		t.Fatalf("activity: %v", err)
	}
	if len(activity) != 0 {
		t.Errorf("an empty instance reports %d assignments with activity", len(activity))
	}
}
