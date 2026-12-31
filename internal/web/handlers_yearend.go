package web

import (
	"net/http"
	"strconv"
	"time"
)

// handleYearEnd renders the year-end review.
//
// A list of what can be retired, with the figures needed to decide: when time
// was last recorded against each assignment, how much it holds in the closing
// year and altogether, and how much of it nobody has invoiced yet.
func (s *Server) handleYearEnd(w http.ResponseWriter, r *http.Request) {
	if s.sentToTheirOwnListing(w, r) {
		return
	}

	data, err := s.newPageData(r, "", "admin")
	if err != nil {
		s.fail(w, r, err)
		return
	}

	year := reviewYear(r, s.svc.Now())
	review, err := s.svc.YearEndReview(r.Context(), year)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.YearEnd = &review
	data.Title = data.Printer.T("yearend.title", year)

	s.render(w, r, "page_yearend.html", data)
}

// reviewYear is the year under review.
//
// The query string if it says, otherwise the year that is closing. In January
// that is last year, not this one: somebody opening this screen on the second
// of January is tidying up the year that just ended, and offering them a year
// three days old would offer nothing at all.
func reviewYear(r *http.Request, now time.Time) int {
	if asked, err := strconv.Atoi(r.URL.Query().Get("year")); err == nil {
		if asked >= 1970 && asked <= 9999 {
			return asked
		}
	}
	if now.Month() == time.January {
		return now.Year() - 1
	}
	return now.Year()
}

// handleArchiveYearEnd retires the ticked assignments.
func (s *Server) handleArchiveYearEnd(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}

	// The checkboxes all carry the same name, which is what makes a selection
	// a list rather than four hundred fields.
	var ids []int64
	for _, raw := range r.Form["assignment"] {
		if id := int64Param(raw); id != 0 {
			ids = append(ids, id)
		}
	}
	year := reviewYear(r, s.svc.Now())
	// The last day of the year under review, as the day the work finished,
	// where nobody has recorded one. Not today's date: an assignment retired
	// in the January review finished last year, and recording today would make
	// next year's review offer it again as something that ended in the new
	// year.
	finishedOn := ""
	if len(ids) > 0 {
		finishedOn = time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	}

	result, err := s.svc.ArchiveAssignments(r.Context(), ids, finishedOn)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	// The review again, with what just happened on it, rather than a redirect
	// that drops the count. An archival can skip some of what it was given -
	// an assignment somebody else retired while this screen was open - and
	// saying how many were skipped is the useful part. Re-read rather than
	// reused, so the list shown is the list that is now true.
	data, err := s.newPageData(r, "", "admin")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	review, err := s.svc.YearEndReview(r.Context(), year)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.YearEnd = &review
	data.Archived = &result
	data.Title = data.Printer.T("yearend.title", year)
	s.render(w, r, "page_yearend.html", data)
}

// handleAssignmentFinished records or clears the day an assignment's work ended.
//
// Separate from archiving on purpose: declaring an assignment over does not
// retire it, because the last invoice usually goes out after the work stops.
func (s *Server) handleAssignmentFinished(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.svc.SetAssignmentFinished(r.Context(),
		int64Param(r.PathValue("id")), r.FormValue("finished_on")); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}
