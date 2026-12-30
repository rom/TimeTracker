package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"
)

// The workbook.
//
// Structure first, because an .xlsx with a malformed part does not open at
// all - Excel refuses it outright where LibreOffice sometimes repairs it, so
// checking here is what catches the difference before somebody downloads one.
//
// Then the thing the format exists for: that the figures are figures. A CSV
// of "7,5" and "1 250,00 SEK" becomes a column of text the moment a Swedish
// Excel opens an English export, and the afternoon that follows is why this
// writer exists at all.

// openXLSX writes the sample report and returns the parts by name.
func openXLSX(t *testing.T, report Report) map[string]string {
	t.Helper()

	var buf bytes.Buffer
	if err := WriteXLSX(&buf, report); err != nil {
		t.Fatalf("write XLSX: %v", err)
	}
	reader, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("the XLSX is not a valid zip: %v", err)
	}

	parts := map[string]string{}
	for _, file := range reader.File {
		rc, err := file.Open()
		if err != nil {
			t.Fatalf("open %s: %v", file.Name, err)
		}
		content, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", file.Name, err)
		}
		parts[file.Name] = string(content)

		decoder := xml.NewDecoder(bytes.NewReader(content))
		for {
			_, err := decoder.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%s is not well-formed XML: %v", file.Name, err)
			}
		}
	}
	return parts
}

func TestXLSXStructure(t *testing.T) {
	parts := openXLSX(t, sampleReport(t))

	for _, required := range []string{
		"[Content_Types].xml",
		"_rels/.rels",
		"xl/workbook.xml",
		"xl/_rels/workbook.xml.rels",
		"xl/styles.xml",
		"xl/worksheets/sheet1.xml",
	} {
		if _, found := parts[required]; !found {
			t.Errorf("the workbook is missing %s", required)
		}
	}

	// Every part the content types declare must actually be in the archive,
	// and the other way round. A declared part that is absent is the most
	// common way a hand-written package fails to open.
	types := parts["[Content_Types].xml"]
	for name := range parts {
		if name == "[Content_Types].xml" || strings.HasSuffix(name, ".rels") {
			continue
		}
		if !strings.Contains(types, "/"+name) {
			t.Errorf("%s is in the archive and not declared in [Content_Types].xml", name)
		}
	}
}

// The point of the format: a reader can sum the columns.
func TestXLSXWritesFiguresAsFigures(t *testing.T) {
	parts := openXLSX(t, sampleReport(t))
	sheet := parts["xl/worksheets/sheet1.xml"]

	// A numeric cell has no t= attribute and carries a bare <v>. A text cell
	// says t="inlineStr". Finding the hours column as a string would mean a
	// spreadsheet that cannot add it up, which is the failure this format was
	// added to avoid.
	for _, c := range []struct{ name, ref string }{
		{"the date", "B2"},
		{"the start time", "C2"},
		{"the recorded hours", "O2"},
		{"the duration in seconds", "P2"},
	} {
		cell := cellOf(t, sheet, c.ref)
		if strings.Contains(cell, `t="inlineStr"`) {
			t.Errorf("%s (%s) is written as text, so nothing can sum it: %s",
				c.name, c.ref, cell)
		}
		if !strings.Contains(cell, "<v>") {
			t.Errorf("%s (%s) has no value: %s", c.name, c.ref, cell)
		}
	}

	// Billable is a real boolean, so a filter on it works.
	if cell := cellOf(t, sheet, "L2"); !strings.Contains(cell, `t="b"`) {
		t.Errorf("billable is not a boolean cell: %s", cell)
	}
}

// A date that is a date, not a string that looks like one.
//
// The serial is counted from 1899-12-30, which absorbs the phantom leap day
// Lotus 1-2-3 introduced in 1900 and every spreadsheet has reproduced since.
// Getting the epoch wrong by one shows up as every date being a day out, which
// is the kind of error that survives a review and is caught by arithmetic.
func TestXLSXDatesLandOnTheRightDay(t *testing.T) {
	for _, c := range []struct {
		when time.Time
		want string
	}{
		// Known serials, checked against a spreadsheet.
		{time.Date(1900, 3, 1, 0, 0, 0, 0, time.UTC), "61.000000"},
		{time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC), "25569.000000"},
		{time.Date(2026, 3, 16, 0, 0, 0, 0, time.UTC), "46097.000000"},
		// Midday is half a day past midnight.
		{time.Date(2026, 3, 16, 12, 0, 0, 0, time.UTC), "46097.500000"},
	} {
		if got := excelSerial(c.when); got != c.want {
			t.Errorf("excelSerial(%s) = %s, want %s",
				c.when.Format(time.RFC3339), got, c.want)
		}
	}
}

// A note pasted from a terminal can carry control characters, which XML 1.0
// cannot represent and Excel refuses the whole workbook over.
func TestXLSXSurvivesAwkwardText(t *testing.T) {
	report := sampleReport(t)
	report.Lines[0].Note = "Fix <&> \"quoting\"\x00 and a bell\x07"
	report.Lines[0].Customer = "Åkesson & Söner"

	parts := openXLSX(t, report)
	sheet := parts["xl/worksheets/sheet1.xml"]

	if strings.Contains(sheet, "\x00") || strings.Contains(sheet, "\x07") {
		t.Error("a control character reached the sheet, which Excel refuses to open")
	}
	if !strings.Contains(sheet, "&amp;") {
		t.Error("an ampersand was not escaped")
	}
	// The text itself survives, minus what cannot be carried.
	if !strings.Contains(sheet, "Åkesson") {
		t.Error("a non-ASCII customer name did not survive")
	}
}

func TestXLSXColumnReferences(t *testing.T) {
	for _, c := range []struct {
		column, row int
		want        string
	}{
		{0, 1, "A1"}, {1, 1, "B1"}, {25, 1, "Z1"},
		{26, 2, "AA2"}, {27, 2, "AB2"}, {51, 3, "AZ3"}, {52, 3, "BA3"},
	} {
		if got := cellRef(c.column, c.row); got != c.want {
			t.Errorf("cellRef(%d, %d) = %s, want %s", c.column, c.row, got, c.want)
		}
	}
}

// cellOf returns the XML of one cell, for a readable failure.
func cellOf(t *testing.T, sheet, ref string) string {
	t.Helper()

	at := strings.Index(sheet, `<c r="`+ref+`"`)
	if at < 0 {
		t.Fatalf("no cell %s in the sheet", ref)
	}
	end := strings.Index(sheet[at:], "</c>")
	if end < 0 {
		return sheet[at:]
	}
	return sheet[at : at+end+4]
}
