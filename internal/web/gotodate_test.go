package web

import (
	"net/http"
	"strings"
	"testing"
)

// Reaching a particular day.
//
// The month screen has had a date jump since it was built and it was the only
// one: from the day screen, last Tuesday meant pressing previous five times or
// editing the URL. The control is in the header now, which is the one place
// that is on every screen.

func TestEveryScreenOffersAWayToReachADay(t *testing.T) {
	srv, _ := newTestServer(t)
	seedCatalogue(t, srv)

	// Including the screens that have no date bar of their own. The day, week
	// and month screens each carry one under their heading, which is where a
	// phone gets this instead - the header control is hidden below 700px,
	// because a date input and its button take a row and those three screens
	// already answer the question nearer the thumb.
	for _, path := range []string{"/today", "/week", "/month", "/entries", "/reports", "/guide"} {
		t.Run(path, func(t *testing.T) {
			rec := get(t, srv, path)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s = %d", path, rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, `class="topbar-goto"`) {
				t.Error("no date jump in the header")
			}
			// It must be a real form that works without script: a control
			// that needs JavaScript to navigate is not a control.
			if !strings.Contains(body, `action="/today"`) {
				t.Error("the date jump does not submit anywhere without script")
			}
		})
	}
}

func TestTheDateJumpOpensThatDay(t *testing.T) {
	srv, _ := newTestServer(t)
	seedCatalogue(t, srv)

	// What the form submits, which is a GET with one field.
	rec := get(t, srv, "/today?date=2026-03-16")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /today?date=2026-03-16 = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "2026-03-16") {
		t.Error("the day screen does not show the day it was asked for")
	}

	// And the field is pre-filled with the day being looked at, so opening the
	// picker starts where you are rather than at the end of time.
	if !strings.Contains(rec.Body.String(), `name="date" value="`) {
		t.Error("the date jump is not pre-filled")
	}
}

// A client has one listing and no days to go to, so the control is not offered
// to them - the same reason the day screen itself is not.
func TestAClientIsNotOfferedTheDateJump(t *testing.T) {
	_, reviewer := instanceWithAClient(t)

	body := reviewer.get(t, "/entries").Body.String()
	if strings.Contains(body, `class="topbar-goto"`) {
		t.Error("a client is offered a jump to a day screen they may not open")
	}
}
