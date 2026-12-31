package web

import (
	"net/url"
	"strings"
	"testing"
)

// The client information on an export, and overriding it for one document.
//
// Filled in from the customer the filter names - or from the customer behind
// the project or assignment it names, because a timesheet for one assignment
// is still addressed to the client paying for it.

func TestAnExportIsAddressedToTheCustomerBehindTheFilter(t *testing.T) {
	srv, _ := newTestServer(t)

	post(t, srv, "/customers", url.Values{
		"name": {"Acme"}, "currency": {"SEK"}, "rate": {"1250"},
	})
	post(t, srv, "/customers/1", url.Values{
		"name": {"Acme"}, "currency": {"SEK"}, "rate": {"1250"},
		"contact_name": {"Ingrid"}, "contact_email": {"ingrid@example.com"},
		"reference": {"PO-4471"},
	})
	post(t, srv, "/projects", url.Values{"customer_id": {"1"}, "name": {"Migration"}, "billable": {"on"}})
	post(t, srv, "/assignments", url.Values{"project_id": {"1"}, "name": {"Dev"}, "billable": {"on"}})
	post(t, srv, "/entries", url.Values{
		"assignment_id": {"1"}, "date": {"2026-03-02"}, "start": {"09:00"},
		"duration": {"3h"}, "billable": {"on"},
	})

	// Named by customer, and named by assignment: both must find the client.
	for _, scope := range []string{"customer=1", "assignment=1"} {
		body := get(t, srv, "/export/md?from=2026-03-01&to=2026-03-31&"+scope).Body.String()
		for _, want := range []string{"Acme", "Ingrid", "ingrid@example.com", "PO-4471", "1250.00 SEK/h"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: the header is missing %q", scope, want)
			}
		}
	}
}

func TestAnExportHeaderCanBeOverriddenForOneDocument(t *testing.T) {
	srv, _ := newTestServer(t)

	post(t, srv, "/customers", url.Values{"name": {"Acme"}, "currency": {"SEK"}})
	post(t, srv, "/customers/1", url.Values{
		"name": {"Acme"}, "currency": {"SEK"},
		"contact_name": {"Ingrid"}, "reference": {"PO-4471"},
	})
	post(t, srv, "/projects", url.Values{"customer_id": {"1"}, "name": {"Migration"}})
	post(t, srv, "/assignments", url.Values{"project_id": {"1"}, "name": {"Dev"}})
	post(t, srv, "/entries", url.Values{
		"assignment_id": {"1"}, "date": {"2026-03-02"}, "start": {"09:00"}, "duration": {"3h"},
	})

	body := get(t, srv, "/export/md?from=2026-03-01&to=2026-03-31&customer=1"+
		"&contact=Stand-in&reference=PO-9999").Body.String()

	if !strings.Contains(body, "Stand-in") || !strings.Contains(body, "PO-9999") {
		t.Error("the override did not reach the document")
	}
	if strings.Contains(body, "Ingrid") || strings.Contains(body, "PO-4471") {
		t.Error("the stored value is still on the document beside the override")
	}

	// And nothing was saved: the customer's own record is unchanged.
	admin := get(t, srv, "/customers/1/edit").Body.String()
	if !strings.Contains(admin, "Ingrid") {
		t.Error("overriding a header for one export changed the customer's record")
	}
}

// The preview's override form is a GET form, so it has to resubmit the whole
// filter as hidden fields - otherwise pressing Apply silently widens the
// preview to the default date range.
func TestThePreviewKeepsItsFilterThroughTheOverrideForm(t *testing.T) {
	srv, _ := newTestServer(t)

	post(t, srv, "/customers", url.Values{"name": {"Acme"}, "currency": {"SEK"}})
	post(t, srv, "/projects", url.Values{"customer_id": {"1"}, "name": {"Migration"}})
	post(t, srv, "/assignments", url.Values{"project_id": {"1"}, "name": {"Dev"}, "billable": {"on"}})
	// With time in it: the preview shows its empty state otherwise, and the
	// override form lives in the branch that has something to preview.
	post(t, srv, "/entries", url.Values{
		"assignment_id": {"1"}, "date": {"2026-03-02"}, "start": {"09:00"},
		"duration": {"3h"}, "billable": {"on"},
	})

	body := get(t, srv, "/export/preview?from=2026-03-01&to=2026-03-31&customer=1&billable=1").Body.String()

	for _, want := range []string{
		`name="from" value="2026-03-01"`,
		`name="to" value="2026-03-31"`,
		`name="customer" value="1"`,
		`name="billable" value="1"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the override form drops %s from the filter", want)
		}
	}
	// The header parameters are the form's own inputs, never also hidden: two
	// copies of one name and the stale hidden one could win.
	if strings.Contains(body, `type="hidden" name="contact"`) {
		t.Error("contact is submitted twice, once hidden and once as an input")
	}
}
