package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/rom/timetracker/internal/domain"
)

// Fee storage.
//
// A fee hangs off a customer or a project, so every read joins both and takes
// whichever is there. The names come back with it because every screen that
// lists fees lists them across scopes, and looking each one up would be an
// N+1 over a list that is already short.

const feeSelect = `
	SELECT f.id, COALESCE(f.customer_id, 0), COALESCE(f.project_id, 0),
	       f.charged_on, f.description, f.amount_minor, f.currency,
	       f.billing_run_id, f.created_by, f.created_at,
	       COALESCE(c.name, pc.name, ''), COALESCE(p.name, '')
	FROM fees f
	LEFT JOIN customers c  ON c.id  = f.customer_id
	LEFT JOIN projects  p  ON p.id  = f.project_id
	LEFT JOIN customers pc ON pc.id = p.customer_id`

// FeeFilter narrows a listing.
type FeeFilter struct {
	CustomerID int64
	ProjectID  int64
	// From and To bound charged_on, both inclusive, as the form reads them.
	From string
	To   string
	// UnbilledOnly restricts to fees that belong to no billing run, which is
	// what "still to invoice" means - the same flag EntryFilter carries.
	UnbilledOnly bool
	// Scope restricts to what the actor may see.
	Scope Scope
}

// CreateFeeTx records one on the caller's executor.
func CreateFeeTx(ctx context.Context, db Execer, f domain.Fee) (domain.Fee, error) {
	result, err := db.ExecContext(ctx, `
		INSERT INTO fees (customer_id, project_id, charged_on, description,
		                  amount_minor, currency, billing_run_id, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		nullableID(f.CustomerID), nullableID(f.ProjectID), f.ChargedOn, f.Description,
		f.AmountMinor, f.Currency, f.BillingRunID, f.CreatedBy, formatTime(f.CreatedAt))
	if err != nil {
		return domain.Fee{}, fmt.Errorf("create fee: %w", err)
	}
	if f.ID, err = result.LastInsertId(); err != nil {
		return domain.Fee{}, err
	}
	return f, nil
}

// UpdateFeeTx rewrites the day, description and amount of one.
//
// Not its scope: moving a fee from one customer to another is a deletion and a
// new record, for the reason an absence may not change whose it is - the two
// are different agreements, and an edit that crossed between them would
// restate what one of them was already invoiced for.
func UpdateFeeTx(ctx context.Context, db Execer, f domain.Fee) error {
	_, err := db.ExecContext(ctx, `
		UPDATE fees SET charged_on = ?, description = ?, amount_minor = ?, currency = ?
		 WHERE id = ?`,
		f.ChargedOn, f.Description, f.AmountMinor, f.Currency, f.ID)
	if err != nil {
		return fmt.Errorf("update fee: %w", err)
	}
	return nil
}

// StampFeesTx marks fees as belonging to a billing run.
//
// The WHERE clause repeats the condition that chose them, as the time entries'
// does: between reading the candidates and writing the run, another run could
// have claimed one, and the repeated condition makes that a row that does not
// update rather than a fee invoiced twice.
func StampFeesTx(ctx context.Context, db Execer, runID int64, ids []int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids)+1)
	args = append(args, runID)
	for _, id := range ids {
		args = append(args, id)
	}
	result, err := db.ExecContext(ctx, `
		UPDATE fees SET billing_run_id = ?
		WHERE billing_run_id = 0 AND id IN (`+marks+`)`, args...)
	if err != nil {
		return 0, fmt.Errorf("stamp fees: %w", err)
	}
	return result.RowsAffected()
}

// ReleaseFeesTx frees the fees a voided run held.
func ReleaseFeesTx(ctx context.Context, db Execer, runID int64) error {
	if _, err := db.ExecContext(ctx,
		`UPDATE fees SET billing_run_id = 0 WHERE billing_run_id = ?`, runID); err != nil {
		return fmt.Errorf("release billed fees: %w", err)
	}
	return nil
}

// DeleteFeeTx removes one.
func DeleteFeeTx(ctx context.Context, db Execer, id int64) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM fees WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete fee: %w", err)
	}
	return nil
}

// GetFee reads one.
func (db *DB) GetFee(ctx context.Context, id int64) (domain.Fee, error) {
	return scanFee(db.read.QueryRowContext(ctx, feeSelect+` WHERE f.id = ?`, id))
}

// ListFees returns fees matching a filter, newest charge first.
func (db *DB) ListFees(ctx context.Context, f FeeFilter) ([]domain.Fee, error) {
	var conditions []string
	var args []any

	// A customer's fees include its projects': asking what Acme is charged
	// beyond its hours means everything agreed with Acme, wherever it was
	// agreed. Asking about one project means that project alone.
	if f.CustomerID != 0 {
		conditions = append(conditions,
			`(f.customer_id = ? OR p.customer_id = ?)`)
		args = append(args, f.CustomerID, f.CustomerID)
	}
	if f.ProjectID != 0 {
		conditions = append(conditions, `f.project_id = ?`)
		args = append(args, f.ProjectID)
	}
	if f.From != "" {
		conditions = append(conditions, `f.charged_on >= ?`)
		args = append(args, f.From)
	}
	if f.To != "" {
		conditions = append(conditions, `f.charged_on <= ?`)
		args = append(args, f.To)
	}
	if f.UnbilledOnly {
		conditions = append(conditions, `f.billing_run_id = 0`)
	}
	// The actor's scope, over the customer a fee ultimately belongs to -
	// its own, or its project's.
	if scoped, scopeArgs := f.Scope.condition("f.project_id", "COALESCE(f.customer_id, p.customer_id)", ""); scoped != "" {
		conditions = append(conditions, scoped)
		args = append(args, scopeArgs...)
	}

	rows, err := db.read.QueryContext(ctx,
		feeSelect+whereClause(conditions)+` ORDER BY f.charged_on DESC, f.id DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("list fees: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var fees []domain.Fee
	for rows.Next() {
		fee, scanErr := scanFee(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		fees = append(fees, fee)
	}
	return fees, rows.Err()
}

// scanFee reads one row.
func scanFee(row rowScanner) (domain.Fee, error) {
	var f domain.Fee
	var createdAt string
	err := row.Scan(&f.ID, &f.CustomerID, &f.ProjectID, &f.ChargedOn, &f.Description,
		&f.AmountMinor, &f.Currency, &f.BillingRunID, &f.CreatedBy, &createdAt,
		&f.CustomerName, &f.ProjectName)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Fee{}, ErrNotFound
	}
	if err != nil {
		return domain.Fee{}, err
	}
	if f.CreatedAt, err = parseTime(createdAt); err != nil {
		return domain.Fee{}, err
	}
	return f, nil
}

// nullableID writes a zero id as SQL NULL, which is what the table's "exactly
// one scope" check is written against.
func nullableID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}
