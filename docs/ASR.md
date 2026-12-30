# Architecturally Significant Requirements (ASR)

An ASR is a requirement that **changes the structure of the system** if it changes.
Ordinary features are tracked in [MVP_PLAN.md](MVP_PLAN.md); only requirements that
constrain the architecture live here.

Each ASR has:

| Field | Meaning |
|---|---|
| **ID** | Stable identifier, never reused. |
| **Quality attribute** | The ISO/IEC 25010-style category it belongs to. |
| **Requirement** | What must be true. |
| **Fit criterion** | An objective, testable statement. If you cannot test it, it is not a fit criterion. |
| **Rationale** | Why this matters enough to constrain the architecture. |
| **Addressed by** | The ADRs that realise it. |
| **Status** | `proposed` / `accepted` / `retired`. |

Status legend: **A** = accepted, **P** = proposed, **R** = retired.

## Register

| ID | Quality attribute | Requirement | Status |
|---|---|---|---|
| [ASR-001](#asr-001) | Usability / Suitability | Parallel tracking of multiple assignments | A |
| [ASR-002](#asr-002) | Portability | Runs on macOS, Linux and Windows | A |
| [ASR-003](#asr-003) | Deployability | Single self-contained binary, no runtime deps | A |
| [ASR-004](#asr-004) | Flexibility | One codebase serves local single-user and shared server use | A |
| [ASR-005](#asr-005) | Security | Authentication and authorisation in server mode | A |
| [ASR-006](#asr-006) | Auditability | Every mutating action is attributable and logged | A |
| [ASR-007](#asr-007) | Interoperability | Exports to PDF, CSV, XLSX, DOCX and JSON | A |
| [ASR-008](#asr-008) | Integrity | Time attributed to a person is always attributable to its author | A |
| [ASR-009](#asr-009) | Accessibility | Multiple themes incl. a high-contrast theme | A |
| [ASR-010](#asr-010) | Durability | User data survives upgrades and is recoverable | A |
| [ASR-011](#asr-011) | Maintainability | Code is readable by a human unfamiliar with it | A |
| [ASR-012](#asr-012) | Performance | Interactive operations feel instantaneous | A |
| [ASR-013](#asr-013) | Suitability | Rich capture: paste, attachments, expenses | A |
| [ASR-014](#asr-014) | Correctness | Money and duration arithmetic is exact | A |
| [ASR-015](#asr-015) | Security / Least privilege | The process runs with the least privilege each platform allows | A |
| [ASR-016](#asr-016) | Internationalisation | The interface is fully localisable, not merely translated | A |
| [ASR-017](#asr-017) | Learnability | Deliberate but surprising behaviour is explained in context | A |
| [ASR-018](#asr-018) | Recoverability | A user can take and restore their own backups, whole or partial | A |
| [ASR-019](#asr-019) | Interoperability | Existing hours can be brought in from a spreadsheet | A |
| [ASR-020](#asr-020) | Integrity | A submitted week is locked, and correcting one is deliberate | A |
| [ASR-021](#asr-021) | Suitability / Integrity | Work is priced by the terms in force on the day it happened | A |
| [ASR-022](#asr-022) | Learnability | Somebody who knows what they want to do can find out where to do it | A |
| [ASR-023](#asr-023) | Suitability | Time that recurs is recorded in one action, and never invented | A |
| [ASR-024](#asr-024) | Interoperability | Hours can be brought in from a calendar without importing what is not work | A |
| [ASR-025](#asr-025) | Suitability | Search finds a fragment anywhere, and never answers a valid query with silence | A |
| [ASR-026](#asr-026) | Integrity | Time is never removed from a timesheet without a person saying so | A |
| [ASR-027](#asr-027) | Suitability | The application says what needs attention, without sending anything | A |
| [ASR-028](#asr-028) | Suitability | An engagement's budget can be seen being consumed, before it runs out | A |

---

### ASR-001
**Parallel tracking of multiple assignments.**

*Quality attribute:* Usability / Functional suitability

*Requirement:* A user must be able to record time against several assignments that
overlap in wall-clock time. On a typical day, work is split across ~5 assignments,
and some of that work genuinely happens concurrently (a build runs while a meeting
is in progress).

*Fit criterion:* Two or more timers can run simultaneously; the system stores and
reports overlapping intervals without data loss, and surfaces the overlap to the
user as information rather than as an error.

*Rationale:* This is the core differentiator from a naive "one clock" tracker. It
rules out any data model that assumes a single active entry per user, and it forces
reports to distinguish *elapsed* time from *summed* time.

*Addressed by:* [ADR-0004](adr/0004-concurrent-timers.md)

---

### ASR-002
**Runs on macOS, Linux and Windows.**

*Quality attribute:* Portability

*Requirement:* The application must build and run on all three desktop platforms on
both amd64 and arm64.

*Fit criterion:* `make build-all` cross-compiles from a single host without a C
toolchain, and the produced binaries start and serve the UI on a clean machine of
each target OS.

*Rationale:* Forbids cgo, which in turn rules out the most common SQLite driver and
any dependency on platform-specific system libraries. This single requirement drives
the choice of database driver, PDF generator and DOCX writer.

*Addressed by:* [ADR-0003](adr/0003-pure-go-sqlite.md), [ADR-0007](adr/0007-pure-go-document-generation.md)

---

### ASR-003
**Single self-contained binary, no runtime dependencies.**

*Quality attribute:* Deployability / Installability

*Requirement:* Running the application must not require installing a runtime, a
database server, a web server, or any Node.js toolchain.

*Fit criterion:* Copying `bin/timetracker` onto a machine with no development tools
and running it yields a working application. `ldd`-equivalent inspection shows no
non-system dynamic dependencies. No file outside the binary is required to serve the
UI, except the user's own data directory.

*Rationale:* The primary user is a consultant who wants to double-click a file, not
operate infrastructure. This forbids a separate frontend build artefact and forces
templates, CSS, JS and migrations to be embedded via `embed.FS`.

*Addressed by:* [ADR-0002](adr/0002-server-rendered-htmx.md), [ADR-0003](adr/0003-pure-go-sqlite.md),
[ADR-0032](adr/0032-measured-before-tuned.md), [ADR-0009](adr/0009-embedded-assets-and-migrations.md)

---

### ASR-004
**One codebase serves local single-user and shared server use.**

*Quality attribute:* Flexibility / Modifiability

*Requirement:* The same program must run as a private, no-login application on a
laptop and as an authenticated multi-user service on a server.

*Fit criterion:* A single binary invoked as `timetracker` (local) and
`timetracker --mode=server` (shared) exposes the same feature set, differing only in
the identity, authorisation and logging layers. No feature may be implemented twice.

*Rationale:* Two binaries would drift. This forces identity to be an injected
concern rather than something handlers assume, and it means every handler must ask
an authorisation layer rather than checking a global flag.

*Addressed by:* [ADR-0001](adr/0001-single-binary-two-modes.md), [ADR-0006](adr/0006-authentication-model.md)

---

### ASR-005
**Authentication and authorisation in server mode.**

*Quality attribute:* Security

*Requirement:* In server mode, no data is readable or writable without an
authenticated identity, and every access is checked against a role and a project
membership.

*Fit criterion:* An unauthenticated request to any route other than the login,
static-asset and health endpoints receives a redirect or 401, never data. A user
with the `member` role cannot read another user's time entries or any customer they
are not a member of; this is asserted by automated tests.

*Rationale:* Timesheets contain commercially sensitive data (who works on what, at
what rate, for whom). Adding authorisation late is how systems end up with checks in
the UI but not in the handlers.

*Addressed by:* [ADR-0006](adr/0006-authentication-model.md), [ADR-0008](adr/0008-rbac-model.md)

---

### ASR-006
**Every mutating action is attributable and logged.**

*Quality attribute:* Auditability / Non-repudiation

*Requirement:* Every create, update, delete, approval and export must record who did
it, when, to what, and from where. In server mode these events must also reach
rsyslog.

*Fit criterion:* For any row in the database, the audit log can answer "who last
changed this and when". Server-mode events appear in the configured syslog facility
in RFC 5424 format within one second of the action. Audit records are append-only:
there is no code path that updates or deletes them.

*Rationale:* Billable hours are the basis of invoices. When a client disputes an
invoice, the answer has to be evidence, not recollection. This forces a write path
that goes through a single auditable service layer rather than ad-hoc SQL in
handlers.

*Addressed by:* [ADR-0010](adr/0010-audit-log-and-rsyslog.md)

---

### ASR-007
**Exports to PDF, DOCX, Markdown, XLSX, CSV and JSON.**

*Quality attribute:* Interoperability

*Requirement:* Any report must be exportable in all six formats without external
tooling, and each must be reachable from the screen it is generated from.

*Fit criterion:* Each format is produced by pure Go code with no subprocess and no
headless browser. Generated files open without warnings in Excel/LibreOffice Calc
(CSV and XLSX), Word/LibreOffice Writer (DOCX) and a standards-compliant PDF viewer.
A workbook must carry its figures as figures - a date as a date serial, a duration
as a number, money as a number of units - because a spreadsheet whose columns are
text is a CSV with extra steps. JSON
validates against a documented schema. Markdown renders as a table and remains
aligned as plain source. The offered list and the writer dispatch come from one
slice, and a test walks it: a format that can be clicked and not produced is the
failure this criterion exists to catch, and it happened.

*Rationale:* Invoicing and client reporting is the point of the exercise. Requiring
LaTeX, wkhtmltopdf or headless Chrome would violate ASR-003.

*Addressed by:* [ADR-0007](adr/0007-pure-go-document-generation.md)

---

### ASR-008
**Time attributed to a person is always attributable to its author.**

> **Changed on 2026-12-30.** This requirement used to read *"Time attributed to
> a person requires that person's consent"*, and the consent was structural: a
> proxy entry stayed `pending` until the subject accepted it. That is no longer
> true. The requirement has been weakened deliberately, by a decision recorded
> in [ADR-0041](adr/0041-time-recorded-for-a-colleague-counts-at-once.md),
> which also states the labour-law exposure now accepted. The wording here is
> changed rather than left asserting something the application does not do.

*Quality attribute:* Integrity / Compliance

*Requirement:* A user may record time on behalf of a colleague they share a
project with. Such an entry counts immediately, and must permanently record both
whose time it is and who wrote it down — on the entry, in the audit trail, and
on every screen that shows it.

*Fit criterion:* An entry recorded for a colleague is stored with `entered_by`
distinct from `user_id`, both persisted and never collapsed; its audit row names
both; the entry screen shows the author; and the subject can correct or delete
it as their own. The picker offers only people the actor shares a project with,
and the authoriser refuses the rest. An expense recorded for a colleague is
*not* covered by this: it stays `pending` until they accept it, because a claim
for money owed to somebody is a different act from a record of work they did.

*Rationale:* Recording hours in someone else's name without their agreement
remains a labour-law and trust problem in some jurisdictions, and the cost of
dropping consent is accepted knowingly rather than overlooked — see ADR-0041's
consequences. What is kept is the half that makes it answerable: no hour can
appear in somebody's week without the application being able to say who put it
there.

*Addressed by:* [ADR-0041](adr/0041-time-recorded-for-a-colleague-counts-at-once.md),
superseding [ADR-0005](adr/0005-proxy-time-entry.md)

---

### ASR-009
**Multiple themes including a high-contrast theme.**

*Quality attribute:* Accessibility / Usability

*Requirement:* Light, dark, gold, sand, spring, autumn and high-contrast themes are
selectable, and the choice persists.

*Fit criterion:* Switching theme changes no HTML, only a `data-theme` attribute;
every theme is defined purely by CSS custom properties. The high-contrast theme meets
WCAG 2.1 AA contrast ratios (4.5:1 for body text, 3:1 for large text and UI borders),
verified by the contrast test in TEST.md.

*Rationale:* A theme system implemented with per-theme markup or per-theme
stylesheets becomes unmaintainable at eight themes. Requiring a single token set
constrains the CSS architecture from day one.

*Addressed by:* [ADR-0011](adr/0011-theming-via-css-custom-properties.md)

---

### ASR-010
**User data survives upgrades and is recoverable.**

*Quality attribute:* Durability / Recoverability

*Requirement:* Upgrading the binary must never lose or corrupt data, and a user must
be able to take a backup and restore it.

*Fit criterion:* Migrations are versioned, forward-only, applied automatically in a
transaction at startup, and recorded in a `schema_migrations` table. A binary refuses
to start against a database newer than it understands. Backup produces a single
consistent archive - the data *and* the attachment bytes, in one zip, optionally
AES-encrypted - that restores into a clean install, receipts included.

*Rationale:* This is the user's timesheet: losing it means losing invoiceable money.

*Addressed by:* [ADR-0009](adr/0009-embedded-assets-and-migrations.md)

---

### ASR-011
**Code is readable by a human unfamiliar with it.**

*Quality attribute:* Maintainability

*Requirement:* The source must be commented and structured so a competent Go
developer can understand *why* code exists, not just what it does.

*Fit criterion:* Every exported symbol has a doc comment. Every package has a
package comment stating its responsibility and its boundaries. Non-obvious decisions
carry an inline comment referencing the ADR that explains them. `go vet` and
`gofmt -l` are clean.

*Rationale:* An explicit project goal. It also constrains design: clever code that
needs a paragraph to explain is a signal to choose the duller alternative.

*Addressed by:* [ADR-0012](adr/0012-layered-package-structure.md)

---

### ASR-012
**Interactive operations feel instantaneous.**

*Quality attribute:* Performance efficiency

*Requirement:* Starting/stopping a timer and navigating the timesheet must not feel
laggy, on a laptop, for a realistic multi-year dataset.

*Fit criterion:* With 100,000 time entries, server response time for the day view,
week view and timer start/stop is under 100 ms at the 95th percentile on commodity
hardware. Report generation over a one-year range completes in under 2 s.

*Rationale:* Sets the bar for indexing strategy and rules out loading whole tables
into memory. It also validates the server-rendered choice: a page render must be
cheap enough to be the response to a button press.

*Addressed by:* [ADR-0002](adr/0002-server-rendered-htmx.md), [ADR-0003](adr/0003-pure-go-sqlite.md), [ADR-0032](adr/0032-measured-before-tuned.md)

---

### ASR-013
**Rich capture: paste, attachments and expenses.**

*Quality attribute:* Functional suitability

*Requirement:* Users must be able to paste text and images directly into entries,
attach files and photos, and record billable and reimbursable expenses with receipts.

*Fit criterion:* An image on the clipboard can be pasted into a time entry or expense
and is stored as an attachment without leaving the page. Attachments are listed,
previewable in place and removable from the record they belong to. They are
retrievable only by users authorised to see the owning record; the preview route
serves inline and is authorised identically, behind a response policy that forbids
scripts and every subresource. Billable and reimbursable expenses are
distinguishable in every report and export.

*Rationale:* Binary data changes the storage story: the database is no longer the
only durable store, so backup, authorisation and deduplication all have to account
for a blob store.

*Addressed by:* [ADR-0013](adr/0013-attachment-storage.md),
[ADR-0031](adr/0031-attachment-previews.md)

---

### ASR-014
**Money and duration arithmetic is exact.**

*Quality attribute:* Correctness

*Requirement:* No rounding drift may appear in invoiced amounts or reported
durations.

*Fit criterion:* Money is stored and computed in integer minor units (cents) with an
explicit currency; durations are stored in whole seconds. No `float64` appears in any
persisted field or in any total. Rounding rules (e.g. round each entry up to 15
minutes) are applied at explicitly documented points and are covered by tests
including boundary values.

*Rationale:* Floating-point money is the classic defect that surfaces only after an
invoice is disputed. Making it a structural rule is cheaper than finding it later.

*Addressed by:* [ADR-0014](adr/0014-exact-money-and-duration.md)

---

### ASR-015
**The process runs with the least privilege each platform allows.**

*Quality attribute:* Security / Least privilege

*Requirement:* A defect in the application must not give an attacker the machine.
The running process must be able to reach its own data and the few system paths
it needs, and nothing else, on all three supported platforms.

*Fit criterion:* The process holds no capabilities, cannot execute another
program, cannot write outside its data directory and temporary directory, and
cannot read another user's files. `scripts/harden-check.sh` reports the active
mechanisms for a running instance, and `systemd-analyze security timetracker`
scores the shipped unit. Where a platform offers no in-process mechanism, the
deployment configuration in `deploy/` supplies an equivalent and the application
reports honestly that nothing was applied in-process.

*Rationale:* Every other control in this system is application code, and
application code has defects. This is the layer that decides whether a defect
becomes an incident. It also constrains the design directly: the application
never spawns a subprocess, which is why PDF and DOCX generation had to be
in-process ([ADR-0007](adr/0007-pure-go-document-generation.md)), and it is why
document generation, SQLite and TLS all had to be dependency-free.

*Addressed by:* [ADR-0017](adr/0017-defence-in-depth-hardening.md), [ADR-0018](adr/0018-tls-termination.md)

---

### ASR-016
**The interface is fully localisable, not merely translated.**

*Quality attribute:* Internationalisation

*Requirement:* Every user-visible string, and every formatted number, duration,
amount and date, must follow the reader's language and its conventions. English
and Swedish ship; adding a third language must not require touching application
code.

*Fit criterion:* A parity test fails the build when any catalogue lacks a key
present in the default one. Every screen renders in every catalogued language
with no untranslated key reaching the page, asserted by scanning the rendered
output. Swedish renders `1 234,50` and `1 tim 30 min` where English renders
`1,234.50` and `1h 30m`. The document's `lang` attribute matches the language
actually rendered, in the first byte of the response.

*Rationale:* Translating words while still rendering `1.50` produces an
interface that reads as broken rather than foreign - and on a timesheet a
decimal point where a comma belongs is a different number, not a style choice.
Requiring the `lang` attribute to be correct from the first byte rules out
client-side translation, because a screen reader picks its voice from it.

*Addressed by:* [ADR-0019](adr/0019-message-catalogues-and-server-side-localisation.md)

---

### ASR-017
**Deliberate but surprising behaviour is explained in context.**

*Quality attribute:* Learnability / Usability

*Requirement:* Where the application does something defensible but unexpected -
overlapping timers, two disagreeing totals, a quick-add parser that refuses to
guess, rates frozen onto an entry - the explanation must be reachable from the
screen where the surprise happens.

*Fit criterion:* Every screen has help specific to it, reachable in one action
and in one keystroke. The help is translated by the same mechanism as the rest
of the interface. It works with JavaScript disabled, by navigating to a page.
Opening it moves focus into the panel and closing it returns focus to the
control that opened it.

*Rationale:* A manual in a repository does not help someone looking at two
different totals and wondering which is wrong. Requiring the help to work
without JavaScript and to manage focus is what stops it from being a decorative
panel that only some users can actually reach.

*Addressed by:* [ADR-0020](adr/0020-context-sensitive-help.md)

---

### ASR-018
**A user can take and restore their own backups, whole or partial.**

*Quality attribute:* Recoverability

*Requirement:* Someone must be able to take a copy of their data without an
administrator, keep it somewhere else, and put it back - in whole, or only the
part they need.

*Fit criterion:* A backup is a single file, produced in one action, covering
everything or narrowed to one customer, one project or one date range. Restoring
merges: restoring the same file twice creates nothing the second time, and
restoring an older backup does not remove newer work. A backup written by a
newer version is refused rather than partially read. Automatic backups run on an
interval when enabled, keep a bounded number, and a retention of zero removes
nothing.

*Rationale:* Backup features are used exactly once, under pressure, by someone
who has already lost something. Every property above exists so that the feature
cannot make that situation worse - which is why merge rather than replace is a
requirement and not an implementation detail.

*Addressed by:* [ADR-0021](adr/0021-json-backups-that-merge.md)

---

### ASR-019
**Existing hours can be brought in from a spreadsheet.**

*Quality attribute:* Interoperability / Suitability

*Requirement:* Hours already recorded elsewhere must be importable from CSV
without retyping, and without the user having to rearrange their file first.

*Fit criterion:* An import previews every row with its problems before writing
anything, and then imports every valid row or none. Column names are matched
across several common spellings. An ambiguous date format is reported rather than
guessed. Catalogue records are created only when explicitly requested, and the
preview lists exactly what would be created.

*Rationale:* Retyping a month of hours is what stops people adopting a tool at
all. The all-or-nothing rule is the requirement rather than a nicety: a partial
import leaves the user reconciling two sources, which is more work than the
retyping it replaced.

*Addressed by:* [ADR-0022](adr/0022-two-pass-csv-import.md)

---

### ASR-020
**Recorded hours can be declared finished, checked by someone else, and then
stop moving - without making a mistake permanent.**

*Quality attribute:* Integrity / Modifiability

*Requirement:* A person must be able to declare a week's hours finished; a
manager must be able to accept or return them; accepted hours must not change
afterwards; and a genuine error must still be correctable through a route that
leaves a record. A mistyped entry must be correctable at any time before the
week is declared finished, without deleting and re-entering it.

*Fit criterion:* Submitting a week refuses every subsequent change to time
inside it - creating, editing, moving, deleting, and starting or stopping a
timer - for every user including an administrator, with a message naming the way
to unlock it. Approval is refused to the week's owner whatever their role, and
to anyone without the manage permission. A rejection carries a reason, and that
reason is shown to the owner on the screen where they correct it. Reopening an
approved week is a distinct operation with its own audit record. Any entry can be
edited in place, including its date, start time and duration, and the edit is
audited with the previous value.

*Rationale:* Two failures are common in time tracking tools and both are
expensive. Hours that keep moving after they were invoiced mean the invoice
cannot be explained. Hours that can never be corrected mean people work around
the tool - a compensating entry in the wrong week, or a note in an email - and
the record silently stops describing reality. The requirement is to prevent the
first without causing the second, which is why "correctable through an audited
route" is part of the criterion rather than a convenience.

*Addressed by:* [ADR-0023](adr/0023-week-as-the-unit-of-approval.md)

---

### ASR-021
**A customer's contract terms decide what an hour and a claim are worth, and no
figure appears on an invoice that a person did not choose.**

*Quality attribute:* Suitability / Integrity

*Requirement:* Overtime, travel time and reimbursement must be expressible per
customer, because they are contract terms and every contract differs. Applying
them must not require a person to compute anything, and must not put a rate on
an entry that nobody decided to apply.

*Fit criterion:* Overtime and travel are recorded as a kind on the entry, chosen
by the person; no threshold reclassifies time automatically, and a threshold
that is exceeded produces a notice that stops once the time is marked. An
absolute rate takes precedence over a multiplier, and an unset rule bills at the
ordinary rate rather than at zero. Travel a customer does not pay for is
recorded in full and carries no amount. A distance or a number of days is priced
from the customer's rate, and the quantity, the unit and the rate used are all
stored on the claim. The kind appears in every export, so a line billed at other
than the base rate says why on the document carrying the figure. A claim above
the customer's evidence threshold is marked, and refuses the week's submission
until a receipt is attached.

*Rationale:* Both failure modes here are expensive and both are common. A tool
that will not express "time and a half over eight hours" makes people keep the
real numbers in a spreadsheet, so the timesheet stops being the record. A tool
that applies the multiplier automatically bills the ninth hour at a premium
because somebody forgot to stop a timer, and the resulting invoice cannot be
defended by the person who has to defend it. The requirement is to express the
terms without making the judgement.

*Addressed by:* [ADR-0024](adr/0024-customer-rate-rules.md),
[ADR-0026](adr/0026-dated-contract-terms.md)

*Extended:* terms are dated and can attach to a project as well as a customer.
A revision records when it takes effect and why; the terms that price an entry
are the latest ones in force on the day that entry belongs to, with a project's
laid over its customer's field by field. Backdating an entry into an earlier
contract period prices it at that period's agreement.

---

### ASR-022
**Somebody who knows what they want to do, but not where to do it, can find out
from inside the application.**

*Quality attribute:* Learnability

*Requirement:* The normal actions must be documented as procedures, reachable
without knowing which screen performs them, translated, and available with no
network and no JavaScript.

*Fit criterion:* A task-oriented guide covers recording, correcting and moving
time, recording time for a colleague, submitting a week, approving one, claiming
expenses, exporting, backing up, and setting up customers and contract terms.
Each is numbered steps rather than prose. Every topic exists in every catalogued
language, enforced by a test. A topic that cannot apply in the running mode is
not offered. It is reachable from every screen, and an unknown topic renders the
guide rather than an error.

*Rationale:* Per-screen help answers "what am I looking at", which is a question
you can only ask once you are in the right place. "Put Erik's hours in before
the week closes" is the question people actually arrive with, and its answer
spans a screen, a syntax, a permission and a consent step that no single screen
explains. Documentation that only exists on a website fails the deployment this
application explicitly supports: a laptop with no network.

*Addressed by:* [ADR-0025](adr/0025-task-oriented-guide.md)

---

### ASR-023
**Time that recurs can be recorded in one action, and the application never
records time nobody worked.**

*Quality attribute:* Suitability / Integrity

*Requirement:* Lunch, stand-ups, weekly meetings and administration must be
recordable without retyping them, and no mechanism may create billable time
without a person asking for it on the day.

*Fit criterion:* A routine describes an assignment, a length, a set of weekdays
and optionally a time and tags. The day view offers the routines due that day;
each is one click and there is a control to apply all outstanding ones. Nothing
is created by the passage of time, by a scheduler, or at login. A routine that
already appears recorded is shown as done rather than offered again. A routine
belongs to the person who created it and cannot be applied by anybody else.

*Rationale:* Retyping the same four entries daily is what makes people abandon
recording as they go and reconstruct the week on Friday. But an entry created
because the calendar said Tuesday is an hour nobody worked, and it reaches an
invoice looking exactly like the forty around it - a missing hour is noticed
because a total looks wrong, an invented one is not.

*Addressed by:* [ADR-0027](adr/0027-routines-are-offered-not-fired.md)

---

### ASR-024
**Hours can be brought in from a calendar without importing things that are not
work.**

*Quality attribute:* Interoperability / Integrity

*Requirement:* Meetings must be importable from Outlook, Google Calendar or any
calendar exporting iCalendar, and the import must distinguish what was work from
what was not.

*Fit criterion:* The file is parsed with line folding, escaping, the three
timestamp forms and both the DTEND and DURATION spellings handled. Every event
appears in a preview that writes nothing, with cancelled, declined, all-day,
zero-length and recurring events shown as such by name. Assignment matching
produces exactly one candidate or none - never a guess. Re-importing an
overlapping export detects what is already there. Import is per event, and a
failure on one is reported against that event rather than failing the rest.

*Rationale:* The format is the easy half. A calendar contains cancelled
meetings, declined meetings, public holidays and blocks somebody made to protect
an afternoon; importing it wholesale produces a week that is plausible and
wrong, which is the hardest kind of error to find afterwards.

*Addressed by:* [ADR-0028](adr/0028-calendar-import-is-a-conversation.md)

---

### ASR-025
**Entries can be found by any fragment of what was recorded, and the search
never silently returns nothing.**

*Quality attribute:* Suitability / Performance

*Requirement:* Search must match anywhere in the note, the assignment, the
project, the customer or the tags; it must stay fast on a long history; and it
must never answer a valid query with an empty page for a reason the user cannot
see.

*Fit criterion:* Substring queries of three characters or more are served by a
trigram full-text index. Shorter queries fall back to a scan rather than
returning nothing, and the screen says which mechanism answered. The query is
matched literally, so a user typing an operator of the underlying query language
searches for those characters. Regular expressions are available on request,
are RE2 so a pathological pattern cannot hang the process, and a malformed one
reports as the user's mistake. The index follows edits, tag renames and
deletions, and can be rebuilt after a restore.

*Rationale:* "redir" to find "login redirect" is the search people type, and a
word-boundary index cannot answer it. A two-character query returning nothing
from a trigram index is worse than slow: it looks like an answer.

*Addressed by:* [ADR-0029](adr/0029-searching-with-trigram-and-regexp.md)

---

### ASR-026
**Time is never removed from a timesheet without a person saying so.**

*Quality attribute:* Integrity / Suitability

*Requirement:* A timer left running through a break must be easy to correct, and
no mechanism may shorten a recorded interval on its own. Whatever the application
observes about a person's absence, the decision about what that time was belongs
to them.

*Fit criterion:* A stretch during which the application saw nothing - its page
not running, or running untouched - is stored as an observation with the source
that produced it, and appears on the Today screen as a question with three
answers: keep, discard, or split into a separate entry. Each answer shows what it
would leave on the timesheet, computed by the function that applies it. Keep is
the default and changes nothing. Nobody may file or answer an observation about
somebody else's time, including an administrator. Applying one respects the week
lock, the authorisation rules and the audit trail exactly as editing the entry by
hand does. A stretch reported twice is one question; a stretch reaching outside
its entry is clamped to it; a stretch covering the whole entry offers no answer
that would empty it.

*Rationale:* A web page cannot see what a person was doing, and a tracker that
subtracts time on that evidence removes hours somebody worked, in a file they are
about to invoice from. A missing hour is not noticed the way an invented one is:
the total simply looks smaller and still plausible. The observation is worth
making - a billed lunch is a real cost - but only as a question.

*Addressed by:* [ADR-0033](adr/0033-idle-time-is-observed.md)

---

### ASR-027
**The application says what needs attention, without sending anything.**

*Quality attribute:* Functional suitability / Simplicity

*Requirement:* A timer left running, a day with nothing recorded, time a
colleague has recorded on somebody's behalf and a week nobody has submitted must
each be surfaced while they can still be acted on. No scheduler, no mail, no push
channel and no message queue may be introduced to do it.

*Fit criterion:* Each nudge is computed from the timesheet when a screen renders,
so it cannot be shown about something already dealt with. They appear on the day
and week screens, only for the current day or week, and only from a configurable
hour of the person's own local afternoon - the week nudge from the last working
day of the configured week. An empty week is not nudged about. Each can be
dismissed for its day or week and returns the next one, and the whole feature has
an instance-wide switch. The only row written is the dismissal.

*Rationale:* A running timer left overnight costs hours and an unsubmitted week
delays an invoice, so the prompts are worth having. But a sent message is a claim
about the past: it arrives about a timer stopped a minute later, and a reminder
that is sometimes wrong is one people learn to ignore - which removes the value
of every other one. Computing the prompt from current state makes it impossible
for it to be stale, and costs no daemon in a binary whose whole shape is that it
does not need one.

*Addressed by:* [ADR-0034](adr/0034-reminders-are-shown-not-sent.md)

---

### ASR-028
**An engagement's budget can be seen being consumed, before it runs out.**

*Quality attribute:* Functional suitability

*Requirement:* A project may carry a cap in hours, in money, or both. It must be
possible to see how much of each has been consumed and, where the evidence
supports it, roughly when the cap will be reached - without any estimate being
presentable as a measurement.

*Fit criterion:* Consumption counts confirmed, unflagged entries, with hours
including non-billable work and money being the billed amount. Where both caps
are set, the reported percentage is the worse of the two and any projected date
is the earlier. An overrun is reported as a percentage past 100 and a negative
remainder rather than clamped. The burn rate is a mean over a stated recent
window, averaged over the weeks that had work, and the window is named on the
screen. There is no projection at all where there is no budget, where the budget
is already passed, where nothing was recorded in the window, or where fewer than
two weeks had activity - and in each case the report says which, rather than
leaving the cell blank. The whole report is gated on the permission that governs
commercial figures.

*Rationale:* A budget that nobody can watch being consumed is one that gets
discovered at the end. But a forecast rendered in the same table as the facts
reads as a fact: somebody tells a client the engagement is funded to November on
the strength of an average of four weeks of timesheets. The number is worth
having and the honesty about what it is has to be built into how it is presented,
not left to the reader.

*Addressed by:* [ADR-0035](adr/0035-burn-is-a-projection.md)
