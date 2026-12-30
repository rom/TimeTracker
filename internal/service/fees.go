package service

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/rom/timetracker/internal/auth"
	"github.com/rom/timetracker/internal/domain"
	"github.com/rom/timetracker/internal/store"
)

// Charging for something that is not an hour.
//
// A retainer, a fixed deliverable, a licence re-charged to a client: money
// with no quantity behind it. Until this existed the only way to put one on an
// invoice was to invent an expense, which is the wrong record - an expense is
// a cost somebody incurred and may be owed back, and it lands in the expense
// reports where it makes every figure about what the work cost wrong.
//
// A fee is charged alongside the hours rather than instead of them. That is
// the decision and it is worth stating plainly, because the other reading -
// a fixed price replacing the hourly one - is a different feature. Here the
// engagement is still billed for its time and this is on top.
//
// Who may: whoever administers the customer, which is the same authority that
// sets its rates and makes its billing runs. Agreeing a retainer is that act.

// FeeInput is a request to record or correct one.
type FeeInput struct {
	CustomerID  int64
	ProjectID   int64
	ChargedOn   string
	Description string
	// Amount is read from the form in major units ("500" or "500.00") and
	// converted here, because every other money field on a form is.
	AmountMinor int64
	Currency    string
}

// FeeQuery describes a listing of fees.
//
// Defined here rather than reused from the store, for the reason EntryFilter
// gives: a handler that could construct a store filter is one step from
// constructing a store query, which is the layering rule in
// docs/adr/0012-layered-package-structure.md. The scope is deliberately not on
// it - the actor's reach is the service's to decide, never the caller's.
type FeeQuery struct {
	CustomerID int64
	ProjectID  int64
	// From and To bound the day charged for, both inclusive, as a form reads
	// them.
	From string
	To   string
	// UnbilledOnly restricts to what is still to invoice.
	UnbilledOnly bool
}

// Fees lists what is charged beyond the hours.
func (s *Service) Fees(ctx context.Context, query FeeQuery) ([]domain.Fee, error) {
	if err := s.mayReadFees(ctx); err != nil {
		return nil, err
	}
	scope, err := s.effectiveScope(ctx)
	if err != nil {
		return nil, err
	}
	return s.db.ListFees(ctx, store.FeeFilter{
		CustomerID: query.CustomerID, ProjectID: query.ProjectID,
		From: query.From, To: query.To,
		UnbilledOnly: query.UnbilledOnly,
		Scope:        scope,
	})
}

// Fee reads one.
func (s *Service) Fee(ctx context.Context, id int64) (domain.Fee, error) {
	fee, err := s.db.GetFee(ctx, id)
	if err != nil {
		return domain.Fee{}, err
	}
	if err := s.mayChargeFee(ctx, fee); err != nil {
		return domain.Fee{}, err
	}
	return fee, nil
}

// RecordFee adds a charge to a customer or a project.
func (s *Service) RecordFee(ctx context.Context, in FeeInput) (domain.Fee, error) {
	actor, err := auth.MustUser(ctx)
	if err != nil {
		return domain.Fee{}, err
	}

	fee := domain.Fee{
		CustomerID: in.CustomerID, ProjectID: in.ProjectID,
		ChargedOn: in.ChargedOn, Description: in.Description,
		AmountMinor: in.AmountMinor, Currency: in.Currency,
		CreatedBy: actor.ID, CreatedAt: s.now(),
	}
	if err := fee.Validate(); err != nil {
		return domain.Fee{}, err
	}
	if err := s.mayChargeFee(ctx, fee); err != nil {
		return domain.Fee{}, err
	}

	// The customer's currency where the form did not say, so a fee agreed in
	// the same conversation as the rate is in the same money as the rate.
	if fee.Currency == "" {
		return domain.Fee{}, fmt.Errorf("%w: a fee needs a currency", ErrValidation)
	}

	var created domain.Fee
	err = s.mutate(ctx, "fee.create", "fee", map[string]any{
		"customer_id": fee.CustomerID, "project_id": fee.ProjectID,
		"charged_on": fee.ChargedOn, "amount_minor": fee.AmountMinor,
		"currency": fee.Currency, "description": fee.Description,
	}, func(tx *sql.Tx) (int64, error) {
		var txErr error
		created, txErr = store.CreateFeeTx(ctx, tx, fee)
		return created.ID, txErr
	})
	if err != nil {
		return domain.Fee{}, err
	}
	// Read back, so the caller gets the record rather than what it sent. The
	// insert echoes its input and the names of the customer and the project
	// come from a join, so the value returned by the write alone says its
	// scope is "" - which a test caught by asking it.
	return s.db.GetFee(ctx, created.ID)
}

// UpdateFee corrects one that has not been billed.
func (s *Service) UpdateFee(ctx context.Context, id int64, in FeeInput) (domain.Fee, error) {
	existing, err := s.feeToActOn(ctx, id)
	if err != nil {
		return domain.Fee{}, err
	}

	updated := existing
	updated.ChargedOn = in.ChargedOn
	updated.Description = in.Description
	updated.AmountMinor = in.AmountMinor
	if in.Currency != "" {
		updated.Currency = in.Currency
	}
	if err := updated.Validate(); err != nil {
		return domain.Fee{}, err
	}

	err = s.mutate(ctx, "fee.update", "fee", map[string]any{
		"charged_on": updated.ChargedOn, "amount_minor": updated.AmountMinor,
		"currency": updated.Currency, "description": updated.Description,
		"was_amount_minor": existing.AmountMinor, "was_charged_on": existing.ChargedOn,
	}, func(tx *sql.Tx) (int64, error) {
		return id, store.UpdateFeeTx(ctx, tx, updated)
	})
	if err != nil {
		return domain.Fee{}, err
	}
	return updated, nil
}

// DeleteFee removes one that has not been billed, recoverably.
func (s *Service) DeleteFee(ctx context.Context, id int64) error {
	existing, err := s.feeToActOn(ctx, id)
	if err != nil {
		return err
	}

	summary := fmt.Sprintf("%s · %s", existing.Scope(), existing.ChargedOn)
	if existing.Description != "" {
		summary += " · " + existing.Description
	}
	return s.binDeletion(ctx, "fee", id, existing.CreatedBy, summary,
		[]store.Capture{{Table: "fees", Where: "id = ?", Args: []any{id}}},
		"fee.delete", "fee", map[string]any{
			"charged_on": existing.ChargedOn, "amount_minor": existing.AmountMinor,
			"currency": existing.Currency,
		},
		func(ctx context.Context, tx *sql.Tx) error {
			return store.DeleteFeeTx(ctx, tx, id)
		})
}

// feeToActOn loads a fee and decides whether the actor may change it.
//
// A billed fee is refused, for the reason a billed hour is: it is on an
// invoice, and changing what a customer was charged after the fact makes that
// invoice silently wrong. The message names the way back, as the entry's does.
func (s *Service) feeToActOn(ctx context.Context, id int64) (domain.Fee, error) {
	fee, err := s.db.GetFee(ctx, id)
	if err != nil {
		return domain.Fee{}, err
	}
	if err := s.mayChargeFee(ctx, fee); err != nil {
		return domain.Fee{}, err
	}
	if fee.Billed() {
		run, runErr := s.db.GetBillingRun(ctx, fee.BillingRunID)
		where := fmt.Sprintf("run %d", fee.BillingRunID)
		if runErr == nil {
			where = run.Reference
			if where == "" {
				where = fmt.Sprintf("%s – %s", run.StartsOn, run.EndsOn)
			}
		}
		return domain.Fee{}, fmt.Errorf("%w: this fee has been billed (%s). Void "+
			"that billing run first if it really needs to change", ErrValidation, where)
	}
	return fee, nil
}

// mayChargeFee decides whether the actor may charge this customer.
//
// The customer the fee ultimately belongs to - its own, or its project's -
// because the authority is over the engagement rather than over the row.
func (s *Service) mayChargeFee(ctx context.Context, fee domain.Fee) error {
	customerID := fee.CustomerID
	projectID := fee.ProjectID
	if customerID == 0 && projectID != 0 {
		project, err := s.db.GetProject(ctx, projectID)
		if err != nil {
			return err
		}
		customerID = project.CustomerID
	}
	if err := s.authz.Can(ctx, auth.ActionManage, auth.Resource{
		Type: "customer", CustomerID: customerID, ID: customerID,
		ProjectID: projectID,
	}); err != nil {
		return notFoundFor(err)
	}
	return nil
}

// mayReadFees decides whether the actor may see what is charged beyond the
// hours at all. A listing names no single customer, which the authoriser
// answers by role.
func (s *Service) mayReadFees(ctx context.Context) error {
	if err := s.authz.Can(ctx, auth.ActionManage, auth.Resource{Type: "customer"}); err != nil {
		return notFoundFor(err)
	}
	return nil
}

// feesFor is the unbilled fees a billing run would cover, for the period and
// customer it covers. Internal, because the authorisation has already been
// decided by the run.
func (s *Service) feesFor(ctx context.Context, customerID int64, from, to time.Time) ([]domain.Fee, error) {
	const iso = "2006-01-02"
	scope, err := s.effectiveScope(ctx)
	if err != nil {
		return nil, err
	}
	return s.db.ListFees(ctx, store.FeeFilter{
		CustomerID: customerID,
		From:       from.Format(iso), To: to.Format(iso),
		UnbilledOnly: true, Scope: scope,
	})
}
