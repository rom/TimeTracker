package service

import (
	"errors"
	"testing"
	"time"

	"github.com/rom/timetracker/internal/auth"
	"github.com/rom/timetracker/internal/domain"
)

// Charging for something that is not an hour.
//
// A retainer, a fixed deliverable, a licence re-charged to a client. Charged
// alongside the time rather than instead of it: the engagement is still billed
// for its hours and this is on top, which is the decision behind the shape.

// retainer puts a fee on the fixture's customer.
func (f *fixture) retainer(t *testing.T, chargedOn string, minor int64) domain.Fee {
	t.Helper()

	fee, err := f.svc.RecordFee(f.ctx, FeeInput{
		CustomerID: f.customer(t), ChargedOn: chargedOn,
		Description: "Monthly retainer", AmountMinor: minor, Currency: "SEK",
	})
	if err != nil {
		t.Fatalf("record fee: %v", err)
	}
	return fee
}

func TestAFeeIsChargedBesideTheHoursRatherThanInsteadOfThem(t *testing.T) {
	f := newFixture(t)

	// Two hours of billable work, and a retainer in the same month.
	f.record(t, "2026-03-10", 2*3600)
	f.retainer(t, "2026-03-01", 50000)

	from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)

	candidates, err := f.svc.BillingCandidatesFor(f.ctx, f.customer(t), from, to)
	if err != nil {
		t.Fatalf("candidates: %v", err)
	}
	if len(candidates.Entries) != 1 {
		t.Fatalf("%d entries to bill, want 1", len(candidates.Entries))
	}
	if len(candidates.Fees) != 1 || candidates.FeesMinor != 50000 {
		t.Fatalf("%d fees totalling %d, want 1 totalling 50000",
			len(candidates.Fees), candidates.FeesMinor)
	}
	// The hours are still billed. A fee that replaced them would be a
	// different feature.
	if candidates.AmountMinor == 0 {
		t.Error("the hours stopped being billed once a fee existed")
	}
	if candidates.Total() != candidates.AmountMinor+candidates.FeesMinor {
		t.Error("the invoice total is not the hours plus the fees")
	}
}

func TestAFeeGoesOutOnceAndOnlyOnce(t *testing.T) {
	f := newFixture(t)
	f.retainer(t, "2026-03-01", 50000)

	run, err := f.svc.RecordBillingRun(f.ctx, BillingInput{
		CustomerID: f.customer(t), StartsOn: "2026-03-01", EndsOn: "2026-03-31",
		Reference: "INV-1",
	})
	if err != nil {
		t.Fatalf("record run: %v", err)
	}
	if run.FeeCount != 1 || run.FeesMinor != 50000 {
		t.Errorf("the run says %d fees totalling %d, want 1 totalling 50000",
			run.FeeCount, run.FeesMinor)
	}
	// The total is the invoice total: the hours plus the fees. There were no
	// hours here, so it is the fee.
	if run.AmountMinor != 50000 {
		t.Errorf("the run's total is %d, want 50000", run.AmountMinor)
	}

	// And it is not offered again.
	after, err := f.svc.BillingCandidatesFor(f.ctx, f.customer(t),
		time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("candidates: %v", err)
	}
	if len(after.Fees) != 0 {
		t.Errorf("%d fees still offered after billing them", len(after.Fees))
	}

	// Nor editable under the invoice, for the reason a billed hour is not.
	fees, err := f.svc.Fees(f.ctx, FeeQuery{})
	if err != nil {
		t.Fatalf("list fees: %v", err)
	}
	if len(fees) != 1 || !fees[0].Billed() {
		t.Fatalf("the fee does not read as billed: %+v", fees)
	}
	if _, err := f.svc.UpdateFee(f.ctx, fees[0].ID, FeeInput{
		ChargedOn: "2026-03-01", AmountMinor: 99999, Currency: "SEK",
	}); !errors.Is(err, ErrValidation) {
		t.Errorf("editing a billed fee returned %v, want a refusal", err)
	}
	if err := f.svc.DeleteFee(f.ctx, fees[0].ID); !errors.Is(err, ErrValidation) {
		t.Errorf("deleting a billed fee returned %v, want a refusal", err)
	}
}

// Voiding a run releases its fees as well as its hours. A run that released
// the hours and kept the retainer would leave that retainer unbillable for
// ever.
func TestVoidingARunReleasesItsFees(t *testing.T) {
	f := newFixture(t)
	f.retainer(t, "2026-03-01", 50000)

	run, err := f.svc.RecordBillingRun(f.ctx, BillingInput{
		CustomerID: f.customer(t), StartsOn: "2026-03-01", EndsOn: "2026-03-31",
	})
	if err != nil {
		t.Fatalf("record run: %v", err)
	}
	if err := f.svc.VoidBillingRun(f.ctx, run.ID); err != nil {
		t.Fatalf("void: %v", err)
	}

	after, err := f.svc.BillingCandidatesFor(f.ctx, f.customer(t),
		time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("candidates: %v", err)
	}
	if len(after.Fees) != 1 {
		t.Errorf("%d fees offered after voiding the run, want 1", len(after.Fees))
	}
}

// A period with no time but a retainer on it is not an empty period.
func TestARetainerAloneIsWorthAnInvoice(t *testing.T) {
	f := newFixture(t)
	f.retainer(t, "2026-03-01", 50000)

	if _, err := f.svc.RecordBillingRun(f.ctx, BillingInput{
		CustomerID: f.customer(t), StartsOn: "2026-03-01", EndsOn: "2026-03-31",
	}); err != nil {
		t.Errorf("a month with a retainer and no hours was refused: %v", err)
	}
}

func TestAFeeBelongsToExactlyOneScope(t *testing.T) {
	f := newFixture(t)

	project, err := f.db.GetProject(f.ctx, f.assignment.ProjectID)
	if err != nil {
		t.Fatalf("read project: %v", err)
	}

	for _, c := range []struct {
		name  string
		input FeeInput
	}{
		{"neither", FeeInput{ChargedOn: "2026-03-01", AmountMinor: 100, Currency: "SEK"}},
		{"both", FeeInput{
			CustomerID: f.customer(t), ProjectID: project.ID,
			ChargedOn: "2026-03-01", AmountMinor: 100, Currency: "SEK",
		}},
		{"no amount", FeeInput{
			CustomerID: f.customer(t), ChargedOn: "2026-03-01", Currency: "SEK",
		}},
		{"no day", FeeInput{
			CustomerID: f.customer(t), AmountMinor: 100, Currency: "SEK",
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := f.svc.RecordFee(f.ctx, c.input); err == nil {
				t.Error("accepted")
			}
		})
	}

	// A fee on a project is fine, and reads as that project's.
	fee, err := f.svc.RecordFee(f.ctx, FeeInput{
		ProjectID: project.ID, ChargedOn: "2026-03-01",
		Description: "Fixed deliverable", AmountMinor: 250000, Currency: "SEK",
	})
	if err != nil {
		t.Fatalf("record a project fee: %v", err)
	}
	if fee.Scope() == "" {
		t.Error("a project fee does not say what it is charged to")
	}

	// A credit is a fee the other way round, and is allowed: refusing one
	// would mean the only way to correct an over-charge is to delete the
	// record of it.
	if _, err := f.svc.RecordFee(f.ctx, FeeInput{
		CustomerID: f.customer(t), ChargedOn: "2026-03-02",
		Description: "Credit", AmountMinor: -50000, Currency: "SEK",
	}); err != nil {
		t.Errorf("a credit was refused: %v", err)
	}
}

// Charging a customer is the customer's administrator's, which is the same
// authority that sets their rates and makes their billing runs. Agreeing a
// retainer is that act.
func TestAMemberCannotChargeAFee(t *testing.T) {
	f := newFixture(t)

	stranger, err := f.db.CreateUser(f.ctx, domain.User{
		DisplayName: "Member", Role: domain.RoleMember,
		TimeZone: "UTC", Theme: "light", Active: true,
	})
	if err != nil {
		t.Fatalf("create member: %v", err)
	}

	office, _ := officeContext(t, f)
	memberCtx := auth.WithUser(f.ctx, stranger)

	if _, err := office.RecordFee(memberCtx, FeeInput{
		CustomerID: f.customer(t), ChargedOn: "2026-03-01",
		AmountMinor: 50000, Currency: "SEK",
	}); err == nil {
		t.Error("a member charged a customer a retainer")
	}
	if _, err := office.Fees(memberCtx, FeeQuery{}); err == nil {
		t.Error("a member read what customers are charged beyond their hours")
	}
}

// Correcting and removing one that has not gone out.
func TestAFeeCanBeCorrectedUntilItIsBilled(t *testing.T) {
	f := newFixture(t)
	fee := f.retainer(t, "2026-03-01", 50000)

	read, err := f.svc.Fee(f.ctx, fee.ID)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if read.Scope() == "" || read.AmountMinor != 50000 {
		t.Fatalf("the fee came back as %+v", read)
	}

	updated, err := f.svc.UpdateFee(f.ctx, fee.ID, FeeInput{
		ChargedOn: "2026-03-05", Description: "Retainer, revised",
		AmountMinor: 60000, Currency: "SEK",
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.AmountMinor != 60000 || updated.ChargedOn != "2026-03-05" {
		t.Errorf("the correction did not land: %+v", updated)
	}

	// A correction is checked like a new one.
	if _, err := f.svc.UpdateFee(f.ctx, fee.ID, FeeInput{
		ChargedOn: "2026-03-05", AmountMinor: 0, Currency: "SEK",
	}); err == nil {
		t.Error("a fee was corrected to nothing")
	}

	// And it goes in the bin rather than out of existence, like every other
	// deletion (ADR-0037).
	if err := f.svc.DeleteFee(f.ctx, fee.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := f.svc.Fee(f.ctx, fee.ID); err == nil {
		t.Error("a deleted fee was still readable")
	}
	deleted, err := f.svc.RecentlyDeleted(f.ctx)
	if err != nil {
		t.Fatalf("read the bin: %v", err)
	}
	found := false
	for _, record := range deleted {
		if record.Kind == "fee" {
			found = true
		}
	}
	if !found {
		t.Error("a deleted fee is not in the recycle bin, so it cannot be undone")
	}
}

// A fee that does not exist is not found, rather than an empty one.
func TestAMissingFeeIsNotFound(t *testing.T) {
	f := newFixture(t)

	if _, err := f.svc.Fee(f.ctx, 404); err == nil {
		t.Error("a fee that does not exist was read without error")
	}
	if _, err := f.svc.UpdateFee(f.ctx, 404, FeeInput{
		ChargedOn: "2026-03-01", AmountMinor: 100, Currency: "SEK",
	}); err == nil {
		t.Error("a fee that does not exist was corrected")
	}
	if err := f.svc.DeleteFee(f.ctx, 404); err == nil {
		t.Error("a fee that does not exist was deleted")
	}
}
