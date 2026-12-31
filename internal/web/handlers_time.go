package web

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/rom/timetracker/internal/auth"
	"github.com/rom/timetracker/internal/domain"
	"github.com/rom/timetracker/internal/export"
	"github.com/rom/timetracker/internal/i18n"
	"github.com/rom/timetracker/internal/service"
)

// pageData is what every full page render receives. The common fields (the
// acting user, the running timers, the theme) appear on every screen, so they are
// assembled once rather than by each handler.
type pageData struct {
	Title  string
	Active string // which navigation item to highlight
	User   domain.User
	Now    time.Time

	// Printer renders every user-visible string in the request's language.
	// Templates reach it as {{.T "key"}}, so no template needs to know how the
	// language was chosen.
	Printer *i18n.Printer
	// Lang is the BCP 47 tag for the document's lang attribute. A screen reader
	// picks its voice from this, so claiming Swedish while rendering English is
	// actively harmful rather than merely untidy.
	Lang      string
	Languages []i18n.Language
	// Nav is where the main navigation sits, already reduced to a value the
	// stylesheet has a rule for. The template writes it into an attribute, so
	// letting an unrecognised string through would leave the page with no
	// layout at all.
	Nav domain.NavPosition
	// BackupEncrypted says whether a backup password is set, which is all the
	// interface needs to know. The password itself is stripped from Settings
	// before it reaches here.
	BackupEncrypted bool
	// WeekendColour is the palette key the day numbers of a Saturday and a
	// Sunday are drawn in, already reduced to a key the stylesheet has a rule
	// for. It is written into an attribute on the document, like the theme and
	// the navigation position, so every grid on every screen picks it up
	// without being passed anything.
	WeekendColour string

	// Deleted is what the acting user may put back, on the recycle bin screen.
	Deleted []service.DeletedRecord
	// Confirm is the second ask, rendered when a destructive request arrives
	// without the script's confirmation.
	Confirm Confirmation
	// Summary is the grouped report, and Groupings are the dimensions offered.
	Summary   service.SummaryReport
	Groupings []service.GroupBy
	// Bulk is the outcome of a change applied to many entries at once.
	Bulk service.BulkResult
	// Absences are the days away shown on the leave screen, and AbsenceKinds
	// the kinds its form offers.
	Absences     []domain.Absence
	AbsenceKinds []domain.AbsenceKind
	// EditingAbsence is the record the form at the top of the leave screen is
	// correcting, if it is correcting one. Nil means the form records a new
	// one, which is what it does nearly all of the time.
	EditingAbsence *domain.Absence
	// InstanceDefaults are the instance's settings before this person's own
	// choices are overlaid, so the preferences screen can say what each
	// "follow the instance" option actually follows.
	InstanceDefaults service.Settings

	// Help is the context-sensitive help for the current screen.
	Help       []helpSection
	HelpScreen string
	HasHelp    bool
	// Guide is the task-oriented user guide: how to perform an action, as
	// opposed to what the screen in front of you is. Empty except on /guide.
	Guide      []guideSection
	GuideTopic string
	// Running is drawn in the header on every screen, so a timer left going is
	// impossible to miss.
	Running     []domain.TimeEntry
	Themes      []string
	Assignments []domain.Assignment
	Recent      []domain.Assignment
	// Routines are the recurring templates due on the day being viewed, and the
	// one being edited on the management screen.
	Routines    []domain.Routine
	RoutinesDue []service.DueRoutine
	EditRoutine *domain.Routine
	Error       string

	// Screen-specific payloads.
	Day   *service.DayView
	Week  *service.WeekView
	Month *service.MonthView
	// SubmitReview is the pre-submission review of a week.
	SubmitReview *service.SubmitReview
	// ExportPreview says what a download of the current selection holds.
	ExportPreview *service.ExportPreview
	// Formats are the export formats on offer, for the download links.
	Formats []export.Format
	// BackupPreview is what one archive on disk holds.
	BackupPreview *service.BackupPreview
	// EntryGroups is the entries listing with a month heading before the first
	// entry of each month, when the listing crosses one.
	EntryGroups []entryGroup
	Entries     []domain.TimeEntry
	Totals      domain.Totals
	Customers   []domain.Customer
	Projects    []domain.Project
	Tags        []domain.Tag
	Entry       *domain.TimeEntry
	Filter      entryFilterForm
	// Zone is the acting user's IANA zone, for templates that render a stored
	// instant as a wall clock time.
	Zone *time.Location
	// Expenses, attachments and the proxy inbox.
	Expenses      []domain.Expense
	ExpenseTotals service.ExpenseTotals
	// NeedsReceipt marks expenses above their customer's evidence threshold with
	// nothing attached. A map so a template can ask about a row without the
	// template calling into the service.
	NeedsReceipt map[int64]bool
	Inbox        *service.Inbox
	Proposed     []domain.TimeEntry
	Attachments  []domain.Attachment
	// AttachmentsByOwner lists the files on each record of a listing, keyed by
	// the owning record's id, for screens that show many records at once.
	AttachmentsByOwner map[int64][]domain.Attachment
	// AttachmentText holds extracted text previews, keyed by attachment id.
	// Only text-shaped attachments appear: an image is fetched by the browser
	// from the preview route rather than carried in the page.
	AttachmentText map[int64]service.TextPreview

	// Dated contract terms: one scope's history, and the revision being edited.
	Terms     *service.TermsView
	EditTerms *domain.ContractTerms

	// Editing the catalogue. Non-nil when an edit form is being rendered.
	EditCustomer   *domain.Customer
	EditProject    *domain.Project
	EditAssignment *domain.Assignment

	// Weekly submit and approve.
	PeriodView *service.PeriodView
	// Reminders are the end-of-day and end-of-week nudges that are true right
	// now. Shown on the day and week screens only, and only when those screens
	// are showing the current day or week: a nudge about today, rendered under
	// last Tuesday, is a puzzle rather than a prompt.
	Reminders []service.Reminder

	// IdleReview is what the application saw nothing during, on entries that
	// have stopped, with the effect of each answer worked out so the buttons can
	// carry the numbers. IdleNotices is the same observation on a timer that is
	// still running, where there is nothing stable to rewrite yet and the
	// interface therefore only says what it saw.
	IdleReview  []service.IdleReport
	IdleNotices []domain.IdleObservation
	// IdleSeconds is the threshold the page watches against, and zero when idle
	// observation is switched off - which is how the script knows not to watch.
	IdleSeconds int64

	// Overtime is where a customer's threshold has been passed without the time
	// being marked as overtime. Prompts, not findings.
	Overtime  []service.OvertimeNotice
	Approvals []domain.TimesheetPeriod
	Approved  []domain.TimesheetPeriod
	MyPeriods []domain.TimesheetPeriod
	// Approval status per person per week, and the span it covers.
	ApprovalReport *service.ApprovalReport
	// Budget consumption and burn per project.
	BudgetReport *service.BudgetReport
	ReportWeeks  int

	// Moving time.
	MoveIDs []string

	// CSV import.
	ImportPreview       *service.ImportPreview
	ImportCreateMissing bool

	// YearOverview is one year read several ways at once.
	YearOverview *service.YearOverview

	// YearEnd is the year-end review, and Archived what an archival just did.
	YearEnd  *service.YearEndReview
	Archived *service.ArchiveResult

	// Colleagues are the people the actor may record time or an expense for.
	// Empty when there is nobody - a one-person instance, or a member on no
	// shared project - and the forms leave the picker out entirely then.
	Colleagues []domain.User

	// The audit trail. Trail is one record's history, shown beside it; Audit
	// is the instance's, which is a screen of its own and administration.
	Trail []service.AuditEvent
	Audit *service.AuditPage

	// Billing. BillingCandidates is what a run would cover if it were made
	// now, and is nil until a customer has been chosen; BillingRuns is what
	// has been billed already, which is the half of the screen worth opening
	// on its own.
	BillingCandidates *service.BillingCandidates
	BillingRuns       []domain.BillingRun
	// Fees are what is charged beyond the hours, shown on the same screen
	// because that is where they are read: raising an invoice means the time
	// and the retainer together.
	Fees []domain.Fee
	// EditingFee is the one the form at the top is correcting, if any.
	EditingFee  *domain.Fee
	BillingFrom string
	BillingTo   string

	// Calendar import. CalendarFile carries the uploaded text back to the
	// commit step so the file does not have to be found twice.
	CalendarPreview *service.CalendarPreview
	CalendarFile    string
	CalendarResult  *service.CalendarImportResult
	// The same screen reading the same file as leave rather than as time. A
	// national holiday calendar is published as an .ics feed by every country
	// that has one, and all-day events are precisely what the time import
	// throws away.
	HolidayPreview *service.HolidayPreview
	HolidayResult  *service.HolidayImportResult
	// CalendarTarget is "absence" when the file is being read as days away,
	// and empty when it is being read as time. It travels with the form so the
	// second step knows what the first one showed.
	CalendarTarget string
	// CalendarKind is the kind of absence chosen for the whole file. A
	// calendar of public holidays is all public holidays; a mixed file is not
	// a thing people have.
	CalendarKind string

	// Backup and restore.
	Backups        []service.BackupFile
	RestoreResult  *service.RestoreResult
	BackupEnabled  bool
	BackupInterval string
	BackupKeep     int

	// Instance settings, and the rounding presets the forms offer.
	Settings service.Settings
	Rounding []struct{ Key, MessageKey string }

	// Server-mode payloads. Nil or empty in local mode.
	Users   []domain.User
	Members []service.Membership
	Login   *loginData
	// CSRFToken is rendered into every form. Empty in local mode, where there is
	// no session to bind it to.
	CSRFToken string
	// ServerMode drives the parts of the chrome that only make sense with
	// accounts: the sign-out control and the Users screen.
	ServerMode bool
	// InboxCount badges the navigation, because a proposal nobody looks at is
	// unbilled work.
	InboxCount int
	// IsClient trims the navigation to the one screen a client has. The data is
	// narrowed whatever this says; hiding a link is courtesy, not enforcement.
	IsClient bool
	// CanManage hides the catalogue's create, edit and archive controls from
	// somebody who may not use them. As IsClient: the service refuses the
	// action whatever this says, and a row of buttons that each answer 403 is
	// how a read-only screen comes to look broken rather than read-only.
	//
	// The favourite control is deliberately not behind it. Marking a favourite
	// is a working preference rather than administration - the service says so
	// and authorises it with a plain view - and it is the one thing on that
	// screen a member is meant to do.
	CanManage bool
	// CanAdminister hides the links to the screens that administer the instance
	// rather than a project: the settings, the backups, the tag vocabulary and
	// the user list. A manager has CanManage and not this one - they administer
	// the customers and projects they are a member of, and the instance is the
	// administrator's - so the two cannot be one flag.
	CanAdminister bool
	// CanBill hides the billing screen from somebody who administers no
	// customer. A member may record time against a customer and may not
	// invoice one, so the link would be a 404 with a label on it.
	CanBill bool
}

// T translates a key in the page's language. Templates call it directly, which
// keeps the language selection entirely out of the templates themselves.
func (d pageData) T(key string, args ...any) string {
	if d.Printer == nil {
		return key
	}
	return d.Printer.T(key, args...)
}

// N translates a countable message, choosing singular or plural.
func (d pageData) N(key string, count int, args ...any) string {
	if d.Printer == nil {
		return key
	}
	return d.Printer.N(key, count, args...)
}

// sameDay reports whether two instants fall on the same calendar day in a zone.
//
// Which zone is the point: "today" is the person's today, and comparing two UTC
// instants would put somebody in Stockholm on the wrong side of midnight for two
// hours every evening.
func sameDay(a, b time.Time, loc *time.Location) bool {
	if loc == nil {
		loc = time.UTC
	}
	return domain.SameDay(a.In(loc), b.In(loc))
}

// printerFor picks the language for a request.
//
// The order is: the user's stored preference, then the browser's Accept-Language
// header, then English. A stored preference wins because it is an explicit
// choice, and a browser configured by an employer should not override what
// someone selected here.
func printerFor(r *http.Request, user domain.User) *i18n.Printer {
	if user.Language != "" && i18n.Supported(user.Language) {
		return i18n.NewPrinter(user.Language)
	}
	return i18n.NewPrinter(i18n.Negotiate(r.Header.Get("Accept-Language")))
}

// availableThemes is the list offered in the theme switcher. It is defined here
// and in the stylesheet's token blocks; a theme missing from either is caught by
// the contrast test described in docs/TEST.md.
var availableThemes = []string{
	defaultTheme, "dark", "gold", "sand", "spring", "autumn", "terminal", "contrast",
}

// defaultTheme is the one declared on :root, and therefore the one in force
// before the switcher has said anything.
const defaultTheme = "light"

// newPageData assembles the fields every screen needs.
func (s *Server) newPageData(r *http.Request, title, active string) (pageData, error) {
	user, _ := auth.UserFrom(r.Context())

	running, err := s.svc.RunningTimers(r.Context())
	if err != nil {
		return pageData{}, err
	}
	// The instance settings drive the chrome - the clock, the date display, the
	// navigation's position - so every page needs them. It is one indexed read
	// of a single row.
	// The instance's settings with this person's own presentation choices
	// overlaid. The service resolves it, because the day pane is built there
	// and the rest of the chrome here, and the two have to agree.
	settings, err := s.svc.SettingsFor(r.Context())
	if err != nil {
		return pageData{}, err
	}

	// The backup password never travels to a template. Whether one is set is
	// all the interface needs, and a struct carrying the secret into the
	// rendering context is one careless {{.Settings.BackupPassword}} away from
	// being on screen (docs/adr/0030-encrypted-backup-archives.md).
	backupEncrypted := settings.BackupPassword != ""
	settings.BackupPassword = ""

	// The printer is built after the settings, because how it writes a clock
	// and a date is one of them. Empty strings and "auto" both leave the
	// language's own conventions in place.
	printer := printerFor(r, user).WithFormats(i18n.Formats{
		Clock: formatOverride(settings.ClockFormat, string(domain.ClockAuto)),
		Date:  formatOverride(settings.DateFormat, string(domain.DateAuto)),
	})

	// The proxy inbox count is shown as a badge on every screen, because a
	// proposal nobody looks at is unbilled work.
	inboxCount := 0
	if count, countErr := s.svc.PendingCount(r.Context()); countErr == nil {
		inboxCount = count
	}

	return pageData{
		Title:      title,
		Active:     active,
		User:       user,
		Now:        s.svc.Now(),
		Running:    running,
		Themes:     availableThemes,
		CSRFToken:  csrfTokenFrom(r),
		ServerMode: s.accounts != nil,
		Printer:    printer,
		Lang:       printer.Code(),
		Languages:  languageOptions(),
		HasHelp:    helpAvailable(active),
		HelpScreen: active,
		Settings:   settings,
		// The threshold travels on every page because a timer runs across
		// screens, and the script that watches for a gap has to know how big a
		// gap is worth reporting. Zero switches the watching off entirely.
		IdleSeconds:     settings.IdleSeconds,
		BackupEncrypted: backupEncrypted,
		Nav:             domain.NavPosition(settings.NavPosition).OrDefault(),
		WeekendColour:   domain.ColourKeyOr(settings.WeekendColour, "red"),
		Rounding:        service.RoundingPresets(),
		InboxCount:      inboxCount,
		IsClient:        user.Role == domain.RoleClient,
		CanManage:       s.svc.MayManageCatalogue(r.Context()),
		CanAdminister:   s.svc.MayAdministerInstance(r.Context()),
		CanBill:         s.svc.MayBillAnything(r.Context()),
		Zone:            userLocation(r),
	}, nil
}

// handleSetLanguage stores the acting user's language.
//
// Like the theme, the browser applies nothing itself: the page reloads in the
// new language, because translating the current DOM in place would need the
// whole catalogue on the client for no benefit.
func (s *Server) handleSetLanguage(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}
	language := r.FormValue("language")

	// An allow-list, because the value ends up in the document's lang attribute.
	if language != "" && !i18n.Supported(language) {
		http.Error(w, "Unknown language.", http.StatusBadRequest)
		return
	}
	if err := s.svc.SetLanguage(r.Context(), language); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleHealth reports that the process is up.
//
// Deliberately thin: an unauthenticated endpoint should not describe the system
// to a stranger. The hardening summary is the one exception, and it is there
// because an operator needs a way to confirm from outside that the sandbox
// engaged - "I configured it" and "it took effect" are different claims. It
// names mechanisms, never paths or versions.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprintf(w, `{"status":"ok","hardening":%q}`+"\n", s.hardening)
}

// sentToTheirOwnListing redirects a client away from a screen about recording or
// reviewing somebody's own time, and reports whether it did.
//
// A client records none: they are looking at work done for them, by other
// people. So the day, the week, the month, the submission review, the copy and
// move forms, the two importers and the routine editor all have nothing to show
// them, and they are sent to the listing that does rather than refused - "/"
// lands on the day screen, and answering a client's front door with 403 is a
// hostile way to say "your page is over there".
//
// One helper rather than the same four lines in each handler, because for a long
// time it was three copies and the other six screens had none. The navigation
// has never offered a client those links, and its comment says why: "offering a
// link whose only outcome is a refusal is a worse answer than not offering it".
// What that comment also says is that presentation is never the enforcement -
// and for these screens it was the only thing there, so typing the URL got a
// live form whose every submission was refused.
//
// Screens that are administrative rather than personal - the approvals queue,
// the backup screen, the user list, the tag editor - refuse outright instead,
// which is the right answer there: those have no client equivalent to be sent
// to.
func (s *Server) sentToTheirOwnListing(w http.ResponseWriter, r *http.Request) bool {
	user, ok := auth.UserFrom(r.Context())
	if !ok || user.Role != domain.RoleClient {
		return false
	}
	http.Redirect(w, r, "/entries", http.StatusSeeOther)
	return true
}

// handleToday renders the day view, defaulting to today.
func (s *Server) handleToday(w http.ResponseWriter, r *http.Request) {
	if s.sentToTheirOwnListing(w, r) {
		return
	}
	date := s.dateParam(r, "date")

	data, err := s.newPageData(r, "Today", "today")
	if err != nil {
		s.fail(w, r, err)
		return
	}

	day, err := s.svc.Day(r.Context(), date)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.Day = &day
	data.Totals = day.Totals

	// Whether this day's week is locked, so the screen can say so rather than
	// offering controls whose only outcome is an error message.
	period, err := s.svc.Period(r.Context(), date)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.PeriodView = &period

	// What to offer as one-click starts: favourites first, then what this person
	// works on most. Capped at ten, because a row of thirty buttons is one
	// nobody clicks.
	if data.Recent, err = s.svc.QuickStart(r.Context(), 10); err != nil {
		s.fail(w, r, err)
		return
	}
	// The recurring templates due today, and whether each already looks done.
	if data.RoutinesDue, err = s.svc.RoutinesDue(r.Context(), date); err != nil {
		s.fail(w, r, err)
		return
	}
	// The nudges, but only when this screen is showing today. A reminder about
	// finishing the day, rendered under a day three weeks ago, is a puzzle.
	if sameDay(date, s.svc.Now(), day.Location) {
		if data.Reminders, err = s.svc.Reminders(r.Context()); err != nil {
			s.fail(w, r, err)
			return
		}
	}

	// What the application saw nothing during: questions about timers that have
	// stopped, notices about ones still going. Both live here rather than in the
	// page shell, so the two queries are on the one screen that acts on them.
	if data.IdleReview, err = s.svc.PendingIdle(r.Context()); err != nil {
		s.fail(w, r, err)
		return
	}
	if data.IdleNotices, err = s.svc.RunningIdle(r.Context()); err != nil {
		s.fail(w, r, err)
		return
	}
	if data.Tags, err = s.svc.Tags(r.Context()); err != nil {
		s.fail(w, r, err)
		return
	}
	if data.Assignments, err = s.svc.Assignments(r.Context(), 0, false); err != nil {
		s.fail(w, r, err)
		return
	}
	// Who this person may record time for. Best-effort: a picker that could
	// not be built is a reason to show the form without it rather than to
	// refuse the screen.
	data.Colleagues, _ = s.svc.Colleagues(r.Context())

	s.render(w, r, "page_today.html", data)
}

// handleMonth renders the month overview.
//
// The month is taken from a ?month=YYYY-MM parameter when there is one, because
// that is what an <input type="month"> submits, and from ?date= otherwise so
// that a link from the day or week screen can carry the date it was on.
func (s *Server) handleMonth(w http.ResponseWriter, r *http.Request) {
	if s.sentToTheirOwnListing(w, r) {
		return
	}

	data, err := s.newPageData(r, "", "month")
	if err != nil {
		s.fail(w, r, err)
		return
	}

	month, err := s.svc.Month(r.Context(), s.monthParam(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.Month = &month
	data.Totals = month.Totals
	data.Title = data.Printer.FormatMonth(month.Start)

	s.render(w, r, "page_month.html", data)
}

// monthParam reads the month being asked for.
//
// Any day inside the month identifies it, so a ?date= from a link on the day
// screen works as well as the ?month=YYYY-MM a month input submits. Anything
// unparseable falls back to the current month rather than erroring: a stale
// bookmark should land somewhere useful.
func (s *Server) monthParam(r *http.Request) time.Time {
	loc := userLocation(r)
	if raw := r.URL.Query().Get("month"); raw != "" {
		if parsed, err := time.ParseInLocation("2006-01", raw, loc); err == nil {
			return parsed
		}
	}
	return s.dateParam(r, "date")
}

// handleWeek renders the weekly grid.
func (s *Server) handleWeek(w http.ResponseWriter, r *http.Request) {
	if s.sentToTheirOwnListing(w, r) {
		return
	}
	date := s.dateParam(r, "date")

	data, err := s.newPageData(r, "Week", "week")
	if err != nil {
		s.fail(w, r, err)
		return
	}

	week, err := s.svc.Week(r.Context(), date)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.Week = &week
	data.Totals = week.Totals

	// As on the day screen: only for the week somebody is actually in.
	if !s.svc.Now().Before(week.Start) && s.svc.Now().Before(week.End) {
		if data.Reminders, err = s.svc.Reminders(r.Context()); err != nil {
			s.fail(w, r, err)
			return
		}
	}

	// The week view is where submitting belongs: it is the screen showing
	// exactly what would be submitted.
	period, err := s.svc.Period(r.Context(), date)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.PeriodView = &period

	// Where a customer's overtime threshold has been passed without any of the
	// time being marked as such. A prompt, never a reclassification - the week
	// view is where somebody reviews their hours before submitting, which is
	// the moment this is worth raising.
	if data.Overtime, err = s.svc.OvertimeNotices(r.Context(), date); err != nil {
		s.fail(w, r, err)
		return
	}

	if data.Assignments, err = s.svc.Assignments(r.Context(), 0, false); err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "page_week.html", data)
}

// entryFilterForm is the Entries screen's filter, kept as a struct so the form
// can be re-rendered with the user's selections intact.
type entryFilterForm struct {
	From         string
	To           string
	CustomerID   int64
	ProjectID    int64
	AssignmentID int64
	// The names behind those ids, filled in by nameTheScope where the filter
	// narrows to one. They reach the export's title and its filename, so a
	// folder of downloads says which customer each one is about.
	CustomerName   string
	ProjectName    string
	AssignmentName string
	// Order is the direction this export's days run in, carried on the form so
	// that the preview, the view links and the download links all agree.
	Order export.Order
	// Header is the client information the document is addressed with, filled
	// in by nameTheScope from the filter's customer and overridable per
	// export.
	Header export.Header
	// StoredHeader is what the customer's own record says, before this
	// export's overrides were applied. Kept so a link carries only what was
	// genuinely overridden rather than the whole letterhead.
	StoredHeader export.Header
	BillableOnly bool
	// Tags and Query drive the search box; UseRegexp switches it from substring
	// to regular expression. Kind narrows to work, overtime or travel.
	Tags      string
	Query     string
	UseRegexp bool
	Kind      string
	// WithExpenses narrows to time recorded on the same project and day as an
	// expense.
	WithExpenses bool
	// Page is 1-based, and Total is how many entries the filter matches across
	// every page. Both drive the pager; neither reaches an export.
	Page  int
	Total int
	// SearchMode is which mechanism answered, so the screen can say. A search
	// that quietly used a different one from the one asked for produces results
	// nobody can explain.
	SearchMode string
}

// handleEntries renders the filterable entry list, which is also what every
// export is generated from.
func (s *Server) handleEntries(w http.ResponseWriter, r *http.Request) {
	data, err := s.newPageData(r, "Entries", "entries")
	if err != nil {
		s.fail(w, r, err)
		return
	}

	filter, form := s.entryFilter(r)
	data.Filter = form

	page, err := s.svc.SearchEntriesPage(r.Context(), filter)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.Entries = page.Entries
	form.SearchMode = string(page.Mode)
	form.Total = page.Total
	data.Filter = form

	// The totals above the table are the page's, and the table says as much.
	// Totalling the whole filter here would put a figure on screen that no
	// visible row adds up to, which on a timesheet is worse than no figure.
	data.Totals = s.svc.Totals(data.Entries)

	// A heading at each month boundary, for a listing that crosses one. The
	// grouping is computed here rather than in the template: deciding where a
	// month changes is arithmetic over time zones, and the template cannot be
	// tested.
	data.EntryGroups = groupByMonth(data.Entries, data.Printer, data.Zone)

	// The tags that exist, for the filter's suggestions.
	if data.Tags, err = s.svc.Tags(r.Context()); err != nil {
		s.fail(w, r, err)
		return
	}

	if data.Customers, err = s.svc.Customers(r.Context(), false); err != nil {
		s.fail(w, r, err)
		return
	}
	if data.Projects, err = s.svc.Projects(r.Context(), 0, false); err != nil {
		s.fail(w, r, err)
		return
	}
	if data.Assignments, err = s.svc.Assignments(r.Context(), 0, false); err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "page_entries.html", data)
}

// entryFilter reads the filter from the query string.
//
// It defaults to the last 30 days rather than to everything: an unbounded query
// on a multi-year database is slow and is almost never what someone wanted.
func (s *Server) entryFilter(r *http.Request) (service.EntryFilter, entryFilterForm) {
	now := s.svc.Now()
	form := entryFilterForm{
		From: r.URL.Query().Get("from"),
		To:   r.URL.Query().Get("to"),
		// Read here rather than only in exportMeta, so the preview screen and
		// the links it renders carry the same direction as the download.
		Order: s.exportOrder(r),
	}

	// "all=1" is what the search box in the top bar sends: search everything,
	// rather than the last thirty days this screen otherwise defaults to.
	//
	// It matters because the default is invisible. A search from the header for
	// something recorded in March would come back empty in May, with nothing on
	// the screen to say that a date range had quietly excluded it - which is
	// precisely the failure ADR-0029 exists to prevent at the other end, where
	// a query too short for the index says so rather than returning nothing.
	//
	// The resolved dates are written back into the form, so the range boxes on
	// the screen show the search that actually ran and can be narrowed from
	// there.
	searchEverything := r.URL.Query().Get("all") == "1"

	from, err := time.Parse("2006-01-02", form.From)
	if err != nil {
		if searchEverything {
			// Before any plausible timesheet, and a date SQLite compares as a
			// string exactly like any other.
			from = time.Date(1970, time.January, 1, 0, 0, 0, 0, time.UTC)
		} else {
			from = now.AddDate(0, 0, -30)
		}
		form.From = from.Format("2006-01-02")
	}
	to, err := time.Parse("2006-01-02", form.To)
	if err != nil {
		to = now
		form.To = to.Format("2006-01-02")
	}

	form.CustomerID = int64Param(r.URL.Query().Get("customer"))
	form.ProjectID = int64Param(r.URL.Query().Get("project"))
	form.AssignmentID = int64Param(r.URL.Query().Get("assignment"))
	form.BillableOnly = r.URL.Query().Get("billable") == "1"
	form.Tags = r.URL.Query().Get("tags")
	form.Query = r.URL.Query().Get("q")
	form.UseRegexp = r.URL.Query().Get("regexp") == "1"
	form.Kind = r.URL.Query().Get("kind")
	form.WithExpenses = r.URL.Query().Get("expenses") == "1"

	// A page below one is a typed or truncated URL rather than a request for
	// anything in particular, so it means the first page. There is no upper
	// clamp here because the total is not known yet; the screen handles a page
	// past the end by saying so.
	form.Page = int(int64Param(r.URL.Query().Get("page")))
	if form.Page < 1 {
		form.Page = 1
	}

	var kinds []domain.EntryKind
	if kind := domain.EntryKind(form.Kind); kind.Valid() {
		kinds = []domain.EntryKind{kind}
	}

	return service.EntryFilter{
		// The end of the range is exclusive, so "to" is inclusive of that whole
		// day - which is what a user typing a date means.
		From:         time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC),
		To:           time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1),
		CustomerID:   form.CustomerID,
		ProjectID:    form.ProjectID,
		AssignmentID: form.AssignmentID,
		BillableOnly: form.BillableOnly,
		Tags:         domain.ParseTagList(form.Tags),
		Query:        form.Query,
		UseRegexp:    form.UseRegexp,
		Kinds:        kinds,
		WithExpenses: form.WithExpenses,
		Limit:        EntriesPerPage,
		Offset:       (form.Page - 1) * EntriesPerPage,
	}, form
}

// handleStartTimer starts a timer. It does not stop any other: several may run at
// once (docs/adr/0004-concurrent-timers.md).
func (s *Server) handleStartTimer(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}
	assignmentID := int64Param(r.FormValue("assignment_id"))
	if assignmentID == 0 {
		http.Error(w, "Choose an assignment to start a timer on.", http.StatusBadRequest)
		return
	}

	if _, err := s.svc.StartTimer(r.Context(), assignmentID, r.FormValue("note")); err != nil {
		s.fail(w, r, err)
		return
	}
	s.refreshOrRedirect(w, r)
}

// handleStopTimer stops one timer. Stopping is idempotent, so a double-click or
// two open tabs cannot produce a doubled duration.
func (s *Server) handleStopTimer(w http.ResponseWriter, r *http.Request) {
	id := int64Param(r.PathValue("id"))
	if _, err := s.svc.StopTimer(r.Context(), id); err != nil {
		s.fail(w, r, err)
		return
	}
	s.refreshOrRedirect(w, r)
}

// handleStopAllTimers stops everything running, for the end of the day.
func (s *Server) handleStopAllTimers(w http.ResponseWriter, r *http.Request) {
	if _, err := s.svc.StopAllTimers(r.Context()); err != nil {
		s.fail(w, r, err)
		return
	}
	s.refreshOrRedirect(w, r)
}

// handleCreateEntry records time that has already happened.
func (s *Server) handleCreateEntry(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}

	input, err := s.entryInputFromForm(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if _, err := s.svc.CreateEntry(r.Context(), input); err != nil {
		s.fail(w, r, err)
		return
	}
	s.refreshOrRedirect(w, r)
}

// handleQuickAdd parses a single line into an entry.
//
// An ambiguous line is not guessed at: the user is told what could not be
// resolved, because a wrong guess that silently becomes billable time is worse
// than a second click.
func (s *Server) handleQuickAdd(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}

	_, parsed, err := s.svc.QuickAdd(r.Context(), r.FormValue("text"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if parsed.Ambiguous {
		http.Error(w, "Could not read that: "+parsed.Reason, http.StatusBadRequest)
		return
	}
	s.refreshOrRedirect(w, r)
}

// handleEditEntryForm renders the screen for correcting one entry.
//
// A whole screen rather than an inline field, because the mistake this exists to
// fix - eight minutes typed where eight hours were meant - is only obvious when
// the duration is shown next to the day, the start time and the assignment. An
// inline cell shows the wrong number in the same shape as the right one.
func (s *Server) handleEditEntryForm(w http.ResponseWriter, r *http.Request) {
	// EntryForEdit rather than Entry: the form submits a change, so opening it
	// asks whether this actor may make one. See the note there.
	entry, err := s.svc.EntryForEdit(r.Context(), int64Param(r.PathValue("id")))
	if err != nil {
		s.fail(w, r, err)
		return
	}

	data, err := s.newPageData(r, "", "today")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.Title = data.Printer.T("entry.edit.title")
	data.Entry = &entry
	if data.Tags, err = s.svc.Tags(r.Context()); err != nil {
		s.fail(w, r, err)
		return
	}
	if data.Assignments, err = s.svc.Assignments(r.Context(), 0, false); err != nil {
		s.fail(w, r, err)
		return
	}
	// The week's state is shown on the form, so somebody who cannot save an
	// edit learns that before typing it rather than after.
	if period, periodErr := s.svc.Period(r.Context(), entry.StartedAt); periodErr == nil {
		data.PeriodView = &period
	}
	if data.Attachments, err = s.svc.Attachments(r.Context(),
		domain.AttachmentOwnerTimeEntry, entry.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	data.AttachmentText = s.svc.TextPreviews(r.Context(), data.Attachments)
	// What has happened to this entry. The trail has recorded every change
	// since the first migration and nothing has ever shown one: "who shortened
	// this by an hour, and when" is the question a corrected timesheet raises,
	// and it was answerable only by reading syslog - or, in local mode, not at
	// all. Best-effort, because a history that cannot be read is a reason to
	// show the form without it rather than to refuse the correction.
	if trail, trailErr := s.svc.AuditTrail(r.Context(), "time_entry", entry.ID); trailErr == nil {
		data.Trail = trail
	}
	s.render(w, r, "page_entry_edit.html", data)
}

// handleUpdateEntry saves an edit.
//
// The redirect goes to the day the entry now belongs to rather than back to
// wherever the form was opened from: an edit that moves an entry to another day
// would otherwise appear to have deleted it.
func (s *Server) handleUpdateEntry(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}
	input, err := s.entryInputFromForm(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	updated, err := s.svc.UpdateEntry(r.Context(), int64Param(r.PathValue("id")), input)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	target := "/today?date=" + updated.StartedAt.In(userLocation(r)).Format("2006-01-02")
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// handleDeleteEntry removes an entry. The prior state survives in the audit
// trail, so the deletion is still explicable afterwards.
func (s *Server) handleDeleteEntry(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}

	id := int64Param(r.PathValue("id"))

	// The entry is named in the question, read before it is gone. "Delete this
	// entry?" is a question nobody can answer from a page that does not say
	// which entry; without JavaScript this page is the only ask there is.
	entry, entryErr := s.svc.Entry(r.Context(), id)
	describe := func(p *i18n.Printer) string {
		if entryErr != nil {
			return ""
		}
		what := entry.AssignmentName + " · " + p.FormatDateLong(entry.StartedAt) +
			" · " + p.FormatDuration(entry.DurationSeconds)
		if entry.Note != "" {
			what += " · " + entry.Note
		}
		return what
	}
	if s.needsConfirming(w, r, describe, "/entries") {
		return
	}

	if err := s.svc.DeleteEntry(r.Context(), id); err != nil {
		s.fail(w, r, err)
		return
	}
	s.refreshOrRedirect(w, r)
}

// entryInputFromForm decodes the manual entry form.
//
// It accepts either a duration or an explicit end time, because both are natural:
// "2h on the migration" and "09:00 to 10:30" are the same statement made two ways.
func (s *Server) entryInputFromForm(r *http.Request) (service.EntryInput, error) {
	loc := userLocation(r)

	kind := domain.EntryKind(r.FormValue("kind"))
	if kind != "" && !kind.Valid() {
		return service.EntryInput{}, domainValidation("unknown kind of time: " + r.FormValue("kind"))
	}

	input := service.EntryInput{
		AssignmentID: int64Param(r.FormValue("assignment_id")),
		Note:         r.FormValue("note"),
		Billable:     r.FormValue("billable") != "",
		// Whether the person said anything about it. The add form is drawn
		// before an assignment is chosen, so its checkbox is a guess until the
		// person touches it; the correction form sends nothing here and keeps
		// stating a value, as editing an entry should.
		BillableFromAssignment: r.FormValue("billable_source") == "assignment",
		Kind:                   kind,
		Tags:                   domain.ParseTagList(r.FormValue("tags")),
		OnBehalfOf:             int64Param(r.FormValue("on_behalf_of")),
	}

	// The date and start time are entered in the user's local zone; they become
	// an absolute instant here and are stored as UTC.
	date := r.FormValue("date")
	startTime := r.FormValue("start")
	if date == "" {
		date = s.svc.Now().In(loc).Format("2006-01-02")
	}
	if startTime == "" {
		startTime = "09:00"
	}
	started, err := time.ParseInLocation("2006-01-02 15:04", date+" "+startTime, loc)
	if err != nil {
		return service.EntryInput{}, domainValidation("could not read the date and time: " + err.Error())
	}
	input.StartedAt = started

	if endTime := r.FormValue("end"); endTime != "" {
		ended, err := time.ParseInLocation("2006-01-02 15:04", date+" "+endTime, loc)
		if err != nil {
			return service.EntryInput{}, domainValidation("could not read the end time: " + err.Error())
		}
		// An end before the start means the work ran past midnight.
		if !ended.After(started) {
			ended = ended.AddDate(0, 0, 1)
		}
		input.EndedAt = &ended
		return input, nil
	}

	if durationText := r.FormValue("duration"); durationText != "" {
		seconds, err := domain.ParseDuration(durationText)
		if err != nil {
			return service.EntryInput{}, domainValidation(
				"could not read the duration " + strconv.Quote(durationText) +
					": try 1.5, 1h30 or 90m")
		}
		input.DurationSeconds = seconds
	}
	return input, nil
}

// domainValidation wraps a message so the error mapping renders it as a 400 with
// the text shown to the user.
func domainValidation(message string) error {
	return validationError{message: message}
}

type validationError struct{ message string }

func (e validationError) Error() string { return e.message }

// Is makes errors.Is(err, service.ErrValidation) true for these, so they map onto
// a 400 alongside the domain's own validation failures.
func (e validationError) Is(target error) bool { return target == service.ErrValidation }

// refreshOrRedirect answers a mutation.
//
// For an HTMX request it asks the client to refresh the affected regions, so the
// page updates in place. For a plain form post - which is what happens with
// JavaScript disabled - it redirects back, giving the ordinary post/redirect/get
// behaviour that keeps a reload from repeating the action.
func (s *Server) refreshOrRedirect(w http.ResponseWriter, r *http.Request) {
	if isHTMX(r) {
		// HX-Refresh re-renders the current screen. It is one round trip more
		// than a targeted swap, and it is used here because every mutation
		// affects several regions at once (the timer header, the day list and
		// both totals); a partial update that missed one would show stale
		// numbers, which is worse than a redraw.
		w.Header().Set("HX-Refresh", "true")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	target := r.Header.Get("Referer")
	if target == "" {
		target = "/today"
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// userLocation resolves the acting user's IANA zone.
//
// Dates on screen and dates in forms are both local ones; getting this wrong
// puts an entry on the wrong calendar day, which is the kind of error nobody
// spots until an invoice is queried. One function so there is one answer.
func userLocation(r *http.Request) *time.Location {
	user, _ := auth.UserFrom(r.Context())
	if user.TimeZone == "" {
		return time.UTC
	}
	parsed, err := time.LoadLocation(user.TimeZone)
	if err != nil {
		return time.UTC
	}
	return parsed
}

// dateParam reads a ?date=YYYY-MM-DD parameter, defaulting to today in the user's
// zone.
func (s *Server) dateParam(r *http.Request, name string) time.Time {
	loc := userLocation(r)
	if raw := r.URL.Query().Get(name); raw != "" {
		if parsed, err := time.ParseInLocation("2006-01-02", raw, loc); err == nil {
			return parsed
		}
	}
	return s.svc.Now().In(loc)
}

// int64Param parses an identifier from a form field or path segment, returning 0
// for anything unparseable. Handlers treat 0 as "not supplied"; the service layer
// then fails to find it, which is the correct answer either way.
func int64Param(raw string) int64 {
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0
	}
	return value
}

// timeParseIn reads a YYYY-MM-DD date in a location.
func timeParseIn(raw string, loc *time.Location) (time.Time, error) {
	return time.ParseInLocation("2006-01-02", raw, loc)
}

// handleMoveEntryBlock adjusts one entry's start and length.
//
// The endpoint the timeline's drag and resize post to, and also what its
// keyboard controls use. It takes a start time and a length rather than a
// pixel offset: the browser converts, so the server never has to know how tall
// an hour is on somebody's screen, and the same request can be made by a form.
func (s *Server) handleMoveEntryBlock(w http.ResponseWriter, r *http.Request) {
	if err := parseForm(r); err != nil {
		s.fail(w, r, err)
		return
	}

	entry, err := s.svc.Entry(r.Context(), int64Param(r.PathValue("id")))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	loc := userLocation(r)

	// The day comes from the entry unless the drag moved it to another one.
	day := entry.StartedAt.In(loc).Format("2006-01-02")
	if raw := r.FormValue("date"); raw != "" {
		day = raw
	}
	started, err := time.ParseInLocation("2006-01-02 15:04", day+" "+r.FormValue("start"), loc)
	if err != nil {
		s.fail(w, r, domainValidation("could not read the new start time: "+err.Error()))
		return
	}

	seconds := entry.DurationSeconds
	if raw := r.FormValue("duration"); raw != "" {
		if seconds, err = domain.ParseDuration(raw); err != nil {
			s.fail(w, r, domainValidation("could not read the new length: "+err.Error()))
			return
		}
	}

	// Everything else about the entry is left alone. A drag moves time; it does
	// not silently change what the time was for, and reusing the full edit
	// input here would let a stale form field do exactly that.
	_, err = s.svc.UpdateEntry(r.Context(), entry.ID, service.EntryInput{
		AssignmentID:    entry.AssignmentID,
		StartedAt:       started,
		DurationSeconds: seconds,
		Note:            entry.Note,
		Billable:        entry.Billable,
		Kind:            entry.KindOrDefault(),
		Tags:            entry.Tags,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.refreshOrRedirect(w, r)
}

// formatOverride turns a stored presentation setting into what the printer
// wants, which is an override or nothing at all.
//
// "auto" is the setting's way of saying "follow the language", and the printer
// spells the same thing as an empty string. Translating here rather than
// teaching the i18n package about the word keeps that package a leaf with no
// opinion about where its inputs came from.
func formatOverride(value, auto string) string {
	if value == auto {
		return ""
	}
	return value
}
