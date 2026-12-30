package domain

import "time"

// Money that is not an hour.
//
// Everything else this application charges for is a quantity times a rate. A
// retainer is not: it is a figure a month whatever happens. Nor is a fixed
// deliverable, or a licence re-charged to a client. A fee is the record for
// those, and it is charged alongside the hours rather than instead of them -
// the engagement is still billed for its time, and this is on top.

// Fee is one charge on a customer or a project.
type Fee struct {
	ID int64
	// Exactly one of CustomerID and ProjectID is set, which the schema
	// enforces as well as this package: an agreement is struck at one level or
	// the other, the same two scopes contract terms use.
	CustomerID int64
	ProjectID  int64
	// ChargedOn is the day it is charged for, as YYYY-MM-DD. A date rather
	// than an instant, like an expense: a charge has a day, not a moment.
	ChargedOn   string
	Description string
	AmountMinor int64
	Currency    string
	// BillingRunID is the invoice it went out on, or zero when it has not been
	// billed. A billed fee is not editable, for the reason a billed hour is
	// not: changing what a customer was charged after the fact makes the
	// invoice silently wrong.
	BillingRunID int64
	CreatedBy    int64
	CreatedAt    time.Time

	// Denormalised for display.
	CustomerName string
	ProjectName  string
}

// Scope names where the fee sits, for a screen that lists both kinds together.
func (f Fee) Scope() string {
	if f.ProjectID != 0 {
		return f.ProjectName
	}
	return f.CustomerName
}

// Billed reports whether this fee has gone out on an invoice.
func (f Fee) Billed() bool { return f.BillingRunID != 0 }

// Validate checks the rules that hold regardless of storage.
func (f Fee) Validate() error {
	// Exactly one scope. Both would be ambiguous about which agreement it
	// belongs to; neither would be a charge against nobody.
	if (f.CustomerID == 0) == (f.ProjectID == 0) {
		return invalid("a fee belongs to a customer or to a project, not both and not neither")
	}
	if _, err := time.Parse("2006-01-02", f.ChargedOn); err != nil {
		return invalid("a fee needs the day it is charged for")
	}
	// Zero is refused rather than stored. A fee of nothing is either a mistake
	// or a note, and a note belongs in the description of something that is
	// actually charged.
	if f.AmountMinor == 0 {
		return invalid("a fee needs an amount")
	}
	// Negative is allowed on purpose: a credit is a fee the other way round,
	// and refusing one would mean the only way to correct an over-charge is to
	// delete the record of it.
	if f.Currency == "" {
		return invalid("a fee needs a currency")
	}
	if len(f.Description) > 200 {
		return invalid("a fee's description is too long")
	}
	return nil
}
