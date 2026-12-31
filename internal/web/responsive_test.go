package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The application on a screen narrower than a desk.
//
// DESIGN.md §11 has always said the interface is responsive. It was not: the
// top bar was a flex row with no wrap holding thirteen navigation links, two
// pickers, a clock, a date and a name, so below 1440px it simply ran off the
// side and took the page's horizontal scrollbar with it - 374px of overflow on
// a 390px phone, and still 46px at 1280, where it clipped the signed-in name.
// Every screen, every size below a large laptop.
//
// None of this can be measured from Go. What can be checked is the structure
// that makes it true, and that is what these tests do: the rules that wrap, and
// the wrapper that every wide table sits in. The browser measurements are in
// docs/TEST.md §5 and were taken by hand; these keep the structure from
// quietly reverting between those passes.

// stylesheet reads the embedded CSS once.
func stylesheet(t *testing.T) string {
	t.Helper()

	css, err := staticFS.ReadFile("static/css/app.css")
	if err != nil {
		t.Fatalf("read stylesheet: %v", err)
	}
	return string(css)
}

// TestTheRowsThatMustWrapDoWrap.
//
// Each of these is a row of controls whose natural width exceeds a phone, and
// each one in turn was the thing still pushing the page sideways once the row
// above it had been fixed. They are listed together because the lesson is the
// list: a flex row of unknown-width controls in a layout that claims to be
// responsive needs flex-wrap, and the default is the wrong one.
func TestTheRowsThatMustWrapDoWrap(t *testing.T) {
	css := stylesheet(t)

	for _, row := range []struct {
		selector, why string
	}{
		{".topbar", "the whole bar, so the right-hand cluster drops below the navigation rather than off the edge"},
		{".mainnav", "thirteen links will not fit on one line on a phone"},
		{".topbar-right", "two pickers, a clock, a date, a name and sign-out"},
		{".date-nav", "previous, today, next, a date picker, Go and Month"},
		{".export-bar", "six export formats and a preview link"},
	} {
		rule := ruleFor(css, row.selector)
		if rule == "" {
			t.Errorf("%s is no longer in the stylesheet, so this test is not "+
				"checking what it claims to", row.selector)
			continue
		}
		if !strings.Contains(rule, "flex-wrap: wrap") {
			t.Errorf("%s does not wrap, and it must: %s\n%s",
				row.selector, row.why, strings.TrimSpace(rule))
		}
	}

	// Wrapping is not enough on its own. flex: 1 made the navigation the thing
	// that absorbed whatever space the search box and the right-hand cluster
	// left over, so it wrapped twelve links onto seven rows inside 149 pixels
	// at 1000px wide while the chrome beside it sat comfortably on one. A
	// minimum width is what makes the chrome wrap first.
	nav := ruleFor(css, ".mainnav")
	if !strings.Contains(nav, "min-width") {
		t.Error(".mainnav has no minimum width, so it will be squeezed to " +
			"whatever the search box and the pickers leave it rather than " +
			"pushing them onto the next row")
	}

	// The exception, and it is a real one: the left-hand rail is a column, and
	// a column that wraps wraps into a second column - which in a rail with a
	// max-height of one viewport silently splits the navigation in two.
	rail := ruleFor(css, `[data-nav="left"] .topbar`)
	if !strings.Contains(rail, "flex-wrap: nowrap") {
		t.Error(`[data-nav="left"] .topbar must say flex-wrap: nowrap; it is a ` +
			`column, and the top bar's wrapping would split the rail into two columns`)
	}
}

// TestAWideTableScrollsItselfRatherThanThePage.
//
// Two halves, and both are needed.
//
// The first is that paint containment is declared. overflow-x alone clips the
// table visually but Chromium still propagates the table's layout overflow to
// the root, so the whole page scrolls sideways behind an apparently contained
// table - measured at 74px of page scroll on a 390px screen with the table
// correctly clipped at 350px. Paint containment states what is already true of
// a scroll container and stops the propagation.
//
// The second is that every table actually sits in one. That is the half that
// rots: the rule is invisible from the template, so a new screen with a wide
// table looks finished and reintroduces the bug on one page.
func TestAWideTableScrollsItselfRatherThanThePage(t *testing.T) {
	css := stylesheet(t)

	scroll := ruleFor(css, ".grid-scroll")
	if !strings.Contains(scroll, "overflow-x: auto") {
		t.Error(".grid-scroll no longer scrolls its own overflow")
	}
	if !strings.Contains(scroll, "contain:") {
		t.Error(".grid-scroll must declare paint containment; without it the " +
			"table is clipped but the page scrolls sideways behind it anyway")
	}

	opening := regexp.MustCompile(`<table(?:[ \t\n][^>]*)?>`)
	templates, err := filepath.Glob("templates/*.html")
	if err != nil || len(templates) == 0 {
		t.Fatalf("no templates found: %v", err)
	}

	for _, path := range templates {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		markup := string(source)
		for _, at := range opening.FindAllStringIndex(markup, -1) {
			before := strings.TrimRight(markup[:at[0]], " \t\r\n")
			if strings.HasSuffix(before, `<div class="grid-scroll">`) {
				continue
			}
			// Enough of the line to find it by eye, without printing a table.
			line := 1 + strings.Count(markup[:at[0]], "\n")
			t.Errorf(`%s:%d: %s is not wrapped in <div class="grid-scroll">, `+
				`so on a narrow screen it widens the whole page instead of `+
				`scrolling itself`,
				filepath.Base(path), line, strings.TrimSpace(markup[at[0]:at[1]]))
		}
	}
}

// ruleFor returns the declaration block of the first rule whose selector list
// begins with the given selector.
//
// Deliberately simple: this stylesheet is hand-written, one rule per selector,
// and a parser that handled every CSS edge case would be a worse test than one
// that fails loudly when the file stops looking the way it looks.
func ruleFor(css, selector string) string {
	for _, prefix := range []string{"\n" + selector + " {", "\n" + selector + ",", "\n" + selector + "{"} {
		at := strings.Index(css, prefix)
		if at < 0 {
			continue
		}
		open := strings.Index(css[at:], "{")
		close := strings.Index(css[at:], "}")
		if open < 0 || close < 0 || close < open {
			return ""
		}
		return css[at+open : at+close]
	}
	return ""
}

// TestTheHeaderDropsItsDateJumpOnAPhone.
//
// The one control in the bar that is dropped rather than shrunk, and the one
// that has to be declared in the right order to be dropped at all: a date
// input and its button are about 210 pixels, the chrome row is already full,
// so on a phone it takes a row of its own and the header goes from 198 to 240
// pixels on every screen.
//
// Written after getting it wrong. The rule that hides it was inside the media
// query and the rule that shows it was below, so the later one won on source
// order and the control stayed: the measurement said 240px while the
// stylesheet said otherwise. A declaration order that only shows up as forty
// pixels in a screenshot is worth a test.
func TestTheHeaderDropsItsDateJumpOnAPhone(t *testing.T) {
	css := stylesheet(t)

	base := strings.Index(css, ".topbar-goto {")
	if base < 0 {
		t.Fatal(".topbar-goto is no longer in the stylesheet, so this test is " +
			"not checking what it claims to")
	}
	narrow := strings.Index(css, "@media (max-width: 700px)")
	if narrow < 0 {
		t.Fatal("no narrow-screen media query")
	}
	if base > narrow {
		t.Error(".topbar-goto is declared after the narrow-screen media query, " +
			"so the rule that drops it on a phone loses on source order and " +
			"the header grows by a row there")
	}

	hidden := css[narrow:]
	if at := strings.Index(hidden, ".topbar-goto"); at < 0 {
		t.Error("the narrow-screen rules say nothing about the header's date " +
			"jump, which costs a phone a whole row of header for a control " +
			"the day, week and month screens already carry under their heading")
	}
}

// TestEveryNavigationLinkSitsInATier.
//
// The navigation is two groups - the daily screens, then everything set up
// once or consulted occasionally - and the grouping is load-bearing twice
// over. It is what makes the second tier drawable in a quieter style, and on a
// phone it is what the stylesheet dissolves: .nav-group { display: contents }
// hands the links straight back to the bar, because two flex containers cannot
// share a line and the grouping would otherwise cost a whole row (231px over
// four rows against 198px over three, measured at 390px).
//
// Both halves rot the same way: a new link added to the <nav> rather than to
// one of the two groups looks right on a desk, is styled as neither tier, and
// on a phone sits in a third flex container that takes a row of its own.
func TestEveryNavigationLinkSitsInATier(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("templates", "layout.html"))
	if err != nil {
		t.Fatalf("read layout.html: %v", err)
	}
	markup := string(source)

	open := strings.Index(markup, `<nav class="mainnav"`)
	shut := strings.Index(markup[open:], "</nav>")
	if open < 0 || shut < 0 {
		t.Fatal(`layout.html no longer has a <nav class="mainnav"> ... </nav>, ` +
			`so this test is not checking what it claims to`)
	}
	nav := markup[open : open+shut]

	// Tags in document order. Nested spans are real - the inbox badge is one -
	// so the group has to be closed by depth rather than by the next </span>.
	token := regexp.MustCompile(`<span\b[^>]*>|</span>|<a\b[^>]*>`)
	depth, group := 0, -1
	for _, at := range token.FindAllStringIndex(nav, -1) {
		tag := nav[at[0]:at[1]]
		switch {
		case strings.HasPrefix(tag, "</span"):
			depth--
			if depth == group {
				group = -1
			}
		case strings.HasPrefix(tag, "<span"):
			if group < 0 && strings.Contains(tag, "nav-group") {
				group = depth
			}
			depth++
		default:
			if group < 0 {
				line := 1 + strings.Count(markup[:open+at[0]], "\n")
				t.Errorf(`layout.html:%d: %s is in the navigation but in `+
					`neither tier; put it in the nav-primary or the `+
					`nav-secondary group`, line, strings.TrimSpace(tag))
			}
		}
	}

	if !strings.Contains(nav, "nav-primary") || !strings.Contains(nav, "nav-secondary") {
		t.Error("the navigation no longer has both tiers")
	}

	css := stylesheet(t)
	collapse := regexp.MustCompile(`\.nav-group\s*\{[^}]*display:\s*contents`)
	if !collapse.MatchString(css) {
		t.Error(".nav-group is never given display: contents, so on a phone " +
			"the two tiers are two flex containers and cannot share a line: " +
			"the grouping costs a row that the links would not")
	}
}

// TestThePrintStylesheetHidesWhatOnlyWorksByBeingClicked.
//
// There was no @media print rule at all until the yearly overview, which is
// explicitly a thing people print and hand to an accountant. Printing any
// screen before it put the whole navigation, the search box and every button
// on the paper.
//
// Asserted against the stylesheet rather than a rendered page, as the other
// tests in this file are: a rendering check needs a browser, and what is being
// guarded is that these rules exist at all and have not been deleted by
// somebody tidying the file.
func TestThePrintStylesheetHidesWhatOnlyWorksByBeingClicked(t *testing.T) {
	css, err := staticFS.ReadFile("static/css/app.css")
	if err != nil {
		t.Fatalf("read the stylesheet: %v", err)
	}
	start := strings.Index(string(css), "@media print")
	if start < 0 {
		t.Fatal("there is no print stylesheet, so every screen prints its navigation")
	}
	block := string(css)[start:]

	for _, selector := range []string{
		".mainnav",      // the whole navigation
		".topbar-right", // the clock, the theme picker, the help button
		".topbar-search",
		".no-print", // what a screen marks itself
		"button",
	} {
		if !strings.Contains(block, selector) {
			t.Errorf("the print stylesheet does not hide %s", selector)
		}
	}

	// A table that runs over a page break keeps its headings, which is the
	// same failure the PDF export's repeating header exists to prevent.
	if !strings.Contains(block, "table-header-group") {
		t.Error("a printed table does not repeat its headings across a page break")
	}
	// The screen's horizontal scroller is meaningless on paper.
	if !strings.Contains(block, ".grid-scroll") {
		t.Error("a wide table is still clipped to a scroller nobody can scroll on paper")
	}
}
