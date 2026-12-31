package web

import (
	"net/url"
	"strings"
	"testing"
)

// One year read four ways at once, and exported as the compilation rather than
// as the entries behind it.

func seedAYear(t *testing.T, srv *Server) {
	t.Helper()

	post(t, srv, "/customers", url.Values{"name": {"Acme"}, "currency": {"SEK"}, "rate": {"1250"}})
	post(t, srv, "/projects", url.Values{"customer_id": {"1"}, "name": {"Migration"}, "billable": {"on"}})
	post(t, srv, "/assignments", url.Values{"project_id": {"1"}, "name": {"Development"}, "billable": {"on"}})
	post(t, srv, "/assignments", url.Values{"project_id": {"1"}, "name": {"Meetings"}, "billable": {"on"}})

	for _, e := range []struct{ assignment, date, duration string }{
		{"1", "2026-01-12", "4h"},
		{"1", "2026-03-10", "8h"},
		{"2", "2026-03-11", "2h"},
	} {
		post(t, srv, "/entries", url.Values{
			"assignment_id": {e.assignment}, "date": {e.date},
			"start": {"09:00"}, "duration": {e.duration}, "billable": {"on"},
		})
	}
}

func TestTheYearOverviewShowsTheRollCallAndEveryCompilation(t *testing.T) {
	srv, _ := newTestServer(t)
	seedAYear(t, srv)

	body := get(t, srv, "/reports/year?year=2026").Body.String()

	// The roll call, at all three levels.
	for _, want := range []string{"Acme", "Migration", "Development", "Meetings"} {
		if !strings.Contains(body, want) {
			t.Errorf("the roll call does not name %q", want)
		}
	}
	// And one heading per compilation.
	for _, want := range []string{
		"Hours per customer", "Hours per project",
		"Hours per assignment", "Hours per month",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the overview is missing %q", want)
		}
	}
	// Months in calendar order, not largest-first: March holds more than
	// January, so a size order would reverse them.
	january := strings.Index(body, "January 2026")
	march := strings.Index(body, "March 2026")
	if january < 0 || march < 0 {
		t.Fatalf("the months are not on the page: january=%d march=%d", january, march)
	}
	if january > march {
		t.Error("the monthly compilation is not in calendar order")
	}
	// The year's own total.
	if !strings.Contains(body, "14h 00m") {
		t.Error("the year's total is not on the page")
	}
}

func TestAYearWithNoTimeSaysSo(t *testing.T) {
	srv, _ := newTestServer(t)
	seedCatalogue(t, srv)

	body := get(t, srv, "/reports/year?year=2009").Body.String()
	if !strings.Contains(body, "No time was recorded in 2009") {
		t.Errorf("an empty year does not say so:\n%s", firstTable(body))
	}
}

// The export is the compilation, not the four thousand entries behind it: one
// table with the dimension as a column, so a spreadsheet can sort and filter
// it rather than having to parse blocks separated by blank lines.
func TestTheYearExportIsTheCompilation(t *testing.T) {
	srv, _ := newTestServer(t)
	seedAYear(t, srv)

	rec := get(t, srv, "/reports/year/export.csv?year=2026")
	if rec.Code != 200 {
		t.Fatalf("GET the export = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
		t.Errorf("content type is %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, "2026-overview.csv") {
		t.Errorf("the download is named %q", got)
	}

	body := rec.Body.String()
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(body, "\ufeff")), "\n")
	if len(lines) < 2 {
		t.Fatalf("the export has %d lines", len(lines))
	}
	if !strings.HasPrefix(lines[0], "dimension,name,customer,project,hours,seconds,share_percent") {
		t.Errorf("unexpected header: %q", lines[0])
	}

	// Every dimension is represented, and an assignment row carries the path
	// the roll call is nested from.
	seen := map[string]bool{}
	var assignmentRow string
	for _, line := range lines[1:] {
		dimension, _, _ := strings.Cut(line, ",")
		seen[dimension] = true
		if dimension == "assignment" && strings.Contains(line, "Development") {
			assignmentRow = line
		}
	}
	for _, want := range []string{"customer", "project", "assignment", "month"} {
		if !seen[want] {
			t.Errorf("the export has no %s rows", want)
		}
	}
	if !strings.Contains(assignmentRow, "Acme") || !strings.Contains(assignmentRow, "Migration") {
		t.Errorf("an assignment row does not carry its customer and project: %q", assignmentRow)
	}
}
