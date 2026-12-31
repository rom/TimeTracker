package export

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// WriteXLSX renders a report as an Office Open XML workbook.
//
// A .xlsx is a ZIP of XML parts, like the .docx beside it, so this needs
// nothing beyond archive/zip and encoding/xml
// (docs/adr/0007-pure-go-document-generation.md). A library would be the
// obvious alternative and is refused for the reason that ADR gives: every
// dependency is attack surface and a build-time risk, and the subset of the
// format a time report needs is small enough to write.
//
// The parts are the minimum a conforming reader requires:
//
//	[Content_Types].xml        declares the type of every part
//	_rels/.rels                points at the workbook
//	xl/workbook.xml            the sheet list
//	xl/_rels/workbook.xml.rels points at the sheet and the styles
//	xl/styles.xml              the number formats the cells refer to
//	xl/worksheets/sheet1.xml   the cells
//
// What makes this worth having over the CSV it sits beside is that the figures
// arrive as figures. A CSV of "7,5" and "1 250,00 SEK" is a column of text the
// moment a Swedish Excel opens an English export, and summing it is somebody's
// afternoon. Here a duration is a number with a number format, a date is a
// date serial, and money is a number with two decimals - so a pivot table over
// the result works without anybody retyping a column.

// WriteXLSX writes the report as a spreadsheet.
func WriteXLSX(w io.Writer, report Report) error {
	archive := zip.NewWriter(w)

	sheet, err := sheetXML(report)
	if err != nil {
		return err
	}

	// The client information goes on a sheet of its own rather than in rows
	// above the table. Rows above would shift every cell reference, push the
	// totals row down and break the autoFilter range - and would put prose in
	// the first rows of a sheet somebody opens to sum a column. A second sheet
	// leaves the data exactly as it was and is the shape a reader expects.
	//
	// Omitted entirely when there is nothing to say, so an export without
	// client information produces the same workbook it produced before this
	// existed.
	withHeader := !report.Header.Empty()

	parts := []struct{ name, content string }{
		{"[Content_Types].xml", xlsxContentTypesFor(withHeader)},
		{"_rels/.rels", xlsxRootRels},
		{"xl/workbook.xml", xlsxWorkbookFor(withHeader)},
		{"xl/_rels/workbook.xml.rels", xlsxWorkbookRelsFor(withHeader)},
		{"xl/styles.xml", xlsxStyles},
		{"xl/worksheets/sheet1.xml", sheet},
	}
	if withHeader {
		parts = append(parts, struct{ name, content string }{
			"xl/worksheets/sheet2.xml", xlsxHeaderSheet(report.Header),
		})
	}

	for _, part := range parts {
		writer, err := archive.Create(part.name)
		if err != nil {
			return fmt.Errorf("create %s: %w", part.name, err)
		}
		if _, err := io.WriteString(writer, part.content); err != nil {
			return fmt.Errorf("write %s: %w", part.name, err)
		}
	}

	if err := archive.Close(); err != nil {
		return fmt.Errorf("finish XLSX: %w", err)
	}
	return nil
}

// The style indexes declared in xlsxStyles below, named rather than numbered at
// the call sites: a cell carrying s="3" says nothing, and the numbers shift
// whenever a format is added.
const (
	styleDefault  = 0
	styleHeader   = 1
	styleDate     = 2
	styleTime     = 3
	styleHours    = 4
	styleMoney    = 5
	styleBoldText = 6
)

// xlsxColumns are the sheet's columns, in order.
//
// The same columns as the CSV, in the same order, deliberately: somebody who
// has built a formula against one export should not have to rewrite it because
// they switched format. What differs is the type of each cell, which is the
// point of the format.
var xlsxColumns = []struct {
	header string
	width  float64
}{
	{"ID", 7}, {"Date", 12}, {"Start", 9}, {"End", 9},
	{"Customer", 20}, {"Project", 20}, {"Assignment", 20},
	{"Note", 40}, {"Tags", 18}, {"User", 16}, {"Entered by", 16},
	{"Billable", 9}, {"Kind", 10}, {"Status", 11},
	{"Hours", 9}, {"Seconds", 10},
	{"Billable hours", 14}, {"Rounding", 12},
	{"Rate", 11}, {"Amount", 12}, {"Currency", 10},
}

// sheetXML renders the worksheet.
func sheetXML(report Report) (string, error) {
	loc := locationOf(report.TimeZone)

	var out strings.Builder
	out.WriteString(xml.Header)
	out.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)

	// Column widths, so the note column is readable and the date column does
	// not show ######. A spreadsheet nobody has to resize before reading is
	// the difference between an export and a chore.
	out.WriteString(`<cols>`)
	for i, column := range xlsxColumns {
		fmt.Fprintf(&out, `<col min="%d" max="%d" width="%g" customWidth="1"/>`,
			i+1, i+1, column.width)
	}
	out.WriteString(`</cols>`)

	out.WriteString(`<sheetData>`)

	// The header row.
	out.WriteString(`<row r="1">`)
	for i, column := range xlsxColumns {
		writeInlineString(&out, cellRef(i, 1), styleHeader, column.header)
	}
	out.WriteString(`</row>`)

	for n, line := range report.Lines {
		row := n + 2
		fmt.Fprintf(&out, `<row r="%d">`, row)

		writeNumber(&out, cellRef(0, row), styleDefault, strconv.FormatInt(line.ID, 10))
		writeNumber(&out, cellRef(1, row), styleDate, excelSerial(line.Date.In(loc)))
		writeNumber(&out, cellRef(2, row), styleTime, excelSerial(line.Start.In(loc)))
		if line.End != nil {
			writeNumber(&out, cellRef(3, row), styleTime, excelSerial(line.End.In(loc)))
		}
		writeInlineString(&out, cellRef(4, row), styleDefault, line.Customer)
		writeInlineString(&out, cellRef(5, row), styleDefault, line.Project)
		writeInlineString(&out, cellRef(6, row), styleDefault, line.Assignment)
		writeInlineString(&out, cellRef(7, row), styleDefault, line.Note)
		writeInlineString(&out, cellRef(8, row), styleDefault, strings.Join(line.Tags, " "))
		writeInlineString(&out, cellRef(9, row), styleDefault, line.User)
		writeInlineString(&out, cellRef(10, row), styleDefault, line.EnteredBy)
		// A boolean cell rather than the word: a filter on "billable = TRUE"
		// is what somebody opens this to do.
		writeBool(&out, cellRef(11, row), line.Billable)
		writeInlineString(&out, cellRef(12, row), styleDefault, line.Kind)
		writeInlineString(&out, cellRef(13, row), styleDefault, line.Status)
		writeNumber(&out, cellRef(14, row), styleHours, hoursOf(line.Seconds))
		writeNumber(&out, cellRef(15, row), styleDefault, strconv.FormatInt(line.Seconds, 10))
		writeNumber(&out, cellRef(16, row), styleHours, hoursOf(line.BillableSecond))
		writeInlineString(&out, cellRef(17, row), styleDefault, line.RoundingRule)
		// Money as a number of units, not minor units and not a formatted
		// string: 1250.00, which sums.
		if line.RateMinor != 0 {
			writeNumber(&out, cellRef(18, row), styleMoney, minorToUnits(line.RateMinor))
		}
		if line.AmountMinor != 0 {
			writeNumber(&out, cellRef(19, row), styleMoney, minorToUnits(line.AmountMinor))
		}
		writeInlineString(&out, cellRef(20, row), styleDefault, line.Currency)

		out.WriteString(`</row>`)
	}

	// The totals, one blank row below the last entry, so a reader sees the
	// figure the document is about without adding a column up.
	//
	// Money is totalled per currency and never summed across them - there is no
	// conversion anywhere in this application, and a single figure adding
	// kronor to euros is wrong in a way nobody notices until it is quoted. One
	// currency puts its amount on the same row as the hours; several get a row
	// each below it, named.
	row := len(report.Lines) + 3
	fmt.Fprintf(&out, `<row r="%d">`, row)
	writeInlineString(&out, cellRef(13, row), styleBoldText, "Total")
	writeNumber(&out, cellRef(14, row), styleHours, hoursOf(report.Totals.SummedSeconds))
	writeNumber(&out, cellRef(16, row), styleHours, hoursOf(report.Totals.BillableSeconds))

	currencies := make([]string, 0, len(report.Totals.AmountsByCurrency))
	for currency := range report.Totals.AmountsByCurrency {
		currencies = append(currencies, currency)
	}
	sort.Strings(currencies)

	if len(currencies) == 1 {
		writeNumber(&out, cellRef(19, row), styleMoney,
			minorToUnits(report.Totals.AmountsByCurrency[currencies[0]]))
		writeInlineString(&out, cellRef(20, row), styleBoldText, currencies[0])
		out.WriteString(`</row>`)
	} else {
		out.WriteString(`</row>`)
		for _, currency := range currencies {
			row++
			fmt.Fprintf(&out, `<row r="%d">`, row)
			writeNumber(&out, cellRef(19, row), styleMoney,
				minorToUnits(report.Totals.AmountsByCurrency[currency]))
			writeInlineString(&out, cellRef(20, row), styleBoldText, currency)
			out.WriteString(`</row>`)
		}
	}

	out.WriteString(`</sheetData>`)

	// A filter over the entries, which is the first thing anybody does to a
	// sheet of five thousand rows. It covers the header and the entries and
	// stops short of the totals, so filtering does not hide them.
	if len(report.Lines) > 0 {
		fmt.Fprintf(&out, `<autoFilter ref="A1:%s"/>`,
			cellRef(len(xlsxColumns)-1, len(report.Lines)+1))
	}

	out.WriteString(`</worksheet>`)
	return out.String(), nil
}

// cellRef renders a zero-based column and a one-based row as "A1".
func cellRef(column, row int) string {
	name := ""
	for n := column; ; n = n/26 - 1 {
		name = string(rune('A'+n%26)) + name
		if n < 26 {
			break
		}
	}
	return name + strconv.Itoa(row)
}

// writeInlineString writes a text cell.
//
// Inline rather than through a shared-strings table. A workbook of five
// thousand distinct notes gains nothing from sharing them, and the table is a
// second part that has to agree with the sheet - an index pointing at the
// wrong string is a corruption no test of the sheet alone would catch.
func writeInlineString(out *strings.Builder, ref string, style int, value string) {
	if value == "" {
		return
	}
	fmt.Fprintf(out, `<c r="%s" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`,
		ref, style, escapeXLSXText(value))
}

// writeNumber writes a numeric cell. The value is already rendered.
func writeNumber(out *strings.Builder, ref string, style int, value string) {
	fmt.Fprintf(out, `<c r="%s" s="%d"><v>%s</v></c>`, ref, style, value)
}

// writeBool writes a TRUE/FALSE cell, which a filter understands as one.
func writeBool(out *strings.Builder, ref string, value bool) {
	n := 0
	if value {
		n = 1
	}
	fmt.Fprintf(out, `<c r="%s" s="%d" t="b"><v>%d</v></c>`, ref, styleDefault, n)
}

// escapeXLSXText escapes a value for XML and removes what the format cannot
// carry.
//
// Control characters below space are not representable in an XML 1.0 document
// and a note can contain them - pasted from a terminal, most often. Excel
// rejects the whole workbook over one, so they are dropped here rather than
// producing a file that will not open.
func escapeXLSXText(value string) string {
	var clean strings.Builder
	for _, r := range value {
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			continue
		}
		clean.WriteRune(r)
	}
	var escaped strings.Builder
	_ = xml.EscapeText(&escaped, []byte(clean.String()))
	return escaped.String()
}

// excelSerial renders an instant as the number of days since 1899-12-30.
//
// Which is the epoch Excel counts from, for a reason worth knowing: Lotus 1-2-3
// treated 1900 as a leap year, it was not, and every spreadsheet since has
// reproduced the error for compatibility. Counting from the 30th rather than
// the 31st absorbs the phantom day, so dates after February 1900 - which is all
// of them here - land correctly.
func excelSerial(t time.Time) string {
	const epochDays = 25569 // 1970-01-01 as an Excel serial

	// Built from the local calendar date and clock rather than from the
	// instant, so a day is the day it was recorded in the reader's zone rather
	// than whatever UTC makes of it. The caller has already converted.
	midnight := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	seconds := float64(t.Hour()*3600 + t.Minute()*60 + t.Second())
	serial := float64(midnight.Unix())/86400 + epochDays + seconds/86400
	return strconv.FormatFloat(serial, 'f', 6, 64)
}

// hoursOf renders seconds as decimal hours, which is what a spreadsheet sums.
func hoursOf(seconds int64) string {
	return strconv.FormatFloat(float64(seconds)/3600, 'f', 4, 64)
}

// minorToUnits renders minor units as a decimal amount: 125000 becomes 1250.00.
func minorToUnits(minor int64) string {
	return strconv.FormatFloat(float64(minor)/100, 'f', 2, 64)
}

// The parts that never vary.
//
// Written as constants rather than generated, because they are the same six
// lines of boilerplate in every workbook and a generator for them would be
// more code than the strings.

const xlsxContentTypes = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
  <Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
  <Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>
</Types>`

const xlsxRootRels = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`

// The sheet is named "Time" rather than "Sheet1": a workbook pasted into
// another one keeps its tab name, and "Sheet1" says nothing.
const xlsxWorkbook = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"
          xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets><sheet name="Time" sheetId="1" r:id="rId1"/></sheets>
</workbook>`

const xlsxWorkbookRels = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`

// The styles the cells refer to by index.
//
// The order of cellXfs is the contract: the constants above are indexes into
// it, and inserting one in the middle silently re-formats every column after
// it. Append only.
//
// The date and time formats are ISO rather than locale-dependent built-ins, for
// the reason the date setting exists (ADR-0025): a workbook opened in another
// country should say the same day it said here. A spreadsheet will still
// re-render them in the reader's locale if they reformat the column, which is
// their choice to make.
const xlsxStyles = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <numFmts count="4">
    <numFmt numFmtId="164" formatCode="yyyy\-mm\-dd"/>
    <numFmt numFmtId="165" formatCode="hh:mm"/>
    <numFmt numFmtId="166" formatCode="0.00"/>
    <numFmt numFmtId="167" formatCode="#,##0.00"/>
  </numFmts>
  <fonts count="2">
    <font><sz val="11"/><name val="Calibri"/></font>
    <font><b/><sz val="11"/><name val="Calibri"/></font>
  </fonts>
  <fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>
  <borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>
  <cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
  <cellXfs count="7">
    <xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>
    <xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/>
    <xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>
    <xf numFmtId="165" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>
    <xf numFmtId="166" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>
    <xf numFmtId="167" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>
    <xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/>
  </cellXfs>
  <!-- The Normal style. A workbook without it opens, and every reader that
       checks says so: openpyxl warns, and a stricter one is entitled to
       refuse. Six lines to not be the package that is almost right. -->
  <cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>
</styleSheet>`

// ------------------------------------------------- the client-information sheet --

// xlsxHeaderSheet renders the client information as a two-column sheet.
//
// Label in the first column, value in the second, one field per row, in the
// order Header.Fields gives - the same order the document formats print, so a
// reader who has both in front of them sees one document.
func xlsxHeaderSheet(header Header) string {
	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	out.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	// Wide enough for an address without wrapping it.
	out.WriteString(`<cols><col min="1" max="1" width="16" customWidth="1"/>` +
		`<col min="2" max="2" width="52" customWidth="1"/></cols>`)
	out.WriteString(`<sheetData>`)

	for n, field := range header.Fields() {
		row := n + 1
		fmt.Fprintf(&out, `<row r="%d">`, row)
		// The label in the bold style, so the two columns read as a definition
		// list rather than as data.
		writeInlineString(&out, cellRef(0, row), styleBoldText, field.Label)
		writeInlineString(&out, cellRef(1, row), styleDefault, field.Value)
		out.WriteString(`</row>`)
	}

	out.WriteString(`</sheetData></worksheet>`)
	return out.String()
}

// xlsxContentTypesFor declares the parts, with or without the second sheet.
func xlsxContentTypesFor(withHeader bool) string {
	if !withHeader {
		return xlsxContentTypes
	}
	return strings.Replace(xlsxContentTypes,
		`<Override PartName="/xl/styles.xml"`,
		`<Override PartName="/xl/worksheets/sheet2.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`+
			"\n  "+`<Override PartName="/xl/styles.xml"`, 1)
}

// xlsxWorkbookFor lists the sheets, with or without the second.
func xlsxWorkbookFor(withHeader bool) string {
	if !withHeader {
		return xlsxWorkbook
	}
	return strings.Replace(xlsxWorkbook,
		`<sheet name="Time" sheetId="1" r:id="rId1"/></sheets>`,
		`<sheet name="Time" sheetId="1" r:id="rId1"/>`+
			`<sheet name="Details" sheetId="2" r:id="rId3"/></sheets>`, 1)
}

// xlsxWorkbookRelsFor points at the second sheet when there is one.
//
// rId3 rather than rId2, because rId2 is already the stylesheet: a workbook
// whose relationship ids collide opens as a repair prompt.
func xlsxWorkbookRelsFor(withHeader bool) string {
	if !withHeader {
		return xlsxWorkbookRels
	}
	return strings.Replace(xlsxWorkbookRels, "</Relationships>",
		`  <Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet2.xml"/>`+
			"\n</Relationships>", 1)
}
