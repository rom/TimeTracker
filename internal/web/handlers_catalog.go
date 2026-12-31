package web

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/rom/timetracker/internal/domain"
	"github.com/rom/timetracker/internal/i18n"
)

// handleAdmin renders the catalogue administration screen: customers, projects
// and assignments, with their colours and icons.
func (s *Server) handleAdmin(w http.ResponseWriter, r *http.Request) {
	if s.refuseClient(w, r) {
		return
	}
	data, err := s.newPageData(r, "Admin", "admin")
	if err != nil {
		s.fail(w, r, err)
		return
	}

	// Archived records are included here, and only here: this is the screen where
	// someone would go to restore one.
	if data.Customers, err = s.svc.Customers(r.Context(), true); err != nil {
		s.fail(w, r, err)
		return
	}
	if data.Projects, err = s.svc.Projects(r.Context(), 0, true); err != nil {
		s.fail(w, r, err)
		return
	}
	if data.Assignments, err = s.svc.Assignments(r.Context(), 0, true); err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "page_admin.html", data)
}

// handleCreateCustomer adds a customer.
func (s *Server) handleCreateCustomer(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}
	rate, err := parseRate(r.FormValue("rate"), r.FormValue("currency"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	_, err = s.svc.CreateCustomer(r.Context(), domain.Customer{
		Name:      r.FormValue("name"),
		Code:      r.FormValue("code"),
		Currency:  r.FormValue("currency"),
		ColourKey: r.FormValue("colour_key"),
		Icon:      r.FormValue("icon"),
		RateMinor: rate,
		// Blank on the quick-add form, which asks for a name and little else.
		// Filled in later on the edit screen, where the export header's fields
		// live together.
		ContactName:    strings.TrimSpace(r.FormValue("contact_name")),
		ContactEmail:   strings.TrimSpace(r.FormValue("contact_email")),
		ContactPhone:   strings.TrimSpace(r.FormValue("contact_phone")),
		BillingAddress: strings.TrimSpace(r.FormValue("billing_address")),
		Reference:      strings.TrimSpace(r.FormValue("reference")),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.refreshOrRedirect(w, r)
}

// handleArchiveCustomer retires a customer, or restores one.
//
// There is no delete. Removing a customer would leave last year's invoices unable
// to say who was billed, so the catalogue only ever archives.
func (s *Server) handleArchiveCustomer(w http.ResponseWriter, r *http.Request) {
	archived := r.FormValue("restore") == ""
	if err := s.svc.SetCustomerArchived(r.Context(), int64Param(r.PathValue("id")), archived); err != nil {
		s.fail(w, r, err)
		return
	}
	s.refreshOrRedirect(w, r)
}

// handleCreateProject adds a project to a customer.
func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}

	rate, err := parseRate(r.FormValue("rate"), r.FormValue("currency"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	budgetSeconds, budgetMinor, err := parseBudget(r, r.FormValue("currency"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	_, err = s.svc.CreateProject(r.Context(), domain.Project{
		CustomerID:      int64Param(r.FormValue("customer_id")),
		Name:            r.FormValue("name"),
		Code:            r.FormValue("code"),
		ColourKey:       r.FormValue("colour_key"),
		Icon:            r.FormValue("icon"),
		BillableDefault: r.FormValue("billable") != "",
		RateMinor:       rate,
		RoundingRule:    r.FormValue("rounding_rule"),
		BudgetSeconds:   budgetSeconds,
		BudgetMinor:     budgetMinor,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.refreshOrRedirect(w, r)
}

// handleArchiveProject retires a project, or restores one.
func (s *Server) handleArchiveProject(w http.ResponseWriter, r *http.Request) {
	archived := r.FormValue("restore") == ""
	if err := s.svc.SetProjectArchived(r.Context(), int64Param(r.PathValue("id")), archived); err != nil {
		s.fail(w, r, err)
		return
	}
	s.refreshOrRedirect(w, r)
}

// handleCreateAssignment adds an assignment - the thing a timer runs against.
func (s *Server) handleCreateAssignment(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}

	rate, err := parseRate(r.FormValue("rate"), r.FormValue("currency"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	_, err = s.svc.CreateAssignment(r.Context(), domain.Assignment{
		ProjectID:       int64Param(r.FormValue("project_id")),
		Name:            r.FormValue("name"),
		Code:            r.FormValue("code"),
		ColourKey:       r.FormValue("colour_key"),
		Icon:            r.FormValue("icon"),
		BillableDefault: r.FormValue("billable") != "",
		RateMinor:       rate,
		Favourite:       r.FormValue("favourite") != "",
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.refreshOrRedirect(w, r)
}

// handleArchiveAssignment retires an assignment, or restores one.
func (s *Server) handleArchiveAssignment(w http.ResponseWriter, r *http.Request) {
	archived := r.FormValue("restore") == ""
	if err := s.svc.SetAssignmentArchived(r.Context(), int64Param(r.PathValue("id")), archived); err != nil {
		s.fail(w, r, err)
		return
	}
	s.refreshOrRedirect(w, r)
}

// handleSetTheme stores the user's theme choice.
//
// The browser applies it immediately without waiting for this to return; the
// round trip exists so the choice follows the person to another device, and so
// the correct theme is applied server-side on the next first paint rather than
// flashing the default.
func (s *Server) handleSetTheme(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}
	theme := r.FormValue("theme")

	// Only a known theme is accepted. The value ends up in an HTML attribute, so
	// an allow-list here is both a correctness and a safety measure.
	valid := false
	for _, known := range availableThemes {
		if theme == known {
			valid = true
			break
		}
	}
	if !valid {
		http.Error(w, "Unknown theme.", http.StatusBadRequest)
		return
	}

	if err := s.svc.SetTheme(r.Context(), theme); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// parseRate reads an hourly rate from a form field into minor units.
// parseBudget reads a project's optional caps: hours, money, either or neither.
//
// A blank field means no cap rather than a cap of zero, which is the whole
// reason these are text inputs rather than numbers that default to 0 - a
// project with a budget of nought hours would report every row as an overrun
// the moment anybody worked on it.
func parseBudget(r *http.Request, currency string) (int64, int64, error) {
	seconds, err := parseHoursAsSeconds(r.FormValue("budget_hours"))
	if err != nil {
		return 0, 0, domainValidation("could not read the hours budget")
	}
	if seconds < 0 {
		return 0, 0, domainValidation("a budget cannot be negative")
	}

	minor, err := parseRate(r.FormValue("budget_amount"), currency)
	if err != nil {
		return 0, 0, domainValidation("could not read the money budget")
	}
	return seconds, minor, nil
}

func parseRate(raw, currency string) (int64, error) {
	if raw == "" {
		return 0, nil
	}
	money, err := domain.ParseMoney(raw, currency)
	if err != nil {
		return 0, domainValidation("could not read the rate: " + err.Error())
	}
	if money.Minor < 0 {
		return 0, domainValidation("a rate cannot be negative")
	}
	return money.Minor, nil
}

// ------------------------------------------------------------------ tags ----

// handleTags renders the tag management screen.
func (s *Server) handleTags(w http.ResponseWriter, r *http.Request) {
	data, err := s.newPageData(r, "", "tags")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.Title = data.Printer.T("tags.title")
	// TagsForAdmin: every control on this screen renames, recolours or deletes,
	// so opening it is administration too.
	if data.Tags, err = s.svc.TagsForAdmin(r.Context()); err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "page_tags.html", data)
}

// handleUpdateTag renames or recolours one.
func (s *Server) handleUpdateTag(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}
	err := s.svc.UpdateTag(r.Context(), domain.Tag{
		ID:        int64Param(r.PathValue("id")),
		Name:      r.FormValue("name"),
		ColourKey: r.FormValue("colour_key"),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/tags", http.StatusSeeOther)
}

// handleDeleteTag removes a tag from every entry carrying it.
func (s *Server) handleDeleteTag(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}

	id := int64Param(r.PathValue("id"))

	// Named with its entry count, because that is the fact that makes this
	// deletion different from the others: a tag is shared by every project and
	// removing one takes it off work everywhere.
	tags, _ := s.svc.TagsForAdmin(r.Context())
	describe := func(*i18n.Printer) string {
		for _, tag := range tags {
			if tag.ID == id {
				// A name and a count: the catalogue has no phrase for "on 14
				// entries" and a number beside the name says it in both
				// languages.
				return fmt.Sprintf("#%s (%d)", tag.Name, tag.EntryCount)
			}
		}
		return ""
	}
	if s.needsConfirming(w, r, describe, "/tags") {
		return
	}

	if err := s.svc.DeleteTag(r.Context(), id); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/tags", http.StatusSeeOther)
}

// handleReindexSearch rebuilds the full-text index.
func (s *Server) handleReindexSearch(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}
	if _, err := s.svc.ReindexSearch(r.Context()); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/tags", http.StatusSeeOther)
}
