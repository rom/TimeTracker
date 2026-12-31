package service

import (
	"testing"
	"time"

	"github.com/rom/timetracker/internal/domain"
)

// One year read several ways at once.
//
// The roll call and the four compilations are built from the same entries, so
// they have to agree. They did not have to - the roll call is nested from the
// assignment compilation rather than read separately, which is what makes them
// agree by construction - and these pin that.

// aYearOfWork records time across two customers, three assignments and three
// months, and returns the overview.
func aYearOfWork(t *testing.T, f *fixture) YearOverview {
	t.Helper()

	// The fixture's own assignment: Acme / Migration / Development.
	// January deliberately lighter than March, so a chronological order and a
	// largest-first order are distinguishable - the test below refuses to
	// pass if they ever stop being.
	f.record(t, "2026-01-12", 2*3600)
	f.record(t, "2026-01-13", 1*3600)
	f.record(t, "2026-03-10", 4*3600)

	// A second assignment under the same project.
	second, err := f.svc.CreateAssignment(f.ctx, domain.Assignment{
		ProjectID: f.assignment.ProjectID, Name: "Meetings", BillableDefault: true,
	})
	if err != nil {
		t.Fatalf("second assignment: %v", err)
	}
	start, err := time.Parse("2006-01-02T15:04:05Z", "2026-03-11T09:00:00Z")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, err := f.svc.CreateEntry(f.ctx, EntryInput{
		AssignmentID: second.ID, StartedAt: start,
		DurationSeconds: 3600, BillableFromAssignment: true,
	}); err != nil {
		t.Fatalf("record against the second assignment: %v", err)
	}

	// And a year before, which must not appear.
	f.record(t, "2025-11-02", 8*3600)

	overview, err := f.svc.YearOverview(f.ctx, 2026)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	return overview
}

func TestTheYearOverviewAgreesWithItself(t *testing.T) {
	f := newFixture(t)
	overview := aYearOfWork(t, f)

	const want = (2 + 1 + 4 + 1) * 3600
	if overview.Totals.SummedSeconds != want {
		t.Errorf("the year totals %d seconds, want %d (last year's hours leaked in)",
			overview.Totals.SummedSeconds, want)
	}

	// Every compilation of the same year totals the same, whichever way it is
	// cut. This is the assertion the aggregation guard's exemption for
	// rollCall points at.
	for _, dimension := range overview.Order {
		report := overview.By[dimension]
		if report.Totals.SummedSeconds != want {
			t.Errorf("the %s compilation totals %d, want %d",
				dimension, report.Totals.SummedSeconds, want)
		}
		var summed int64
		for _, row := range report.Rows {
			summed += row.Seconds
		}
		if summed != want {
			t.Errorf("the %s rows add to %d, want %d", dimension, summed, want)
		}
	}

	// And so does the roll call, at all three of its levels.
	var customers, projects, assignments int64
	for _, customer := range overview.Worked {
		customers += customer.Seconds
		for _, project := range customer.Projects {
			projects += project.Seconds
			for _, assignment := range project.Assignments {
				assignments += assignment.Seconds
			}
		}
	}
	for _, level := range []struct {
		name  string
		total int64
	}{
		{"customers", customers}, {"projects", projects}, {"assignments", assignments},
	} {
		if level.total != want {
			t.Errorf("the roll call's %s add to %d, want %d - the roll call "+
				"disagrees with the compilation printed beside it",
				level.name, level.total, want)
		}
	}
}

func TestTheRollCallNamesEveryLevel(t *testing.T) {
	f := newFixture(t)
	overview := aYearOfWork(t, f)

	if len(overview.Worked) != 1 {
		t.Fatalf("%d customers worked for, want 1: %+v", len(overview.Worked), overview.Worked)
	}
	customer := overview.Worked[0]
	if customer.Name != "Acme" {
		t.Errorf("the customer is %q", customer.Name)
	}
	if len(customer.Projects) != 1 {
		t.Fatalf("%d projects, want 1", len(customer.Projects))
	}
	project := customer.Projects[0]
	if project.Name != "Migration" {
		t.Errorf("the project is %q", project.Name)
	}
	if len(project.Assignments) != 2 {
		t.Fatalf("%d assignments, want 2: %+v", len(project.Assignments), project.Assignments)
	}
	// Largest first within a project.
	if project.Assignments[0].Seconds < project.Assignments[1].Seconds {
		t.Error("a project's assignments are not largest-first")
	}
}

// Months are the one grouping with an order of their own, so they are sorted
// chronologically rather than largest-first: a year read month by month is a
// shape, and sorting it by size destroys the thing somebody opened it to see.
func TestTheMonthlyCompilationRunsInCalendarOrder(t *testing.T) {
	f := newFixture(t)
	overview := aYearOfWork(t, f)

	months := overview.By[GroupByMonth].Rows
	if len(months) != 2 {
		t.Fatalf("%d months, want January and March: %+v", len(months), months)
	}
	if months[0].Label != "January 2026" || months[1].Label != "March 2026" {
		t.Errorf("months out of order: %q then %q", months[0].Label, months[1].Label)
	}
	// March holds more hours than January, so largest-first would have
	// reversed them - which is what makes this a real assertion.
	if months[0].Seconds >= months[1].Seconds {
		t.Fatalf("this test no longer distinguishes the two orders: %d then %d",
			months[0].Seconds, months[1].Seconds)
	}
}

func TestAnEmptyYearSaysSo(t *testing.T) {
	f := newFixture(t)

	overview, err := f.svc.YearOverview(f.ctx, 2026)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if len(overview.Worked) != 0 {
		t.Errorf("a year with no time reports %d customers", len(overview.Worked))
	}
	if overview.Totals.SummedSeconds != 0 {
		t.Errorf("a year with no time totals %d seconds", overview.Totals.SummedSeconds)
	}
	// Every dimension is still present, so the screen renders empty tables
	// rather than missing sections.
	for _, dimension := range overview.Order {
		if _, ok := overview.By[dimension]; !ok {
			t.Errorf("the %s compilation is missing entirely", dimension)
		}
	}
}

func TestAnImpossibleOverviewYearIsRefused(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.YearOverview(f.ctx, 12); err == nil {
		t.Error("year 12 was accepted")
	}
}

// TestARowSpanningCurrenciesIsNotAFigure.
//
// A customer, project or assignment row cannot span currencies - a customer
// has one. A month row crosses customers and can: November holding Swedish and
// Dutch work used to report their sum under whichever currency it saw first,
// which states a number that is true of nothing. The hours are still right.
//
// GroupByPerson has always had the same exposure, for the same reason, and is
// fixed by the same flag.
func TestARowSpanningCurrenciesIsNotAFigure(t *testing.T) {
	f := newFixture(t)

	// The fixture's customer bills in one currency; a second customer in
	// another, worked in the same month.
	f.record(t, "2026-11-10", 2*3600)

	other, err := f.svc.CreateCustomer(f.ctx, domain.Customer{
		Name: "Nordic Freight", Currency: "EUR", RateMinor: 9500,
	})
	if err != nil {
		t.Fatalf("customer: %v", err)
	}
	project, err := f.svc.CreateProject(f.ctx, domain.Project{
		CustomerID: other.ID, Name: "Fleet", BillableDefault: true,
	})
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	assignment, err := f.svc.CreateAssignment(f.ctx, domain.Assignment{
		ProjectID: project.ID, Name: "Integration", BillableDefault: true,
	})
	if err != nil {
		t.Fatalf("assignment: %v", err)
	}
	start, err := time.Parse("2006-01-02T15:04:05Z", "2026-11-11T09:00:00Z")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, err := f.svc.CreateEntry(f.ctx, EntryInput{
		AssignmentID: assignment.ID, StartedAt: start,
		DurationSeconds: 3 * 3600, BillableFromAssignment: true,
	}); err != nil {
		t.Fatalf("record: %v", err)
	}

	overview, err := f.svc.YearOverview(f.ctx, 2026)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}

	months := overview.By[GroupByMonth].Rows
	if len(months) != 1 {
		t.Fatalf("%d months, want one: %+v", len(months), months)
	}
	november := months[0]

	if !november.Mixed {
		t.Error("a month holding two currencies does not say so, so its amount " +
			"will be printed as a figure under one of them")
	}
	// The hours are unaffected: it is only the money that is not a number.
	if november.Seconds != 5*3600 {
		t.Errorf("the month totals %d seconds, want %d", november.Seconds, 5*3600)
	}

	// And the per-customer rows, which cannot span currencies, are not marked.
	for _, row := range overview.By[GroupByCustomer].Rows {
		if row.Mixed {
			t.Errorf("customer row %q is marked as spanning currencies", row.Label)
		}
	}
}
