package web

import (
	"net/http"
	"strings"

	"github.com/rom/timetracker/internal/domain"
	"github.com/rom/timetracker/internal/i18n"
	"github.com/rom/timetracker/internal/service"
)

// Charging for something that is not an hour.
//
// On the billing screen rather than a screen of its own, because a fee is only
// ever read in the same breath as what is still to invoice: "Acme's hours for
// March, plus the retainer". A separate screen would mean checking two places
// before raising one invoice.

// handleRecordFee adds a charge to a customer or a project.
func (s *Server) handleRecordFee(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}

	input, err := s.feeInputFromForm(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if _, err := s.svc.RecordFee(r.Context(), input); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, feeReturnURL(r), http.StatusSeeOther)
}

// handleUpdateFee saves a correction.
func (s *Server) handleUpdateFee(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}

	input, err := s.feeInputFromForm(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if _, err := s.svc.UpdateFee(r.Context(), int64Param(r.PathValue("id")), input); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, feeReturnURL(r), http.StatusSeeOther)
}

// handleDeleteFee removes one, recoverably.
func (s *Server) handleDeleteFee(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}

	id := int64Param(r.PathValue("id"))
	fee, readErr := s.svc.Fee(r.Context(), id)
	describe := func(p *i18n.Printer) string {
		if readErr != nil {
			return ""
		}
		what := fee.Scope() + " · " + fee.ChargedOn
		if fee.Description != "" {
			what += " · " + fee.Description
		}
		return what
	}
	if s.needsConfirming(w, r, describe, feeReturnURL(r)) {
		return
	}

	if err := s.svc.DeleteFee(r.Context(), id); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, feeReturnURL(r), http.StatusSeeOther)
}

// feeInputFromForm reads the fields the two forms share.
func (s *Server) feeInputFromForm(r *http.Request) (service.FeeInput, error) {
	// Money is entered in major units on every form in this application and
	// turned into minor units by the domain, which does it with integer
	// arithmetic throughout - see docs/adr/0014-exact-money-and-duration.md,
	// and the architecture test in this package that scans for the floating
	// point parser by name. (That scan is a substring match, which an earlier
	// draft of this very comment tripped by naming it.)
	currency := r.FormValue("currency")
	money, err := domain.ParseMoney(r.FormValue("amount"), currency)
	if err != nil {
		return service.FeeInput{}, domainValidation("that amount could not be read: " + err.Error())
	}
	return service.FeeInput{
		CustomerID:  int64Param(r.FormValue("customer")),
		ProjectID:   int64Param(r.FormValue("project")),
		ChargedOn:   r.FormValue("charged_on"),
		Description: r.FormValue("description"),
		AmountMinor: money.Minor,
		Currency:    money.Currency,
	}, nil
}

// feeReturnURL sends the browser back to the billing screen it came from,
// keeping whatever customer and range were being looked at.
func feeReturnURL(r *http.Request) string {
	// Only a path on this site, and only one that starts at the root: a
	// redirect built from a form field is an open redirect if it is not
	// checked, and "//evil.example" is a URL that looks like a path.
	back := r.FormValue("back")
	if strings.HasPrefix(back, "/") && !strings.HasPrefix(back, "//") {
		return back
	}
	return "/billing"
}
