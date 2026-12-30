package store

import (
	"context"
	"testing"
	"time"

	"github.com/rom/timetracker/internal/domain"
)

// Fee storage.
//
// The listing is the part worth testing here: a fee hangs off a customer or
// one of its projects, and "what is Acme charged beyond its hours" has to mean
// both - otherwise a retainer agreed on a project is invisible from the
// customer it is actually billed to.

// feeFixture gives a database with a customer, a project, and one fee on each.
func feeFixture(t *testing.T) (*DB, context.Context, int64, int64) {
	t.Helper()

	db := newTestDB(t)
	ctx := context.Background()
	user, assignment := seed(t, db)

	project, err := db.GetProject(ctx, assignment.ProjectID)
	if err != nil {
		t.Fatalf("read project: %v", err)
	}

	for _, fee := range []domain.Fee{
		{CustomerID: project.CustomerID, ChargedOn: "2026-03-01",
			Description: "Retainer", AmountMinor: 50000, Currency: "SEK"},
		{ProjectID: project.ID, ChargedOn: "2026-04-01",
			Description: "Fixed deliverable", AmountMinor: 250000, Currency: "SEK"},
	} {
		fee.CreatedBy = user.ID
		fee.CreatedAt = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
		if _, err := CreateFeeTx(ctx, db.write, fee); err != nil {
			t.Fatalf("create fee: %v", err)
		}
	}
	return db, ctx, project.CustomerID, project.ID
}

func TestACustomersFeesIncludeItsProjects(t *testing.T) {
	db, ctx, customerID, projectID := feeFixture(t)

	all, err := db.ListFees(ctx, FeeFilter{
		CustomerID: customerID, Scope: UnrestrictedScope(),
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(all) != 2 {
		t.Errorf("%d fees for the customer, want both: a retainer agreed on a "+
			"project is still billed to the customer", len(all))
	}
	// Newest charge first, which is the order an invoice is raised in.
	if len(all) == 2 && all[0].ChargedOn < all[1].ChargedOn {
		t.Error("the listing is oldest first")
	}

	// One project means that project alone.
	some, err := db.ListFees(ctx, FeeFilter{
		ProjectID: projectID, Scope: UnrestrictedScope(),
	})
	if err != nil {
		t.Fatalf("list by project: %v", err)
	}
	if len(some) != 1 {
		t.Errorf("%d fees for the project, want 1", len(some))
	}
	if len(some) == 1 && some[0].ProjectName == "" {
		t.Error("a project fee came back without the project's name")
	}
}

func TestAFeeListingNarrowsByDayAndByWhetherItIsBilled(t *testing.T) {
	db, ctx, customerID, _ := feeFixture(t)

	march, err := db.ListFees(ctx, FeeFilter{
		CustomerID: customerID, From: "2026-03-01", To: "2026-03-31",
		Scope: UnrestrictedScope(),
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(march) != 1 {
		t.Errorf("%d fees charged in March, want 1", len(march))
	}

	// Stamp one, and the unbilled listing drops it.
	stamped, err := StampFeesTx(ctx, db.write, 9, []int64{1})
	if err != nil {
		t.Fatalf("stamp: %v", err)
	}
	if stamped != 1 {
		t.Fatalf("stamped %d, want 1", stamped)
	}
	unbilled, err := db.ListFees(ctx, FeeFilter{
		CustomerID: customerID, UnbilledOnly: true, Scope: UnrestrictedScope(),
	})
	if err != nil {
		t.Fatalf("list unbilled: %v", err)
	}
	if len(unbilled) != 1 {
		t.Errorf("%d fees still to invoice, want 1", len(unbilled))
	}

	// Stamping again claims nothing: the repeated condition in the statement
	// is what makes a race a row that does not update rather than a fee
	// invoiced twice.
	if again, err := StampFeesTx(ctx, db.write, 10, []int64{1}); err != nil || again != 0 {
		t.Errorf("re-stamping a billed fee claimed %d rows (%v)", again, err)
	}

	// And releasing puts it back.
	if err := ReleaseFeesTx(ctx, db.write, 9); err != nil {
		t.Fatalf("release: %v", err)
	}
	back, err := db.ListFees(ctx, FeeFilter{
		CustomerID: customerID, UnbilledOnly: true, Scope: UnrestrictedScope(),
	})
	if err != nil {
		t.Fatalf("list after release: %v", err)
	}
	if len(back) != 2 {
		t.Errorf("%d fees to invoice after voiding the run, want 2", len(back))
	}
}

func TestAFeeRoundTripsAndCanBeCorrected(t *testing.T) {
	db, ctx, _, _ := feeFixture(t)

	read, err := db.GetFee(ctx, 1)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if read.AmountMinor != 50000 || read.Currency != "SEK" || read.CustomerName == "" {
		t.Errorf("the fee came back as %+v", read)
	}

	corrected := read
	corrected.AmountMinor = 60000
	corrected.Description = "Retainer, revised"
	if err := UpdateFeeTx(ctx, db.write, corrected); err != nil {
		t.Fatalf("update: %v", err)
	}
	after, err := db.GetFee(ctx, 1)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if after.AmountMinor != 60000 || after.Description != "Retainer, revised" {
		t.Errorf("the correction did not land: %+v", after)
	}
	// The scope is not in the SET list: moving a fee between customers is a
	// different agreement, not an edit.
	if after.CustomerID != read.CustomerID {
		t.Error("a correction moved the fee to another customer")
	}

	if err := DeleteFeeTx(ctx, db.write, 1); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := db.GetFee(ctx, 1); err == nil {
		t.Error("a deleted fee was still readable")
	}
}
