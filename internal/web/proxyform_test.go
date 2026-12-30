package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Recording time for a colleague, from the screen.
//
// The service has done this since the beginning and no template ever posted
// on_behalf_of: the field existed, the authoriser had an action for it, the
// inbox accepted and rejected it, and there was no way to use any of it. That
// is what this adds - and the entry counts at once now (ADR-0041), which is
// what these assert.

func TestTheDayScreenOffersNobodyWhenThereIsNobody(t *testing.T) {
	srv, _ := newTestServer(t)
	seedCatalogue(t, srv)

	// A one-person instance: no picker rather than an empty one.
	body := get(t, srv, "/today").Body.String()
	if strings.Contains(body, `name="on_behalf_of"`) {
		t.Error("a one-person instance offers a picker with nobody in it")
	}
}

func TestTimeRecordedForAColleagueLandsInTheirWeekAtOnce(t *testing.T) {
	srv, accounts := newServerModeTestServer(t)
	admin := newClient(t, srv)

	admin.post(t, "/customers", url.Values{"name": {"Acme"}, "currency": {"SEK"}})
	admin.post(t, "/projects", url.Values{"customer_id": {"1"}, "name": {"Migration"}})
	admin.post(t, "/assignments", url.Values{
		"project_id": {"1"}, "name": {"Development"}, "billable": {"on"},
	})
	admin.post(t, "/users", url.Values{
		"display_name": {"Colleague"}, "email": {"member@example.com"},
		"password": {"a-long-enough-password"}, "role": {"member"},
	})
	for _, userID := range []string{"1", "2"} {
		admin.post(t, "/members", url.Values{"project_id": {"1"}, "user_id": {userID}})
	}

	// The picker is on the screen now that there is somebody to pick.
	form := admin.get(t, "/today").Body.String()
	if !strings.Contains(form, `name="on_behalf_of"`) {
		t.Fatal("the day screen offers no way to record time for a colleague")
	}
	if !strings.Contains(form, "Colleague") {
		t.Error("the picker does not name the colleague")
	}

	today := time.Now().UTC().Format("2006-01-02")
	if rec := admin.post(t, "/entries", url.Values{
		"assignment_id": {"1"}, "date": {today}, "start": {"09:00"},
		"duration": {"2h"}, "on_behalf_of": {"2"}, "note": {"Pairing"},
	}); rec.Code != http.StatusSeeOther {
		t.Fatalf("record for a colleague = %d: %s", rec.Code, rec.Body.String())
	}

	// It is in their week straight away - no inbox, no acceptance.
	member := signInAs(t, srv, accounts, "member@example.com", "a-long-enough-password")
	day := member.get(t, "/today?date="+today).Body.String()
	if !strings.Contains(day, "2h 00m") {
		t.Errorf("the time is not in the colleague's day:\n%s", day)
	}
	if strings.Contains(member.get(t, "/inbox").Body.String(), "/inbox/entries/") {
		t.Error("it went to the inbox, which is the behaviour that was replaced")
	}

	// And it says who put it there, which is what replaces the consent step.
	if !strings.Contains(day, "Admin") && !strings.Contains(day, "entered") {
		t.Errorf("the colleague's day does not say who recorded the time:\n%s", day)
	}
}
