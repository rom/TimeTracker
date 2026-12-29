package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// What an export is called.
//
// The filename carried the date range and nothing else, so a folder holding
// March for three customers held timetracker-2026-03-01-2026-03-31.pdf three
// times over and the only way to tell them apart was to open them. The export
// already knew which customer it was for; it simply did not say.

func TestASlugSurvivesAFileSystem(t *testing.T) {
	for _, c := range []struct{ name, want string }{
		{"Acme", "acme"},
		{"Acme Industries", "acme-industries"},
		{"Acme / Migration", "acme-migration"},
		// A name is not reduced to ASCII: somebody should recognise their own
		// customer in their own downloads folder.
		{"Åkesson & Söner", "åkesson-söner"},
		// The characters that actually break a download.
		{`Acme: "Q1" <report>`, "acme-q1-report"},
		{"  spaced  out  ", "spaced-out"},
		{"...", ""},
		{"", ""},
		// Long enough to leave room for the dates and the extension.
		{strings.Repeat("abcde ", 20), "abcde-abcde-abcde-abcde-abcde-abcde-abcd"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := slugForFilename(c.name); got != c.want {
				t.Errorf("slugForFilename(%q) = %q, want %q", c.name, got, c.want)
			}
		})
	}
}

func TestAnExportIsNamedAfterWhatItCovers(t *testing.T) {
	srv, _ := newTestServer(t)
	seedCatalogue(t, srv)

	iso := time.Now().UTC().Format("2006-01-02")
	post(t, srv, "/entries", url.Values{
		"assignment_id": {"1"}, "date": {iso}, "start": {"09:00"}, "duration": {"2h"},
	})

	for _, c := range []struct {
		name, query, want string
	}{
		{
			name:  "everything",
			query: "from=2026-03-01&to=2026-03-31",
			want:  "timetracker-2026-03-01-2026-03-31.csv",
		},
		{
			name:  "one customer",
			query: "customer=1&from=2026-03-01&to=2026-03-31",
			want:  "timetracker-acme-2026-03-01-2026-03-31.csv",
		},
		{
			// The most specific name wins: a filename that said
			// "acme-migration-development" would repeat what the one word
			// already places.
			name:  "one assignment",
			query: "customer=1&project=1&assignment=1&from=2026-03-01&to=2026-03-31",
			want:  "timetracker-development-2026-03-01-2026-03-31.csv",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := get(t, srv, "/export/csv?"+c.query)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET export = %d: %s", rec.Code, rec.Body.String())
			}
			disposition := rec.Header().Get("Content-Disposition")
			if !strings.Contains(disposition, c.want) {
				t.Errorf("Content-Disposition is %q, want it to name %q",
					disposition, c.want)
			}
		})
	}
}

// The document says so too. A PDF handed to a customer with "Time report" at
// the top and no name on it is the same problem one layer in.
func TestAnExportDocumentNamesItsScope(t *testing.T) {
	srv, _ := newTestServer(t)
	seedCatalogue(t, srv)

	iso := time.Now().UTC().Format("2006-01-02")
	post(t, srv, "/entries", url.Values{
		"assignment_id": {"1"}, "date": {iso}, "start": {"09:00"}, "duration": {"2h"},
	})

	body := get(t, srv, "/export/md?customer=1&from=2026-03-01&to=2026-03-31").Body.String()
	if !strings.Contains(body, "Acme") {
		t.Errorf("the export's own title does not name the customer it covers:\n%s",
			firstLines(body, 3))
	}
}

// firstLines is the head of a document, for a readable failure.
func firstLines(body string, n int) string {
	lines := strings.SplitN(body, "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}
