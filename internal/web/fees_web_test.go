package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Charging for something that is not an hour, over HTTP.
//
// The service tests prove the rules. These prove the screen reaches them, and
// that the one form on it does both jobs - adding a charge and correcting one.

func TestAFeeCanBeChargedAndCorrectedFromTheBillingScreen(t *testing.T) {
	srv, _ := newTestServer(t)
	seedCatalogue(t, srv)

	add := post(t, srv, "/fees", url.Values{
		"customer":    {"1"},
		"charged_on":  {"2026-03-01"},
		"description": {"Q1 support retainer"},
		"amount":      {"500"},
		"currency":    {"SEK"},
	})
	if add.Code != http.StatusSeeOther && add.Code != http.StatusOK {
		t.Fatalf("POST /fees = %d: %s", add.Code, add.Body.String())
	}

	body := get(t, srv, "/billing").Body.String()
	if !strings.Contains(body, "Q1 support retainer") {
		t.Fatal("the fee is not on the billing screen")
	}
	// Entered in major units and stored in minor: 500 must not come back as 5.
	if !strings.Contains(body, "500") {
		t.Error("the amount did not survive the form")
	}

	// The form doubles as the correction form.
	edit := get(t, srv, "/billing?fee=1")
	if edit.Code != http.StatusOK {
		t.Fatalf("GET /billing?fee=1 = %d", edit.Code)
	}
	if !strings.Contains(edit.Body.String(), `action="/fees/1"`) {
		t.Error("the form does not post a correction")
	}
	if !strings.Contains(edit.Body.String(), `value="500.00"`) {
		t.Error("the amount is not pre-filled in the units the form reads back")
	}
	if !strings.Contains(edit.Body.String(), "is-editing") {
		t.Error("the row being corrected is not marked")
	}

	save := post(t, srv, "/fees/1", url.Values{
		"charged_on":  {"2026-03-01"},
		"description": {"Q1 support retainer, revised"},
		"amount":      {"600"},
		"currency":    {"SEK"},
	})
	if save.Code != http.StatusSeeOther && save.Code != http.StatusOK {
		t.Fatalf("POST /fees/1 = %d: %s", save.Code, save.Body.String())
	}
	after := get(t, srv, "/billing").Body.String()
	if !strings.Contains(after, "revised") {
		t.Error("the correction did not land")
	}
	// Counted rather than merely found: a correction that added a row would
	// charge the customer twice. The phrase is deliberately not the one the
	// form offers as its placeholder, which an earlier version of this test
	// counted as a second fee.
	if strings.Count(after, "Q1 support retainer") != 1 {
		t.Error("the correction produced a second fee rather than changing the one")
	}

	// And it can be removed.
	del := post(t, srv, "/fees/1/delete", url.Values{"confirmed": {"1"}})
	if del.Code != http.StatusSeeOther && del.Code != http.StatusOK {
		t.Fatalf("POST /fees/1/delete = %d: %s", del.Code, del.Body.String())
	}
	if strings.Contains(get(t, srv, "/billing").Body.String(), "revised") {
		t.Error("the fee survived being deleted")
	}
}

// The form carries where to go back to, and that field is a redirect built
// from user input: it has to be a path on this site.
func TestTheFeeFormCannotRedirectOffSite(t *testing.T) {
	srv, _ := newTestServer(t)
	seedCatalogue(t, srv)

	for _, back := range []string{
		"https://evil.example/steal",
		"//evil.example/steal",
		"javascript:alert(1)",
	} {
		rec := post(t, srv, "/fees", url.Values{
			"customer": {"1"}, "charged_on": {"2026-03-01"},
			"amount": {"500"}, "currency": {"SEK"}, "back": {back},
		})
		if location := rec.Header().Get("Location"); location == back {
			t.Errorf("a fee form redirected to %q, which is off this site", back)
		}
	}
}

// The screen says the hours, the fees and what the customer is invoiced.
//
// Three figures rather than one. The total alone cannot answer "how much of
// that was the retainer", which is the first thing asked of an invoice - and
// an earlier version of this screen showed the hours under the heading
// "Amount" while a fifteen-thousand retainer sat in the table below it,
// uncounted.
func TestTheBillingTotalsIncludeWhatIsChargedBeyondTheHours(t *testing.T) {
	srv, _ := newTestServer(t)
	seedCatalogue(t, srv)

	post(t, srv, "/entries", url.Values{
		"assignment_id": {"1"}, "date": {"2026-12-10"}, "start": {"09:00"},
		"duration": {"8h"}, "billable_source": {"assignment"},
	})
	post(t, srv, "/fees", url.Values{
		"customer": {"1"}, "charged_on": {"2026-12-01"},
		"description": {"December retainer"}, "amount": {"15000"}, "currency": {"SEK"},
	})

	body := get(t, srv, "/billing?customer=1&from=2026-12-01&to=2026-12-31").Body.String()
	totals := body
	if at := strings.Index(body, `class="totals"`); at >= 0 {
		if end := strings.Index(body[at:], "</dl>"); end >= 0 {
			totals = body[at : at+end]
		}
	}

	for _, want := range []string{"15,000.00", "15 000,00"} {
		if strings.Contains(totals, want) {
			return
		}
	}
	t.Errorf("the billing totals do not include the fee, so the figure shown "+
		"is not what the customer is invoiced:\n%s", totals)
}

// A month with a retainer and no hours is not an empty month.
func TestARetainerAloneIsOfferedForInvoicing(t *testing.T) {
	srv, _ := newTestServer(t)
	seedCatalogue(t, srv)

	post(t, srv, "/fees", url.Values{
		"customer": {"1"}, "charged_on": {"2026-12-01"},
		"description": {"December retainer"}, "amount": {"15000"}, "currency": {"SEK"},
	})

	body := get(t, srv, "/billing?customer=1&from=2026-12-01&to=2026-12-31").Body.String()
	if strings.Contains(body, "Nothing left to invoice") {
		t.Error("a month holding a retainer and no hours reads as nothing to invoice")
	}
	if !strings.Contains(body, "Record as billed") {
		t.Error("a month holding only a retainer cannot be billed")
	}
}
