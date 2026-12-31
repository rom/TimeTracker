package service

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/rom/timetracker/internal/domain"
)

// The yearly overview: what a whole year was spent on.
//
// Two questions, which the existing summary could not answer together. Which
// customers, projects and assignments were worked on at all in a given year -
// a roll call, for the accountant who wants to know who was a client in 2026 -
// and where the hours went, which is the summary's own question asked over
// twelve months at once.
//
// Built from Summarise rather than from SQL of its own, for the reason that
// file gives: the scope rules, the client narrowing and the money projection
// are enforced in the entry search, and a report with its own query would be a
// second place to get them wrong.

// YearOverview is one year's work, from several angles at once.
type YearOverview struct {
	Year int
	// Previous and Next are the neighbouring years, for the screen's links.
	Previous int
	Next     int

	// Worked is the roll call: every customer that had time in the year, with
	// its projects and their assignments beneath it.
	Worked []YearCustomer

	// By is the hour compilation, one report per dimension, keyed by grouping.
	// Every dimension is computed rather than only the one asked for: the
	// screen shows them together, and the expensive part is reading the
	// entries, which happens once.
	By map[GroupBy]SummaryReport
	// Order is the dimensions in the order the screen should show them.
	Order []GroupBy

	// Totals is the year, and Money whether figures may be shown at all.
	Totals domain.Totals
	Money  bool
	// Currency and Mixed carry the same meaning as on SummaryReport, and
	// AmountMinor is the year's money - the same figure whichever way the year
	// is cut, carried here so the screen does not have to reach into By for
	// it. A template cannot index a map whose key is a named string type with
	// a literal, which is how this was found.
	Currency    string
	Mixed       bool
	AmountMinor int64
}

// YearCustomer is one customer's year in the roll call.
type YearCustomer struct {
	Name     string
	Seconds  int64
	Projects []YearProject
}

// YearProject is one project's year, with the assignments worked under it.
type YearProject struct {
	Name        string
	Seconds     int64
	Assignments []YearAssignment
}

// YearAssignment is one assignment's year.
type YearAssignment struct {
	Name    string
	Seconds int64
}

// yearDimensions are the hour compilations the overview carries, in the order
// the screen shows them: the three levels of the catalogue, then the calendar.
var yearDimensions = []GroupBy{
	GroupByCustomer, GroupByProject, GroupByAssignment, GroupByMonth,
}

// YearOverview summarises one year.
func (s *Service) YearOverview(ctx context.Context, year int) (YearOverview, error) {
	if year < 1970 || year > 9999 {
		return YearOverview{}, fmt.Errorf("%w: %d is not a year", ErrValidation, year)
	}

	from := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	// Summarise takes an inclusive end and adds the day itself, so this is the
	// last day of the year rather than the first of the next.
	to := time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC)

	overview := YearOverview{
		Year: year, Previous: year - 1, Next: year + 1,
		By:    make(map[GroupBy]SummaryReport, len(yearDimensions)),
		Order: yearDimensions,
	}

	for _, dimension := range yearDimensions {
		report, err := s.Summarise(ctx, from, to, dimension)
		if err != nil {
			return YearOverview{}, err
		}
		overview.By[dimension] = report
	}

	// The totals are the same whichever way the year is cut, so they are taken
	// from the first dimension rather than summed again.
	first := overview.By[yearDimensions[0]]
	overview.Totals = first.Totals
	overview.Money = first.Money
	overview.Currency = first.Currency
	overview.Mixed = first.Mixed
	overview.AmountMinor = first.AmountMinor

	// The roll call, built from the assignment grouping: its rows already name
	// all three levels, so the nesting needs no further reading.
	overview.Worked = rollCall(overview.By[GroupByAssignment])

	return overview, nil
}

// rollCall nests the assignment rows under their project and customer.
//
// The assignment grouping carries "customer · project" as each row's detail
// line, which is the path this needs. Parsed from that rather than re-read
// from the catalogue, so the roll call cannot disagree with the compilation
// printed beside it - and so an assignment whose project was renamed appears
// under the name the hours were recorded against.
func rollCall(report SummaryReport) []YearCustomer {
	type projectKey struct{ customer, project string }

	customerSeconds := map[string]int64{}
	projectSeconds := map[projectKey]int64{}
	assignments := map[projectKey][]YearAssignment{}

	for _, row := range report.Rows {
		customer, project := splitDetail(row.Detail)
		key := projectKey{customer, project}

		customerSeconds[customer] += row.Seconds
		projectSeconds[key] += row.Seconds
		assignments[key] = append(assignments[key], YearAssignment{
			Name: row.Label, Seconds: row.Seconds,
		})
	}

	projectsOf := map[string][]YearProject{}
	for key, seconds := range projectSeconds {
		rows := assignments[key]
		sort.Slice(rows, func(a, b int) bool {
			if rows[a].Seconds != rows[b].Seconds {
				return rows[a].Seconds > rows[b].Seconds
			}
			return rows[a].Name < rows[b].Name
		})
		projectsOf[key.customer] = append(projectsOf[key.customer], YearProject{
			Name: key.project, Seconds: seconds, Assignments: rows,
		})
	}

	out := make([]YearCustomer, 0, len(customerSeconds))
	for name, seconds := range customerSeconds {
		projects := projectsOf[name]
		sort.Slice(projects, func(a, b int) bool {
			if projects[a].Seconds != projects[b].Seconds {
				return projects[a].Seconds > projects[b].Seconds
			}
			return projects[a].Name < projects[b].Name
		})
		out = append(out, YearCustomer{Name: name, Seconds: seconds, Projects: projects})
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Seconds != out[b].Seconds {
			return out[a].Seconds > out[b].Seconds
		}
		return out[a].Name < out[b].Name
	})
	return out
}

// splitDetail separates "customer · project" as the assignment grouping writes
// it.
//
// A customer or project name may itself contain the separator - it is an
// ordinary character - so this splits on the first one only, which is where
// groupOf put it.
func splitDetail(detail string) (customer, project string) {
	const separator = " · "
	for i := 0; i+len(separator) <= len(detail); i++ {
		if detail[i:i+len(separator)] == separator {
			return detail[:i], detail[i+len(separator):]
		}
	}
	return nameOr(detail), "—"
}
