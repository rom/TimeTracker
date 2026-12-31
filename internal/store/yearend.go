package store

import (
	"context"
	"database/sql"
	"fmt"
)

// AssignmentSeen is what one assignment holds, for a year-end review.
type AssignmentSeen struct {
	// LastRecorded is the local day time was last recorded against the
	// assignment, over all time rather than only the year under review: the
	// review needs to know whether it is still running.
	LastRecorded string
	// Seconds is the time recorded in the year under review, TotalSeconds the
	// time recorded ever, and Unbilled the time no billing run has covered.
	Seconds      int64
	TotalSeconds int64
	Unbilled     int64
}

// AssignmentActivity summarises every assignment's time, for a year-end review.
//
// One query rather than three per assignment: a year-end screen for an
// instance with four hundred assignments would otherwise issue twelve hundred
// queries to render a list.
//
// Only time that counts is summed, by the same rule as every other total in
// this application: an entry awaiting a decision is not time anybody worked
// yet, and an assignment should not read as busy because somebody proposed
// four hours against it.
func (db *DB) AssignmentActivity(ctx context.Context, scope Scope, year int) (map[int64]AssignmentSeen, error) {
	// The local day, as the entries screen computes it, so "last recorded"
	// here and the date shown on the entry agree.
	const localDay = `date(e.started_at, e.time_zone)`

	query := `
		SELECT e.assignment_id,
		       MAX(` + localDay + `),
		       COALESCE(SUM(CASE WHEN ` + localDay + ` BETWEEN ? AND ? THEN e.duration_seconds END), 0),
		       COALESCE(SUM(e.duration_seconds), 0),
		       COALESCE(SUM(CASE WHEN e.billing_run_id = 0 AND e.billable = 1
		                         THEN e.duration_seconds END), 0)
		FROM time_entries e
		JOIN assignments a ON a.id = e.assignment_id
		JOIN projects    p ON p.id = a.project_id
		WHERE e.status = 'confirmed' AND e.flagged = 0`
	args := []any{fmt.Sprintf("%04d-01-01", year), fmt.Sprintf("%04d-12-31", year)}

	if scoped, scopeArgs := scope.condition("a.project_id", "p.customer_id", "e.user_id"); scoped != "" {
		query += " AND " + scoped
		args = append(args, scopeArgs...)
	}
	query += ` GROUP BY e.assignment_id`

	rows, err := db.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("assignment activity: %w", err)
	}
	defer func() { _ = rows.Close() }()

	activity := map[int64]AssignmentSeen{}
	for rows.Next() {
		var id int64
		var last sql.NullString
		var seen AssignmentSeen
		if err := rows.Scan(&id, &last, &seen.Seconds, &seen.TotalSeconds, &seen.Unbilled); err != nil {
			return nil, err
		}
		seen.LastRecorded = last.String
		activity[id] = seen
	}
	return activity, rows.Err()
}
