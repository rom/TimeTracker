package service

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"

	"github.com/rom/timetracker/internal/auth"
	"github.com/rom/timetracker/internal/domain"
	"github.com/rom/timetracker/internal/store"
)

// Year-end archival.
//
// An assignment that is over keeps appearing in every picker, every report
// filter and every export scope until somebody retires it by hand, one at a
// time. By the third January that is a list nobody reads: the pickers are full
// of last year's work and the real assignments are somewhere in the middle of
// it.
//
// So: one screen at year end that offers what can be retired, with the figures
// needed to decide, and archives a ticked set in one go.

// YearEndCandidate is one assignment offered for archiving, with the facts a
// person needs to decide.
type YearEndCandidate struct {
	Assignment domain.Assignment
	// LastRecorded is the day time was last recorded against it, or empty if
	// none ever was. The single most useful fact here: an assignment with no
	// time since March is finished whatever anybody declared.
	LastRecorded string
	// Seconds is how much time it holds in the year under review, and
	// TotalSeconds how much it holds altogether. The first says whether it was
	// worked this year; the second distinguishes an assignment that was never
	// used from one with ten years of history behind it.
	Seconds      int64
	TotalSeconds int64
	// Unbilled is time on it that no billing run has covered. A warning rather
	// than a bar: archiving does not stop an assignment being invoiced, but
	// retiring one with unbilled time on it is usually a mistake, and finding
	// out in February is worse than being told now.
	Unbilled int64
	// Reason is why it is being offered: "finished" because somebody declared
	// it so, or "untouched" because no time was recorded against it in the
	// year. Both lists are offered, per the two ways an assignment stops being
	// current.
	Reason string
}

// Finished reports whether this candidate was explicitly declared finished.
func (c YearEndCandidate) Finished() bool { return c.Reason == "finished" }

// YearEndReview is what the year-end screen shows.
type YearEndReview struct {
	Year int
	// Previous and Next are the neighbouring years, so the screen can offer
	// them without arithmetic in a template.
	Previous   int
	Next       int
	Candidates []YearEndCandidate
	// Finished and Untouched count the two reasons, so the screen can say what
	// it is offering without counting the slice twice.
	Finished  int
	Untouched int
}

// YearEndReview lists the assignments that can be retired at the end of a year.
//
// Two rules, because an assignment stops being current in two ways and the
// owner of this application asked for both:
//
//   - declared finished, by somebody setting the date the work ended;
//   - untouched, meaning no time at all was recorded against it in the year.
//
// An assignment that is already archived is not offered, and neither is one
// with time recorded after the year under review - that one is still running,
// whatever it was declared.
func (s *Service) YearEndReview(ctx context.Context, year int) (YearEndReview, error) {
	if err := s.authz.Can(ctx, auth.ActionManage, auth.Resource{Type: "assignment"}); err != nil {
		return YearEndReview{}, err
	}
	if year < 1970 || year > 9999 {
		return YearEndReview{}, fmt.Errorf("%w: %d is not a year", ErrValidation, year)
	}

	scope, err := s.effectiveScope(ctx)
	if err != nil {
		return YearEndReview{}, err
	}
	assignments, err := s.db.ListAssignments(ctx, scope, 0, false)
	if err != nil {
		return YearEndReview{}, err
	}
	activity, err := s.db.AssignmentActivity(ctx, scope, year)
	if err != nil {
		return YearEndReview{}, err
	}

	review := YearEndReview{Year: year, Previous: year - 1, Next: year + 1}
	endOfYear := fmt.Sprintf("%04d-12-31", year)

	for _, assignment := range assignments {
		if assignment.Archived() {
			continue
		}
		seen := activity[assignment.ID]

		// Still running: time recorded after the year under review. Offering
		// it would be offering to retire work in progress.
		if seen.LastRecorded > endOfYear {
			continue
		}

		reason := ""
		switch {
		case assignment.FinishedOn != "" && assignment.FinishedOn <= endOfYear:
			reason = "finished"
		case seen.Seconds == 0:
			reason = "untouched"
		default:
			// Worked during the year and not declared over: still current.
			continue
		}

		review.Candidates = append(review.Candidates, YearEndCandidate{
			Assignment:   assignment,
			LastRecorded: seen.LastRecorded,
			Seconds:      seen.Seconds,
			TotalSeconds: seen.TotalSeconds,
			Unbilled:     seen.Unbilled,
			Reason:       reason,
		})
		if reason == "finished" {
			review.Finished++
		} else {
			review.Untouched++
		}
	}

	// Declared-finished first, then by name: the explicit list is the one
	// somebody meant, and the untouched list is a suggestion.
	sort.SliceStable(review.Candidates, func(i, j int) bool {
		a, b := review.Candidates[i], review.Candidates[j]
		if a.Finished() != b.Finished() {
			return a.Finished()
		}
		if a.Assignment.CustomerName != b.Assignment.CustomerName {
			return a.Assignment.CustomerName < b.Assignment.CustomerName
		}
		return a.Assignment.Name < b.Assignment.Name
	})
	return review, nil
}

// ArchiveResult is what a year-end archival did.
type ArchiveResult struct {
	Archived int
	// Skipped counts ids that were already archived or are not assignments
	// this actor may manage. Reported rather than failed: a tick list built
	// from a screen somebody left open for an hour will contain stale ids, and
	// refusing the whole batch for one of them helps nobody.
	Skipped int
}

// ArchiveAssignments retires a set of assignments, and records the year's end
// as the day their work finished where that is not already recorded.
//
// All or nothing within one transaction, so a failure half way does not leave
// a partly-retired year behind. Audited one row per assignment, because "who
// retired this and when" is exactly the question asked when one turns out to
// have been needed after all - and restoring is a single click, which the
// recycle bin's own rules already provide.
func (s *Service) ArchiveAssignments(ctx context.Context, ids []int64, finishedOn string) (ArchiveResult, error) {
	if err := s.authz.Can(ctx, auth.ActionManage, auth.Resource{Type: "assignment"}); err != nil {
		return ArchiveResult{}, err
	}
	if len(ids) == 0 {
		return ArchiveResult{}, nil
	}
	if finishedOn != "" {
		if _, err := time.Parse("2006-01-02", finishedOn); err != nil {
			return ArchiveResult{}, fmt.Errorf(
				"%w: %q is not a date the work could have finished on", ErrValidation, finishedOn)
		}
	}

	var result ArchiveResult
	err := s.mutate(ctx, "assignment.archive.yearend", "assignment",
		map[string]any{"count": len(ids), "finished_on": finishedOn},
		func(tx *sql.Tx) (int64, error) {
			for _, id := range ids {
				assignment, err := s.db.GetAssignment(ctx, id)
				if err != nil {
					// A stale tick list is not a reason to refuse the batch.
					result.Skipped++
					continue
				}
				if assignment.Archived() {
					result.Skipped++
					continue
				}
				// The date the work ended, where nobody has said: an
				// assignment retired at year end finished in that year, and
				// recording it is what makes next year's review honest.
				if assignment.FinishedOn == "" && finishedOn != "" {
					assignment.FinishedOn = finishedOn
					if err := store.UpdateAssignmentTx(ctx, tx, assignment); err != nil {
						return 0, err
					}
				}
				if err := store.SetAssignmentArchivedTx(ctx, tx, id, true); err != nil {
					return 0, err
				}
				result.Archived++
			}
			return 0, nil
		})
	if err != nil {
		return ArchiveResult{}, err
	}
	return result, nil
}

// SetAssignmentFinished records or clears the day an assignment's work ended.
//
// Declaring an assignment finished does not retire it: it stays in the pickers
// until somebody archives it, which is usually at year end. The two are kept
// apart on purpose - the last invoice often goes out after the work stops, and
// an assignment that vanished from the pickers the moment it was declared over
// could not be corrected.
func (s *Service) SetAssignmentFinished(ctx context.Context, id int64, finishedOn string) error {
	if finishedOn != "" {
		if _, err := time.Parse("2006-01-02", finishedOn); err != nil {
			return fmt.Errorf("%w: %q is not a date", ErrValidation, finishedOn)
		}
	}
	// Read first, so the resource says where it sits. A resource named by id
	// with no project or customer is a question with no scope in it, which the
	// authoriser refuses and ASR-005's own guard rejects at build time - the
	// same shape SetAssignmentArchived uses, for the same reason.
	assignment, err := s.db.GetAssignment(ctx, id)
	if err != nil {
		return err
	}
	if err := s.authz.Can(ctx, auth.ActionManage, auth.Resource{
		Type: "assignment", ID: id,
		ProjectID: assignment.ProjectID, CustomerID: assignment.CustomerID,
	}); err != nil {
		return notFoundFor(err)
	}

	assignment.FinishedOn = finishedOn
	return s.mutate(ctx, "assignment.finished", "assignment",
		map[string]any{"finished_on": finishedOn},
		func(tx *sql.Tx) (int64, error) {
			return id, store.UpdateAssignmentTx(ctx, tx, assignment)
		})
}
