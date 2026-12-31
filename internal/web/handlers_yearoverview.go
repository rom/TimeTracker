package web

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rom/timetracker/internal/domain"
	"github.com/rom/timetracker/internal/service"
)

// handleYearOverview renders one year from several angles at once.
//
// Which customers, projects and assignments had time in the year - the roll
// call - and where the hours went, compiled per customer, per project, per
// assignment and per month. All four compilations are shown together rather
// than behind a picker: reading the same year four ways is the point, and the
// expensive part is reading the entries, which happens once.
func (s *Server) handleYearOverview(w http.ResponseWriter, r *http.Request) {
	if s.sentToTheirOwnListing(w, r) {
		return
	}

	data, err := s.newPageData(r, "", "reports")
	if err != nil {
		s.fail(w, r, err)
		return
	}

	year := overviewYear(r, s.svc.Now())
	overview, err := s.svc.YearOverview(r.Context(), year)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.YearOverview = &overview
	data.Title = data.Printer.T("yearoverview.title", year)

	s.render(w, r, "page_year_overview.html", data)
}

// overviewYear is the year being looked at.
//
// The query string if it says, this year otherwise. Unlike the year-end
// review, January does not roll back to last year: this screen is read to look
// at a year rather than to close one, and somebody opening it in January is as
// likely to be watching the new year start.
func overviewYear(r *http.Request, now time.Time) int {
	if asked, err := strconv.Atoi(r.URL.Query().Get("year")); err == nil {
		if asked >= 1970 && asked <= 9999 {
			return asked
		}
	}
	return now.Year()
}

// handleYearOverviewExport writes the year's compilations as CSV.
//
// The compilation rather than the entries. The export links elsewhere give the
// underlying rows, which is a different and much longer document: somebody
// exporting this screen wants the figures on it - what each customer, project,
// assignment and month came to - not the four thousand entries behind them.
//
// One table rather than four stacked blocks, with the dimension as a column.
// Blocks separated by blank lines read well on paper and break every parser;
// a dimension column keeps it sortable and filterable, which is what a
// spreadsheet is for. The roll call needs no rows of its own because the
// assignment rows carry their customer and project.
func (s *Server) handleYearOverviewExport(w http.ResponseWriter, r *http.Request) {
	if s.sentToTheirOwnListing(w, r) {
		return
	}

	year := overviewYear(r, s.svc.Now())
	overview, err := s.svc.YearOverview(r.Context(), year)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	filename := fmt.Sprintf("timetracker-%d-overview.csv", year)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", contentDisposition(filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")

	// The same byte-order mark the entry CSV writes, so a spreadsheet opens it
	// as UTF-8 rather than guessing at the customer names.
	if _, err := w.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return
	}

	out := csv.NewWriter(w)
	defer out.Flush()

	header := []string{"dimension", "name", "customer", "project",
		"hours", "seconds", "share_percent"}
	if overview.Money {
		header = append(header, "amount", "currency")
	}
	if err := out.Write(header); err != nil {
		return
	}

	for _, dimension := range overview.Order {
		report := overview.By[dimension]
		for _, row := range report.Rows {
			customer, project := "", ""
			switch dimension {
			case service.GroupByCustomer:
				customer = row.Label
			case service.GroupByProject:
				customer, project = row.Detail, row.Label
			case service.GroupByAssignment:
				customer, project = splitPath(row.Detail)
			}

			record := []string{
				string(dimension), row.Label, customer, project,
				domain.FormatDecimalHours(row.Seconds),
				strconv.FormatInt(row.Seconds, 10),
				strconv.Itoa(row.Percent),
			}
			if overview.Money {
				// A row that spans currencies has no figure to write, so both
				// columns are left empty rather than carrying a sum of unlike
				// things under one of the codes. A blank is a value a
				// spreadsheet handles; "8165.00 SEK" that is really kronor
				// plus euros is not.
				amount, currency := "", ""
				if !row.Mixed {
					amount = domain.Money{Minor: row.AmountMinor, Currency: row.Currency}.Decimal()
					currency = row.Currency
				}
				record = append(record, amount, currency)
			}
			if err := out.Write(record); err != nil {
				return
			}
		}
	}
}

// splitPath separates "customer · project" as the assignment grouping writes it.
func splitPath(detail string) (customer, project string) {
	customer, project, found := strings.Cut(detail, " · ")
	if !found {
		return detail, ""
	}
	return customer, project
}
