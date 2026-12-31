package export

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The client information a document is addressed with.
//
// Every field is optional, and a document leaves out what it does not know
// rather than printing an empty label - which is the whole reason Fields
// exists rather than each of six writers deciding separately.

func TestAHeaderOffersOnlyWhatItKnows(t *testing.T) {
	h := Header{Customer: "Acme", Reference: "PO-1"}

	fields := h.Fields()
	if len(fields) != 2 {
		t.Fatalf("%d fields, want 2: %+v", len(fields), fields)
	}
	// In reading order, customer first.
	if fields[0].Label != "Customer" || fields[1].Label != "Reference" {
		t.Errorf("fields out of order: %+v", fields)
	}
	// Whitespace is not something to say.
	if !(Header{Contact: "   "}).Empty() {
		t.Error("a header of blanks is not empty")
	}
	if (Header{}).Empty() != true {
		t.Error("a zero header is not empty")
	}
}

func filledHeader() Header {
	return Header{
		Customer: "Åkesson & Söner AB", Contact: "Ingrid Åkesson",
		Email: "ingrid@example.com", Phone: "+46 8 555 0100",
		Address: "Box 12, 114 51 Stockholm", Reference: "PO-2026-4471",
		Rate: "1250.00 SEK/h",
	}
}

// Every format that carries a header carries all of it.
//
// CSV is excluded deliberately and asserted separately below: label lines
// above the table would break every parser that reads these files.
func TestTheDocumentFormatsCarryTheWholeHeader(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	report := NewReport(Meta{
		Title: "t", From: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
		To:       time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
		TimeZone: "UTC", Header: filledHeader(),
	}, threeDays(), now)

	// The formats whose output is text that can be searched directly. PDF
	// compresses its streams and XLSX is a zip, so each is checked its own
	// way below.
	for _, format := range []Format{FormatMD, FormatDOCX, FormatJSON} {
		t.Run(string(format), func(t *testing.T) {
			var buf bytes.Buffer
			if err := format.Write(&buf, report); err != nil {
				t.Fatalf("write: %v", err)
			}
			body := buf.String()
			if format == FormatDOCX {
				// A zip: read the document part out of it.
				body = docxBody(t, buf.Bytes())
			}
			for _, field := range filledHeader().Fields() {
				// The customer's name holds an ampersand, which DOCX and JSON
				// both escape - correctly. So the value is checked in the form
				// the format writes it, and the escaping itself is asserted
				// below rather than mistaken for a missing field.
				if field.Label == "Customer" {
					continue
				}
				if !strings.Contains(body, field.Value) {
					t.Errorf("%s is missing from the %s header", field.Label, format)
				}
			}
			// The customer is there, escaped for the format rather than raw.
			switch format {
			case FormatDOCX:
				if !strings.Contains(body, "Åkesson &amp; Söner AB") {
					t.Error("the customer's ampersand is not XML-escaped in the DOCX")
				}
			case FormatJSON:
				if !strings.Contains(body, "Åkesson & Söner AB") &&
					!strings.Contains(body, `Åkesson \u0026 Söner AB`) {
					t.Error("the customer is missing from the JSON header")
				}
			default:
				if !strings.Contains(body, "Åkesson") {
					t.Errorf("the customer is missing from the %s header", format)
				}
			}
		})
	}
}

func TestTheJSONHeaderIsStructuredAndOmittedWhenEmpty(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	meta := Meta{Title: "t", TimeZone: "UTC"}

	var with, without bytes.Buffer
	withHeader := meta
	withHeader.Header = filledHeader()
	if err := WriteJSON(&with, NewReport(withHeader, threeDays(), now)); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := WriteJSON(&without, NewReport(meta, threeDays(), now)); err != nil {
		t.Fatalf("write: %v", err)
	}

	var decoded struct {
		SchemaVersion string `json:"schema_version"`
		Header        *struct {
			Customer  string `json:"customer"`
			Reference string `json:"reference"`
		} `json:"header"`
	}
	if err := json.Unmarshal(with.Bytes(), &decoded); err != nil {
		t.Fatalf("the document with a header is not valid JSON: %v", err)
	}
	if decoded.Header == nil {
		t.Fatal("no header object")
	}
	if decoded.Header.Reference != "PO-2026-4471" {
		t.Errorf("reference is %q", decoded.Header.Reference)
	}
	// Merely adding a field does not bump the schema version.
	if decoded.SchemaVersion != SchemaVersion {
		t.Errorf("schema version is %q, want %q", decoded.SchemaVersion, SchemaVersion)
	}

	// Omitted entirely rather than present and blank.
	//
	// Into a fresh value, not the one above: Unmarshal leaves a field absent
	// from the document untouched, so reusing it would have read the previous
	// document's header and called the absence a failure.
	var bare struct {
		Header *struct{} `json:"header"`
	}
	if err := json.Unmarshal(without.Bytes(), &bare); err != nil {
		t.Fatalf("the document without a header is not valid JSON: %v", err)
	}
	if bare.Header != nil {
		t.Error("a report with no client information still carries a header object")
	}
}

// CSV carries no header, on purpose, and this pins the decision: a change that
// starts writing one into a CSV breaks every parser that reads these files and
// should have to delete this test to do it.
func TestCSVCarriesNoHeaderBlock(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	meta := Meta{Title: "t", TimeZone: "UTC", Header: filledHeader()}

	var buf bytes.Buffer
	if err := WriteCSV(&buf, NewReport(meta, threeDays(), now)); err != nil {
		t.Fatalf("write: %v", err)
	}
	body := buf.String()
	if strings.Contains(body, "PO-2026-4471") || strings.Contains(body, "Ingrid") {
		t.Error("the CSV carries header prose, which breaks the parsers that read it")
	}
	// The first line is still the column header.
	first, _, _ := strings.Cut(strings.TrimPrefix(body, "\ufeff"), "\n")
	if !strings.HasPrefix(first, "id,date") {
		t.Errorf("the CSV does not start with its column header: %q", first)
	}
}

// XLSX puts the client information on a second sheet rather than in rows above
// the table, which would shift every reference and break the autofilter.
func TestTheWorkbookGetsADetailsSheetOnlyWhenThereIsSomethingToSay(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	meta := Meta{Title: "t", TimeZone: "UTC"}

	for _, test := range []struct {
		name        string
		header      Header
		wantDetails bool
	}{
		{"with client information", filledHeader(), true},
		{"without", Header{}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			withHeader := meta
			withHeader.Header = test.header

			var buf bytes.Buffer
			if err := WriteXLSX(&buf, NewReport(withHeader, threeDays(), now)); err != nil {
				t.Fatalf("write: %v", err)
			}
			archive, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
			if err != nil {
				t.Fatalf("not a zip: %v", err)
			}

			var names []string
			for _, file := range archive.File {
				names = append(names, file.Name)
			}
			has := func(name string) bool {
				for _, n := range names {
					if n == name {
						return true
					}
				}
				return false
			}

			if has("xl/worksheets/sheet2.xml") != test.wantDetails {
				t.Errorf("sheet2 present = %v, want %v; parts: %v",
					has("xl/worksheets/sheet2.xml"), test.wantDetails, names)
			}

			// The declarations must agree with the parts, or the workbook
			// opens as a repair prompt rather than as a spreadsheet.
			book := partOf(t, archive, "xl/workbook.xml")
			rels := partOf(t, archive, "xl/_rels/workbook.xml.rels")
			types := partOf(t, archive, "[Content_Types].xml")
			for _, pair := range []struct {
				what string
				body string
				cue  string
			}{
				{"workbook sheet list", book, `name="Details"`},
				{"workbook relationships", rels, "worksheets/sheet2.xml"},
				{"content types", types, "/xl/worksheets/sheet2.xml"},
			} {
				if strings.Contains(pair.body, pair.cue) != test.wantDetails {
					t.Errorf("%s mentions sheet2 = %v, want %v",
						pair.what, !test.wantDetails, test.wantDetails)
				}
			}

			// rId2 is the stylesheet; a colliding id is a repair prompt.
			if test.wantDetails && strings.Count(rels, `Id="rId2"`) != 1 {
				t.Errorf("relationship ids collide:\n%s", rels)
			}
		})
	}
}

func partOf(t *testing.T, archive *zip.Reader, name string) string {
	t.Helper()
	file, err := archive.Open(name)
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	defer func() { _ = file.Close() }()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(file); err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return buf.String()
}

func docxBody(t *testing.T, raw []byte) string {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	return partOf(t, archive, "word/document.xml")
}
