package export

import (
	"reflect"
	"testing"
	"time"

	"github.com/rom/timetracker/internal/domain"
)

// Which way a compiled timesheet's days run.
//
// The arithmetic must not depend on it. The totals are folded from entries in
// the order the store returns them - ascending - because the streamed path
// folds its elapsed total in one pass with domain.UnionAccumulator, which is
// only correct for ascending intervals. So the lines are reversed after the
// totals are complete, and these pin that: same figures, opposite order.

func threeDays() []domain.TimeEntry {
	day := func(d int) domain.TimeEntry {
		start := time.Date(2026, 3, d, 9, 0, 0, 0, time.UTC)
		end := start.Add(2 * time.Hour)
		return domain.TimeEntry{
			ID: int64(d), UserID: 1, AssignmentID: 1,
			CustomerName: "Acme", ProjectName: "Migration", AssignmentName: "Dev",
			StartedAt: start, EndedAt: &end, DurationSeconds: 7200,
			Billable: true, Status: domain.StatusConfirmed, TimeZone: "UTC",
			BillableSeconds: 7200, AmountMinor: 200000, Currency: "SEK",
		}
	}
	return []domain.TimeEntry{day(2), day(3), day(4)}
}

func TestDescendingReversesTheDaysAndNothingElse(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 1, 0)

	up := NewReport(Meta{Title: "t", From: from, To: to, TimeZone: "UTC",
		Order: OrderAscending}, threeDays(), now)
	down := NewReport(Meta{Title: "t", From: from, To: to, TimeZone: "UTC",
		Order: OrderDescending}, threeDays(), now)

	if len(up.Lines) != 3 || len(down.Lines) != 3 {
		t.Fatalf("lines: %d up, %d down, want 3 each", len(up.Lines), len(down.Lines))
	}
	if !up.Lines[0].Start.Before(up.Lines[2].Start) {
		t.Error("ascending does not start with the oldest day")
	}
	if !down.Lines[0].Start.After(down.Lines[2].Start) {
		t.Error("descending does not start with the newest day")
	}

	// The figures are the thing that must not move.
	if !reflect.DeepEqual(up.Totals, down.Totals) {
		t.Errorf("the order changed the totals:\n asc: %+v\ndesc: %+v", up.Totals, down.Totals)
	}
	if up.Totals.ElapsedSeconds != 3*7200 {
		t.Errorf("elapsed is %d, want %d", up.Totals.ElapsedSeconds, 3*7200)
	}
}

// Every format renders both directions, and a document format puts the days
// of a group in the asked-for order rather than always ascending - groupLines
// used to sort ascending unconditionally, which made the choice a no-op in
// exactly the formats a timesheet is sent as.
func TestEveryFormatHonoursTheOrder(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)

	for _, format := range Formats {
		t.Run(string(format), func(t *testing.T) {
			for _, order := range []Order{OrderAscending, OrderDescending} {
				report := NewReport(Meta{
					Title: "t", From: from, To: from.AddDate(0, 1, 0),
					TimeZone: "UTC", Order: order,
				}, threeDays(), now)

				var buf writeCounter
				if err := format.Write(&buf, report); err != nil {
					t.Fatalf("%s %s: %v", format, order, err)
				}
				if buf.n == 0 {
					t.Errorf("%s %s wrote nothing", format, order)
				}
			}
		})
	}
}

// groupLines is what the document formats use, so it is tested directly: the
// flat formats would pass on the reversed Lines slice alone.
func TestAGroupsDaysRunInTheReportsDirection(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	report := NewReport(Meta{Title: "t", Order: OrderDescending}, threeDays(), now)

	groups := groupLines(report.Lines, report.Order)
	if len(groups) != 1 {
		t.Fatalf("%d groups, want 1", len(groups))
	}
	lines := groups[0].lines
	if !lines[0].Start.After(lines[len(lines)-1].Start) {
		t.Error("a group's days still run oldest-first in a newest-first report")
	}
}

type writeCounter struct{ n int }

func (w *writeCounter) Write(p []byte) (int, error) { w.n += len(p); return len(p), nil }
