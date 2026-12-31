# Changelog

All notable changes to this project are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Architecturally significant changes reference the [ADR](adr/README.md) that records
the decision.

## [Unreleased]

### Added

* **The narrowed client projection**, which completes layer 5
  ([ADR-0008](adr/0008-rbac-model.md)). A `client` user now sees their own
  customer's completed work - what was done, for how long, by whom - and
  nothing else. The internal note, the rate, the amount, the currency, the
  rounding rule, who entered the time on whose behalf, the tags and the
  attachment count are all removed from the value before it leaves the service
  layer, so no template, export writer or JSON encoder is ever handed them.
  Only confirmed, unflagged work reaches them, in the query rather than in a
  filter afterwards, so the count behind the pager agrees with the rows.

* **Budgets and burn** ([ADR-0035](adr/0035-burn-is-a-projection.md), ASR-028) —
  the last item outstanding from layer 5. A project could carry a cap in hours
  and one in money since the very first migration; nothing set them and nothing
  read them. Both are now editable on a project, and a report shows what each
  engagement has used, worst first, with a weekly rate and a projected date.
  The projection is the part that needed deciding rather than implementing. It
  is an average over a stated four-week window, taken across the weeks that had
  work so a fortnight's holiday does not double the apparent runway, and it
  refuses outright in four cases — no budget, already over, nothing recorded
  recently, fewer than two active weeks — each of which says so in the cell,
  because a blank in a "runs out" column reads as *never*. An overrun is shown
  as a percentage past 100 and a negative remainder rather than clamped: a row
  capped at 100% looks exactly like a project that landed on budget.

* **End-of-day and end-of-week reminders**
  ([ADR-0034](adr/0034-reminders-are-shown-not-sent.md), ASR-027) — the last item
  outstanding from layer 6. Four nudges: a timer still running, a day with
  nothing recorded, time a colleague recorded for you, and a week nobody has
  submitted. Each is *computed when a screen is drawn* rather than sent, which
  is the whole design: there is no scheduler, no mail, no queue and no new
  dependency, and a nudge cannot arrive about a timer that was stopped a minute
  ago — recording the time makes it untrue and it simply stops being computed.
  They wait for a configurable hour of the person's own local afternoon, so an
  instance serving two time zones nudges each at the end of their own day; the
  week nudge waits for the last working day of the configured week, since every
  week is unsubmitted on a Wednesday and a panel that is always there is one
  nobody reads. An empty week is not nudged about at all — that was somebody's
  holiday. Each can be dismissed for its day or week and returns the next one.
  Instance-wide switch in Settings.

* **Time the application saw nothing during is reported, never removed**
  ([ADR-0033](adr/0033-idle-time-is-observed.md), ASR-026). A timer left running
  through lunch was the one common mistake nothing caught: the overnight case is
  flagged by the timer limit, but six hours is a plausible morning. While a timer
  runs, the page watches for two things it can honestly see — that it stopped
  running (the machine asleep, or the tab suspended) and that it ran untouched —
  and reports either as an observation. Once the timer stops, the Today screen
  asks about it, with *keep*, *split* and *discard*, each showing what it would
  leave on the timesheet. Nothing happens without somebody pressing one, keep is
  the default, and the wording says what was seen rather than concluding that
  anybody was away — because a page cannot know that, and a tracker that
  subtracts hours on that evidence removes work from a file somebody is about to
  invoice from. Answering is an edit, so it respects the week lock, the
  authorisation rules and the audit trail; nobody, administrator included, can
  file or answer an observation about somebody else's time. Configurable in
  Settings, with a switch to turn it off.

* **Exports stream instead of being assembled.** CSV and JSON are now written
  row by row from a database cursor, so the memory a download costs is the size
  of a row rather than the size of the file. A three-year export of the
  100,000-entry performance dataset produces 17.3 MB of CSV and 39.9 MB of JSON
  at a peak heap of about 9 MB; the same two exports built in memory peaked at
  208 MB and 294 MB, and were slower. The peak is asserted in the performance
  suite, because a memory bound nobody measures is a memory bound that comes
  back. PDF, DOCX and Markdown cannot stream — each needs the whole report to
  paginate, size a table or compute a total — so instead of failing at whatever
  size the machine happens to run out at, they count the rows first and refuse
  above 50,000 with a message naming the two formats that have no limit.
  A streamed response cannot change its mind about its status code once the
  first byte is out, so the first row is pulled before any header is set: a
  malformed regular expression is now a 400 saying what to fix, where it had
  been a 200 CSV containing its header row and nothing else.

* **The Entries list is paged**, fifty rows at a time, with the total beside it
  ("Showing 51–100 of 137 entries") and a pager that carries the whole filter on
  every link. Plain links, so it works with no script; the current page is marked
  `aria-current`, and the window of page numbers is bounded so a filter matching
  ten thousand entries does not render two hundred links. A page past the end
  says so rather than looking like an empty database.
* **A full icon set, and a web app manifest.** The application had one 32-pixel
  SVG favicon and nothing else: no home-screen icon, no manifest, and a 404 on
  `/favicon.ico` for every page load. There are now tab icons (SVG, 16/32/48 PNG
  and a multi-size `.ico`), an opaque 180-pixel `apple-touch-icon` for iOS, and
  192/512 icons in a manifest with *maskable* variants for Android's adaptive
  shapes — so the application can be added to a home screen and launches
  standalone. They are drawn by a checked-in Go generator from the geometry in
  `favicon.svg`, so changing the mark is one shape and `go generate`, not eight
  files re-exported by hand. Every platform rule that is invisible until somebody
  installs the thing — opacity, declared sizes, the maskable safe zone, an
  installable manifest — is a test.
* **The logotype is the name in two colours**, Time in red and Tracker in blue,
  beside a larger clock mark. The halves are catalogue entries rather than a
  substring taken at a fixed offset, and carry no whitespace between them, so the
  name is still one word to a screen reader. Neither colour has a value of its
  own: both are aliases of the entity palette, so every theme's own red and blue
  carry the brand, and both are held to WCAG AA on the header in all eight.

* **PDF, DOCX and Markdown on the Entries screen.** PDF and DOCX had been
  written and tested since layer 5; the screen offered CSV and JSON under a hint
  saying the other two arrived later. All five now come from one list in the
  export package that both the screen and the router read, so a format cannot be
  offered that cannot be produced. Markdown is new, for the case the others do
  not cover — pasting a week into a ticket, a wiki or an email — and its tables
  are padded so the output is legible as source too.
* **Backups are zip archives carrying their attachments**, optionally encrypted
  with AES-256 in the WinZip AE-2 scheme using a password set in Settings
  ([ADR-0030](adr/0030-encrypted-backup-archives.md)). ADR-0013 always said a
  backup with a timesheet and no receipts is not a backup; it is now true. The
  format is the one 7-Zip, WinZip and Keka already read, because an archive only
  this binary can open is not a backup. Restore accepts an encrypted zip, a
  plain zip, or a bare JSON document from before archives existed.
* **Attachments are previewed in place** — PNG, JPEG, GIF, WEBP, BMP, SVG, TIFF,
  PDF, and the text of a Word document
  ([ADR-0031](adr/0031-attachment-previews.md)). There had been no screen listing
  attachments at all, so the download and delete routes were unreachable. TIFF is
  transcoded to PNG because no browser but Safari renders one; a DOCX yields its
  text, labelled an extract rather than a preview.
* **SVG can be attached.** It was refused outright as script-capable. It is
  accepted now because the preview route makes it inert: served inside an `<img>`,
  where no browser runs script, behind a response policy of `default-src 'none';
  sandbox`. Verified against a hostile SVG in a real browser, both in the page and
  navigated to directly.
* **Every entry row carries its date and weekday**, and the Entries filter gains
  project, assignment, and time recorded on a day its project also had an expense.
  A "clear filter" link appears once anything is narrowed.
* **Where the navigation sits** is now a setting: across the top or down the left.
  One attribute on `<html>` and no markup change, so the reading order and the tab
  order are identical either way. Below 900px the rail becomes the top bar again.
* **Clock and date formats** are settings: 24- or 12-hour, and ISO, day-first or
  month-first dates. Both default to following the interface language.
* **The day pane's hours are configurable**, along with what happens to time
  outside them: grow the pane to cover it, or keep the hours fixed and report what
  fell outside above and below the pane. The pane was hard-coded to 08:00–18:00
  and always grew, which suits somebody who works late once a month and squeezes
  the ordinary day of somebody whose evenings are routinely busy.
* **A month overview** (`/month`): a calendar of the month with the hours on each
  day, every square linked to its day and every week row to its week. With it, a
  date picker on the day, week and month views - previous/today/next answers
  "where was I in time" badly once the answer is more than a week away - and a
  month heading between the entries wherever a listing crosses a month.
* **The month's week numbers are a target rather than two digits.** They have
  linked to their week since the month view shipped — a month is where somebody
  notices a thin week and the week view is where they fix it — but the link was
  the digits alone: ten pixels across for a single-digit number, in a cell of
  forty-eight by seventy-two, under the smallest target WCAG asks for and a poor
  one to aim at with anything but a mouse. The whole cell is the link now, as
  the squares beside it are, and its title says it opens the week, which a bare
  "12" in the margin of a calendar does not.
* **The weekend is drawn as a weekend**, in the week grid and the month
  calendar alike: a diagonal grey raster over Saturday and Sunday, running from
  the heading through the rows to the day totals so it reads as a column rather
  than a shaded block, and the dates themselves in a colour of their own - red
  by default. Hatching rather than a third flat grey, because the two flat
  tints in these tables are already spoken for: today, and a day outside the
  month. A weekend that is also today keeps both.
* **Whether weekends may be worked is an instance setting**
  ([ADR-0036](adr/0036-the-weekend-is-a-policy-not-a-lock.md)). Turning it off
  refuses new time on a Saturday or a Sunday, naming the day it fell on, at
  every point where time arrives - the quick add, the correction form, a copied
  day, a routine, both importers, and a timer at the moment it starts rather
  than when it stops. It deliberately does **not** cover stopping a running
  timer, deleting, or correcting time already on a weekend: a policy that
  stranded the rows it disapproves of could not be turned on. It is permissive
  by default, because the column arrived in databases with years of weekends
  already in them.
* **The weekend's date colour is an instance setting**, chosen from the entity
  palette rather than entered as a value, so each theme draws it in something
  legible on its own background
  ([ADR-0011](adr/0011-theming-via-css-custom-properties.md)).
* **The choice of first day of the week says what it does to the weekend.** The
  setting has offered Monday, Saturday and Sunday since the beginning and both
  grids have honoured it, but it was labelled only "first day of the week" -
  which leaves somebody to work out for themselves that Monday ends the week
  with the weekend and Saturday starts it with one. It now says so.
* **A database moves between installations with its attribution intact** - and
  carries everybody's work, which it did not.

  Asked to double-check that a complete database could be handed to a colleague
  to invoice from, I round-tripped two installations and found two bugs, the
  second much worse than the first.

  **The records carried no person.** A backup said which customer, project and
  assignment an hour belonged to and never whose hour it was, so a restore
  attributed everything to whoever ran it. That did not merely lose
  information, it asserted something false - and it defeated the whole point of
  handing the file over. Entries, expenses, leave and submitted weeks now carry
  their person, with a roster of the people named, matched on email and then on
  display name. Somebody with no match is created as an **inactive person
  record with no password**: a name, not a way in, which is why this does not
  contradict the rule that a backup must not multiply credentials. An
  administrator gives them a password on the users screen if they should be
  able to sign in. A name that cannot be resolved falls back to the restoring
  user and the restore *says so*, once per file.

  **And a backup of a team held one person's work.** Every personal record type
  - entries, expenses, leave, routines, submitted weeks - defaulted to the
  backing-up user's own, so an administrator's backup of a two-person instance
  contained one person's hours while the file declared its scope "everything".
  It survived the earlier completeness work because every test of that work
  used a single-user fixture, where own-only and everybody's are the same set.
  The filters can now ask for everybody, authorised separately and still
  bounded by project scope, and the archive's README no longer claims that "a
  restore attributes what it writes to whoever runs it".

  Verified end to end on two live server-mode installations with different
  administrators: both people's hours cross over, each still attributed to the
  person who worked them, and a restored person is refused at the login screen.
* **A year can be read in one place, printed and exported.** A Year in review
  screen that answers two questions the existing summary could not answer
  together: which customers, projects and assignments had time recorded against
  them in a given year - a roll call, nested three levels deep - and where the
  hours went, compiled per customer, per project, per assignment and per month.
  All four are shown at once rather than behind a picker, because reading the
  same year four ways is the point and the expensive part happens once.

  Months are the one grouping with an order of their own, so they run
  chronologically rather than largest-first: a year read month by month is a
  shape, and sorting it by size destroys the thing somebody opened it to see.

  The export is the **compilation**, not the entries behind it, as one table
  with the dimension as a column: blocks separated by blank lines read well on
  paper and break every parser, while a dimension column stays sortable in a
  spreadsheet. The entries are still one click away.

  **There is a print stylesheet now** - there was none at all, so printing any
  screen put the whole navigation, the search box and every button on the
  paper, and cut tables in half across page breaks. Written for every screen
  rather than just this one: ink on paper whatever theme the screen is in,
  repeated table headings across a break, and the horizontal scroller released
  so a wide table uses the width of the page.

  While building the monthly compilation: **a summary row that spans currencies
  used to print their sum under whichever currency it saw first.** A customer,
  project or assignment row cannot span currencies, but a month or a person row
  crosses customers and can - November holding Swedish and Dutch work reported
  "8165.00 SEK" for kronor plus euros. Such a row now says "Several currencies"
  instead, on the reports screen too, where grouping by person had the same
  exposure all along. The hours were never affected.
* **A year can be closed.** Assignments that are over kept appearing in every
  picker, every report filter and every export scope until somebody retired
  them one at a time; by the third January that is a list nobody reads. There
  is a Year end screen now that offers what looks finished and retires a ticked
  set in one go.

  Two rules, because an assignment stops being current in two ways: somebody
  records the day the work ended, or no time at all was recorded against it in
  the year. Both lists are offered. Only the declared-finished one is ticked by
  default - the untouched list is the screen's guess, and a guess should not
  retire anything unless it is looked at.

  Each row carries what is needed to decide: when time was last recorded, how
  much the assignment holds in the closing year and altogether, and how much
  nobody has invoiced yet. Unbilled time is marked rather than merely printed,
  because retiring something with uninvoiced hours on it is usually a mistake
  and February is a bad time to find out. An assignment with time recorded
  after the year under review is never offered, whatever it was declared:
  retiring work in progress is the one thing this screen must not suggest.

  Recording an assignment as finished does **not** retire it. The last invoice
  usually goes out after the work stops, and an assignment that vanished from
  the pickers the moment it was declared over could not be corrected. Retiring
  stamps the year's last day as the finish date where none was recorded, so the
  January review does not offer the same assignment again as something that
  ended in the new year.
* **An export is addressed to somebody.** A timesheet going to a client now
  carries the client information it is addressed with: customer, point of
  contact, email, phone, billing address, purchase-order reference and the
  billing rate that applies. The period was always printed, so the header does
  not repeat it.

  The contact details are stored on the customer, because they are a property
  of the relationship rather than of one document, and are editable on the
  export preview for one document only - the stand-in approving while somebody
  is on leave, a reference that differs for one invoice. Nothing typed there is
  saved, and a link carries only the fields that genuinely differ from the
  stored ones, so a later correction on the customer still reaches a bookmarked
  link.

  Where it appears differs by format, deliberately. PDF, DOCX and Markdown
  print it as a letterhead block. JSON carries it as a structured object, since
  a consumer wants the reference in a field rather than in prose; the schema
  version stays at 1.0, because a field that is merely added does not bump it.
  XLSX puts it on a second sheet called Details - rows above the table would
  shift every cell reference, push the totals row down and break the autofilter.
  **CSV carries no header at all**, on purpose and with a test that says so:
  label lines above the column header would break every parser that reads these
  files.

  The rate is resolved from the narrowest level that sets one - assignment,
  then project, then customer - matching how rate resolution already works.
* **A compiled timesheet's days can run either way.** Oldest-first for a
  timesheet going to a client, newest-first for checking what was recorded last
  week. An instance default in Settings, overridable for one export from the
  export preview.

  Two things had to be true for this to work rather than appear to. The
  document formats group by customer and project, and `groupLines` sorted each
  group's days ascending whatever the report said - so the choice would have
  been a no-op in exactly the formats a timesheet is sent as. And `streamOf`,
  which is how CSV and JSON reach their writers, re-sorted ascending and
  rebuilt the metadata field by field, dropping the order on the way.

  `Report` now embeds `Meta` instead of repeating its six fields, so metadata
  travels whole and there is one place to add to rather than two. The lines are
  reversed only after every total is folded, because the streamed path folds its
  elapsed total in one pass with `domain.UnionAccumulator`, which is only
  correct for ascending intervals - and a stream built from a finished report
  now carries those totals rather than re-folding them. A newest-first export of
  a streamable format takes the collected path, which is bounded and says so
  when a report is too large; that is a better answer than quietly ignoring the
  order asked for.
* **Time can be recorded for a colleague, and it counts at once**
  ([ADR-0041](adr/0041-time-recorded-for-a-colleague-counts-at-once.md),
  superseding [ADR-0005](adr/0005-proxy-time-entry.md); ASR-008 is changed
  rather than left asserting something untrue).

  The machinery had been there since the beginning and was unreachable: the
  service recorded time in somebody else's name, the authoriser had its own
  action for it, the inbox accepted and rejected it, the behaviour was
  thoroughly tested - and **no template in the application ever posted
  `on_behalf_of`**. The consent step protected nobody, because the feature it
  guarded could not be used.

  There is a picker on the day screen now, offering exactly the people the
  actor shares a project with, and nothing in a one-person instance rather than
  an empty select. The entry counts immediately: it is in the colleague's day,
  their week, their timesheet and the invoice, with no acceptance step.

  What replaces consent is attribution, which was always there and is now the
  whole of it: both names are on the entry and in the audit row, the screen
  says who recorded it, and it is the subject's to correct or delete. The
  labour-law exposure ADR-0005 named is now accepted rather than mitigated, and
  that ADR's reasoning is kept in place rather than deleted, because it is the
  record of what was given up.

  **An expense recorded for a colleague still waits for them to accept it.**
  The asymmetry is deliberate: time is a record of work somebody did, and a
  claim is a request for money owed to them. The expense form had no picker
  either, so it has one too - which is what keeps the inbox reachable at all.
* **A fee can be charged on a customer or a project**
  ([ADR-0040](adr/0040-a-fee-is-not-an-hour.md), migration `0022_fees.sql`). A
  retainer, a fixed deliverable, a licence re-charged to the client: money with
  no hours behind it. Until now the only way to put one on an invoice was to
  record it as an expense, which is the wrong record twice over - an expense is
  a cost somebody incurred and may be owed back, and it lands in the expense
  reports where it makes every figure about what the work cost wrong by the
  size of the fee.

  It is charged **alongside** the hours rather than instead of them: the
  engagement is still billed for its time and this is on top. A fee belongs to
  a customer or to one of its projects, never both and never neither, which the
  schema enforces rather than only the Go. It is dated, because "500 a month
  from March" is three rows by May and a standing row edited in place would
  silently restate what was already invoiced. A negative fee is a credit, and
  is allowed - refusing one would mean the only way to correct an over-charge
  is to delete the record of it.

  It goes on the same billing run as the time: the same stamping, the same
  all-or-nothing, the same release when a run is voided. The run's total is the
  invoice total and the fee half is stored beside it, because "how much of that
  was the retainer" is the first question asked of an invoice months later. The
  billing screen shows the hours, the fees and the total as three figures for
  the same reason. A month with a retainer and no hours is now an invoice,
  which it was not.
* **Export to a spreadsheet** (`.xlsx`). CSV was the spreadsheet format and it
  is not one: "7,5" and "1 250,00 SEK" become a column of text the moment a
  Swedish Excel opens an English export, and the afternoon spent retyping it is
  the reason people stop exporting. A workbook carries its figures as figures -
  a date as a date serial, a time as a time, a duration as a number, money as a
  number of units, billable as a real boolean a filter understands - so a pivot
  table over the result works without anybody touching a column. The header row
  is bold, the columns are sized, and an autofilter covers the entries and stops
  short of the totals so filtering cannot hide them.

  Written by hand like the `.docx` beside it, from `archive/zip` and
  `encoding/xml`: a library is the obvious alternative and is refused for the
  reason [ADR-0007](adr/0007-pure-go-document-generation.md) gives. Dates count
  from 1899-12-30, which absorbs the leap day Lotus 1-2-3 invented in 1900 and
  every spreadsheet since has reproduced; getting that wrong puts every date a
  day out, so the arithmetic has its own test against known serials. Verified by
  two independent readers, and opened in LibreOffice Calc.
* **An export is named after what it covers.** The filename carried the date
  range and nothing else, so a downloads folder holding March for three
  customers held `timetracker-2026-03-01-2026-03-31.pdf` three times over and
  the only way to tell them apart was to open them. The customer, project or
  assignment the filter names now goes in front of the dates, slugged so it
  survives a file system and a mail client - and the document's own title says
  it too, since a PDF handed to a customer with "Time report" at the top and no
  name on it is the same problem one layer in. The most specific name wins: a
  filter naming all three says the assignment, because repeating the customer
  and the project places nothing the one word has not.
* **Go to a date, from anywhere.** The day, week and month screens have each
  carried a date jump under their heading since they were built, and no other
  screen had one: from Entries or a report, reaching a particular day meant
  going to a screen that had the control first. It is in the header now, beside
  the clock and the date - which say what day it is, to its what day to look
  at. Not on a phone: a date input and its button take a row the chrome row
  cannot spare, 198 pixels of header becoming 240 on every screen, and the
  three screens that are actually about a day already answer it nearer the
  thumb.
* **The audit trail can be read** (`/audit`, and a history panel on an entry).
  Every mutation has written a row since the first migration, in the same
  transaction as the change, and nothing in the application ever showed one:
  the only query was for a single record's history, the only service method
  that called it had no caller outside the tests, and no screen, export or
  backup touched it. In server mode an operator could read the mirror in
  syslog; the person looking at a corrected entry and wondering who corrected
  it could not, and in local mode - where nothing is forwarded anywhere -
  neither could anybody. ASR-006 promises attribution, and an attribution
  nobody can look at is a promise kept in private.

  Two readers, because there are two questions. "Who changed this" is asked of
  a record and is answered beside it, bounded by whoever may read that record.
  "What happened here" is the instance's history, filterable by person, action
  and date, and is administration: the listing crosses every project and names
  people whose work a manager has no business reading, which is the same
  reasoning that keeps the user list out of their reach. No total is shown -
  this is the largest table in the schema and nothing prunes it, so a count
  would cost a full scan to say a number nobody acts on.
* **The inbox query walked the whole table.** Found by a new scan detector in
  the ordinary test suite, which times the page shell's queries against a
  hundred entries and against twenty thousand and refuses a ratio: 124
  microseconds against 1.9 milliseconds, fifteen times the work for two hundred
  times the data. A partial index on the predicate the query actually writes
  (`0021_proxy_index.sql`) makes it flat. The budgets themselves were already
  proved by the tagged suite `make test-perf` runs; what was missing was
  anything that notices a regression without somebody first saying a screen
  feels slow.
* **A backup said "everything" and meant five sixths of it.** It carried the
  catalogue, the entries, the expenses and the attachments; the schema has
  twenty-one tables. Missing were the tag vocabulary and every tag on every
  entry, the dated contract terms that decide what work was worth
  ([ASR-021](ASR.md)), the billing history, the leave register, the weekday
  routines, and which weeks had been submitted and approved.

  The worst of those was not losing data. **Restored time that had been
  invoiced came back unbilled** - offered for billing again, and editable under
  a customer's invoice - so the feature that exists to stop the same fortnight
  going out twice was undone by the recovery path. Second worst: a restored
  week that had been approved came back open, so the week lock was undone the
  same way.

  All six travel now. An entry carries its tags and the key of the run it went
  out on; the runs are restored before the entries so the link can be made, and
  a voided run comes back voided rather than quietly releasing its time again.
  Everything merges on the same "skip what is already there" rule the catalogue
  follows, so restoring twice still changes nothing. The archive's own README
  lists all of it, and says plainly what is *not* carried - accounts and their
  passwords, sessions, the audit trail - and that a restore attributes what it
  writes to whoever runs it, which makes a backup a single-person document in a
  multi-person instance. That was true before and is now at least true of the
  same set of records throughout.

  *(No longer true: attribution travels, and a backup carries everybody's work
  - see the entry above on moving a database between installations. This
  paragraph is kept as the record of what was true then.)*

  One cause worth recording: `CreateEntryTx` listed its columns explicitly and
  had never been given `billing_run_id`, so the field was silently dropped on
  every insert that set it. The store's own comment warns about exactly this -
  "a column added to one was silently absent from the other" - about a drift
  that had been fixed once already.
* **What has been billed is recorded** (`/billing`,
  [ADR-0039](adr/0039-billing-is-a-run.md), migration `0020_billing_runs.sql`).
  The money layer computed an exact figure for every entry and froze it, reports
  totalled it and exports itemised it - and nothing anywhere recorded that an
  invoice had been sent. So the application could not answer "what is still
  unbilled", which is the question the whole layer exists to serve, and nothing
  stopped the same fortnight going out twice.

  A run is a row per customer per period capturing what it included, with the
  entries pointing back at it: unbilled is then "belongs to no run", a query
  rather than a convention. The screen shows what would go out before it goes -
  the totals and every entry behind them, because the figure on an invoice is
  the one queried afterwards. The totals are copied onto the run rather than
  derived from it, for the reason the entry's own snapshot is copied: next
  quarter's rate must not change what last quarter's invoice said.

  Billed time is frozen. Editing, deleting or moving an entry that belongs to a
  run is refused, with a message naming the run and the way back - this is the
  week lock one step further out, and sharper, because a changed approved week
  is a timesheet somebody re-approves while a changed billed hour is an invoice
  that no longer matches what was sent. Voiding a run releases its entries and
  keeps the record, because an invoice that was credited is still part of the
  account's history.

  Billing is the customer's administrator's: an administrator, or a manager of
  one of its projects - the same authority that sets the customer's rates,
  which is the act those rates exist for. A member cannot, and the navigation
  does not offer them the screen. A client never learns which invoice their
  hour went out on; the projection removes it. This does not issue invoices and
  does not number them (DESIGN.md §11): the reference field is where the number
  from whatever does issue them goes. Expenses are not covered, which is stated
  rather than implied.
* **A month has a target, and a balance runs across the weeks.** Expected
  hours answered one week at a time; the question that follows it immediately
  is the one flexitime actually turns on, and nothing could answer it. The
  month view now reads "This month: 70h 00m of 168h 00m" - the week's figure
  spread over the month's own working days, because February and March differ
  by four of them - and both the week and the month carry a running
  over-or-under beside the total.

  Three decisions worth stating. It is derived from the entries rather than
  stored, so correcting last March corrects the balance; a stored column would
  need every write to remember to adjust it and would drift the first time one
  forgot. It counts whole weeks only, because a balance that included the week
  in progress would read as thirty-two hours down every Monday morning, which
  is both true and useless - the week on screen is shown as its own figure
  beside it. And it is off unless somebody turns it on: a running figure is
  read as hours owed, in both directions, by people who did not choose to be
  measured that way, so an instance says when the count starts or no balance
  appears at all. A person may start later than the instance, which is how
  somebody who joined in June is not born owing five months; earlier is
  ignored, since an account cannot award itself a longer run at the figure than
  the instance is counting. Days away fill their share, so a fortnight off
  leaves the balance where it was.
* **Days away can be imported from a calendar** (`/calendar`). Every country
  that has public holidays publishes them as an `.ics` feed, and the one
  category of absence that is identical for everybody and already written down
  was the one an administrator typed in by hand, thirteen times a year. The
  import now asks what the file is: meetings, as recorded time, or all-day
  events, as days away. The two readings disagree about every event in a
  calendar - the time import discards all-day events because they have no
  length, and an all-day event is exactly what a day off is - so they are two
  passes over the file rather than one with a column that changes. A calendar
  states its end date exclusively, so 24 to 26 December is read as two days
  off, not three. Re-importing next year's feed over this year's names each day
  already recorded instead of recording it twice, by its dates rather than by
  the event's identity, since a re-exported feed carries fresh ids for the same
  Christmas. The public-holiday kind is offered only to somebody who may
  administer the instance, and the import is refused before it writes anything
  rather than halfway down the file.
* **An absence can be corrected** rather than deleted and typed again. A sick
  day that turned into three was two actions expressing one correction, and the
  original record was gone - the recycle bin made that recoverable rather than
  right. The form on the leave screen doubles as the correction form, with the
  row it is editing marked below it. What a correction may not do is move a
  record across the line between a person's own leave and the instance's day
  off: the two answer to different permissions, and a form that could do it
  quietly would be a way around the one that refuses.
* **Days away can be recorded** (`/absence`,
  [ADR-0038](adr/0038-absence-is-its-own-record.md)). Holidays, sick days,
  parental leave and public holidays, as their own record rather than as a kind
  of time entry - an entry needs an assignment, so recording leave as time
  would mean a fake customer in every instance and leave appearing in every
  report grouped by customer, which is exactly the workaround people use today.
  A day away fills its share of the expected week, so a week off reads as a
  complete week instead of thirty-eight hours short, and the empty-day reminder
  and the unaccounted-time banner leave it alone: until now the application
  told people off for being on holiday. A public holiday is the instance's,
  recorded once by an administrator and counting for everybody.
* **A week is measured against a full one.** Nothing knew how much was enough:
  the week view showed a total with nothing to compare it against, and the
  submission screen checked for empty days but not for a short week. A full
  working week is now an instance setting with a personal override - part time
  is a property of the person, not the organisation - and the week banner reads
  "This week: 22h 30m of 40h 00m (17h 30m short)". An instance that would
  rather not put a figure on somebody's week sets it to zero and gets the bare
  total back. Stored in minutes, because 37.5 hours is the common week in
  several countries and hours would mean a float or a lie.
* **Presentation follows the person** (`/preferences`). The theme, the zone and
  the language have always been the account's. The hours the day pane covers,
  whether a clock reads 24-hour, how a date is written and where the navigation
  sits were the instance's and settable only by an administrator - so on a
  server with twenty people, one of them picked everybody's working hours, and
  somebody who starts at six read their day in a pane drawn for nine. Each is
  now personal, with "follow the instance" as the default, so nothing changes
  for anybody until they choose. The week's first day deliberately stays the
  instance's: it decides which Monday a timesheet period is keyed by
  ([ADR-0023](adr/0023-week-as-the-unit-of-approval.md)).
* **An entry says what it is worth, and what rounding did to it.** Every entry
  has carried a frozen billing snapshot since the money work, and none of it
  reached a screen: the most carefully computed number in the application was
  visible only in an export. The amount now appears on the entry, and where
  rounding moved the figure the billed duration appears beside it with the rule
  that produced it - an hour and seven minutes billed as an hour and a quarter
  is the figure a client queries, and the rule was stored on the entry
  precisely so that question could be answered.
* **Changing many entries at once.** Tick rows on the entries screen and move
  them to another assignment, add or remove a tag, or delete them. Re-tagging a
  week of misfiled time was thirty round trips through a correction form. Every
  change goes through the single-entry path that already exists rather than
  through SQL of its own, so the authorisation, the week lock, the weekend
  policy, the billing recomputation and the audit row are the ones already
  written and tested. A selection spanning a locked week changes the rest and
  reports what it would not change and why, rather than refusing the lot.
* **A summary report** (`/reports`): hours, billable hours and amount over any
  range, grouped by customer, project, assignment or person, with each group's
  share of the total and a link through to the entries behind it. The budget
  report beside it answers a different question - how much of a cap has been
  used - and the month view answers this one for a single month and a single
  person. It is built on the same entry search every listing uses rather than
  on SQL of its own, so the scope rules, the client narrowing and the money
  projection are the ones already enforced there; amounts are stripped in the
  service for somebody who may not see money rather than hidden by the
  template. A range holding more than one currency says so instead of printing
  a sum of kronor and euros.
* **A deletion can be undone** ([ADR-0037](adr/0037-deletion-is-recoverable.md)).
  Deleting a time entry, an expense, a tag, a routine or a set of contract
  terms moves it to **Recently deleted** rather than destroying it, in the same
  transaction that removes it, and restoring puts it back under its original
  id - so anything that referred to it still does. Child rows travel with the
  parent, which matters most for a tag: deleting one takes it off every entry
  carrying it across every project, and restoring puts all of those back.
  Restoring is checked against the timesheet lock exactly as a new entry is, so
  it cannot put hours into a week somebody has approved.
* **The confirmation before deleting now exists without JavaScript.** It never
  did: `hx-confirm` is a `window.confirm` in a script, so in a browser with
  script disabled - which this application otherwise supports throughout - a
  single click deleted, permanently. The script now reports that it asked, and
  a request arriving without that answer gets a page naming the record.
* **Search is in the top bar**, on every screen. Trigram search with a scan
  fallback and optional regular expressions has existed since
  [ADR-0029](adr/0029-searching-with-trigram-and-regexp.md), reachable from one
  filter box on one screen: the strongest way to find something in a long
  history was the hardest thing in the interface to find. A search from the bar
  covers every date rather than the entries screen's default last thirty days,
  because that default is invisible from the header and an empty result would
  look like an answer.
* **The month's week totals open their week too.** The week number at one end of
  the row was already a link; the total at the other end is the end people
  actually read, because the eye goes to the figure. Both ends of the row now
  lead to the same place, and the total is linked on an empty week as well -
  that is the week most worth opening, and a cell that is a target on some rows
  and not others is a worse target than one that always is.
* **Every date in the week grid opens its day.** A week is read to find the day
  something is wrong on, and the only way across was the date picker — which
  means typing a date that is already on the screen in front of you. The whole
  heading cell is the link, as the month's squares are, and its title gives the
  date spelled out with the day's total, since "Wed 18" is enough to click and
  not enough to be sure of. The submission review shares the grid and gains it
  too, where it matters more: that is the screen that tells you which day is
  short.
* **Four things can be looked at before they are acted on.** Each exists because
  the alternative is finding out afterwards:
  * **A week before submitting it** (`/week/review`): what will be submitted,
    and what is in the way. A locked or empty week and a missing receipt block
    the submission; an empty day, a flagged entry, a running timer, a pending
    proposal and a suspiciously long day are reported and do not. The figures
    beside them are the hours that will *not* be submitted, which is the one
    place a total deliberately counts unaccepted time.
  * **An export before downloading it** (`/export/preview`): the rows, the
    hours, the amount per currency and the breakdown per customer and project
    that an invoice is written from - over the whole filter rather than the
    fifty rows on screen, which is the discrepancy that made a download the
    first place anybody saw the figure they were about to quote. What the
    document leaves out is listed too: flagged, pending, running and
    not-billable time, counted separately rather than silently dropped.
  * **The document itself** (`/export/{format}/view`): the same report the
    download writes, served inline so a browser displays it instead of saving
    it. A layout, a title or a missing subtotal is noticed on screen rather
    than after it has been sent. A DOCX is a zip that no browser displays, so
    it is handed to the same extractor that previews an uploaded one and shown
    as the text it holds - and named `.txt`, because a browser told to save a
    `.docx` full of plain text writes a file no word processor opens.
  * **A backup before restoring it** (`/backup/preview`): when it was taken,
    what it covers, how many records of each kind, the hours they add up to,
    the period they span, the customers they belong to, and what makes the
    archive less than it appears - attachments it lists and does not carry, a
    format version from the future. A filename carries a timestamp and nothing
    else, and a partial backup restored in the belief that it was complete
    looks exactly like a complete one afterwards. Reading an archive off the
    server is gated on administration rather than on the backup check, which a
    member with no project memberships passes.

### Fixed

* **The form decided whether time was chargeable, and the assignment did not.**
  An assignment carries a billable default - the internal one somebody books
  Friday afternoon's admin to is deliberately not billable - and the timer and
  quick-add have always honoured it. The manual form did not: its checkbox was
  ticked unconditionally in the markup, so time recorded against a
  non-billable assignment arrived chargeable and reached the Amount column of
  a client's export that way. The same hour recorded two ways got two answers.
  The decision is the service's now, which has the assignment in hand; the
  form's only job is to say whether anybody expressed an opinion, since an
  unticked box and a box nobody looked at arrive identically. With JavaScript
  the box follows the assignment as it is chosen, so the default is visible
  before the entry is saved rather than a surprise afterwards; without it, the
  assignment simply answers. A new routine follows its assignment the same way;
  the correction form still states its own value, because editing an entry is a
  statement about that entry.
* **Nothing recorded read as "0s"**, which in a Billable column whose other
  rows say "52h 30m" looks like a stopwatch somebody left running. Zero is
  written in the units of its column now. Seconds are still shown for a
  duration that genuinely is seconds, such as a timer a moment after it was
  started.
* **A member was sent the billing snapshot on every entry they read.** The
  rate, the amount, the currency and the rounding rule are frozen onto each
  entry when it is billed ([ADR-0014](adr/0014-exact-money-and-duration.md)),
  which makes them the most commercially sensitive thing an entry carries, and
  they left the service on every read. Nothing had gone wrong on screen,
  because no template printed them - the only thing between somebody who may
  not see money and the rate their colleague's hour is sold at was a page that
  had never been asked to show it. They are removed in the service now, as the
  client projection's fields already were, which is what made it safe to show
  the amount at all.
* **The navigation was starving itself.** Making the bar wrap left `.mainnav`
  with `flex: 1`, so it took whatever the search box and the right-hand cluster
  did not want: 149px for twelve links at 1000px wide, wrapped onto seven rows,
  with a 1024px laptop worse off than a 768px tablet. A minimum width inverts
  it - the chrome wraps below the navigation instead - taking 1024px from 248px
  of header to 128px and 1280px from 133px to 94px. A phone also loses the
  clock and the date from the bar, and the mark shares its row with the search
  field.
* **Fourteen navigation links in one flat list** were back to two rows on a
  1024px laptop and read as a wall: the day's screens and the instance's
  settings had the same weight, so neither was findable at a glance. They are
  two tiers now - the daily screens, then what is set up once or consulted
  occasionally, drawn quieter and separated by a rule, a vertical one across
  the top and a horizontal one down the left rail. Grouping is normally paid
  for in space, and this one is not: two flex containers cannot share a line,
  which cost a whole row on a phone (231px over four rows), so below 700px the
  groups are dissolved with `display: contents` and hand their links straight
  back to the bar - 198px over three rows, against 201px for the flat list it
  replaced, and two pixels narrower on every desktop width. Every link stays
  present, focusable and in the same order: a disclosure would have hidden half
  the navigation from the keyboard on exactly the screens where space is
  tightest.
* **The entries table crushed the column carrying the words**, stacking a
  customer and project four lines deep while the duration beside them sat half
  empty. Tighter cells on a narrow screen, and the path clipped to one line
  with the whole of it one tap away on the entry's own screen.
* **A new instance taught nothing and offered three controls that could only
  fail.** The quick-add box carried a worked example naming a customer and a
  project that did not exist, so the first thing anybody typed came back "could
  not read that: no assignment matched" - true about the parser, useless about
  the situation. Beside it sat copy-yesterday with no yesterday to copy, and a
  manual entry form with an empty assignment list. The screen now says what is
  missing, links to where a customer is created and to the setup guide that was
  already written for this moment and reachable only by knowing it was there,
  and the three dead controls appear once there is a catalogue to use them on.
* **Every instance was grey.** Customers and projects defaulted to the neutral
  palette key, so the seven colours - contrast-tested in eight themes, and
  carried by the chips, the week grid, the month calendar and every timeline
  block - showed one colour until somebody set each customer by hand. Customers
  now take the next colour in the palette as they are created, and a project
  takes its customer's, so everything under one customer reads as one colour.
* **Billable time was marked with a euro sign** whatever the currency, so every
  billable row of a Swedish instance was stamped with a currency it has never
  used. It is the generic currency sign now, which is the one that means
  "money, unspecified" - which is what the column was always saying.
* **The day pane reserved a screen of ruled hours for a day with nothing on
  it**, which on a new instance, where every day is empty, was most of the
  first screen anybody saw. An empty day collapses to its sentence. The
  timeline blocks also stopped repeating the note printed in the table below
  them: the pane is a picture of the shape of the day, and the table is the
  list.
* **The interface was not responsive, on any screen, at any size below a large
  laptop.** DESIGN.md has claimed it since the first draft. The top bar was a
  flex row with no wrap holding thirteen navigation links, two pickers, a
  clock, a date and a name, so it ran off the side and took the page's
  horizontal scrollbar with it: 374px of overflow on a 390px phone, 558px at
  768, 302px at 1024 and still 46px at 1280, where it clipped the signed-in
  name. The bar and every other row of controls that cannot fit a phone - the
  date navigation, the export formats - now wrap, and the navigation wraps
  rather than collapsing behind a disclosure so that no link stops being
  focusable on a small screen.

  Wide tables were the other half. Each is now in a scroll container, and the
  container declares paint containment: `overflow-x` alone clips the table
  visually while Chromium still propagates its layout overflow to the root, so
  the page scrolled sideways behind a table that looked correctly contained.
  Measured across fifteen screens at five widths from 360px up, nothing scrolls
  sideways any more.
* **The spring theme's green was below AA as text** - 4.07:1 on a card and
  3.77:1 on the page, in the one theme whose whole character is green and which
  therefore makes that colour the likeliest to be chosen. Found by the new
  weekend contrast test, which is the first check in this tree to hold the
  entity palette to AA *as text* rather than only as a tint behind text.
  Darkened one token; nothing else moved.
* **A manager could administer the instance**, which the role table has never
  said they may: add an account and set its role, rewrite the instance settings,
  take a backup carrying every customer's negotiated rates, and delete a tag off
  entries on projects they have nothing to do with. Their authority is bounded
  by project membership, and those four resources name no project — so the bound
  let them through, exactly as it did for the records fixed above. They are now
  named as the instance's own and refused for administration alone: a manager
  still views, records and approves across them, still administers the customers
  and projects they are a member of, and still changes their own preferences,
  which is an update of their own user record rather than administration of
  anything ([ADR-0008](adr/0008-rbac-model.md)).

  The navigation needed a second question to match: "may you administer the
  catalogue" draws the catalogue's controls and a manager passes it, while "may
  you administer the instance" offers the tag editor and the user list and they
  do not. The role sweep over the rendered navigation now walks a manager too,
  which is what caught the two links left pointing at refusals.
* **A member read every customer's rate and every project's budget off the
  catalogue screen**, beside create, edit and archive controls they cannot
  submit. The only narrowing that existed was the client's, and nothing applied
  it to anybody else — while ADR-0008's role table gives a member "own rates
  only". The screen stays theirs, because reading the catalogue is in the role
  and it is where a favourite is marked, but the figures are removed from the
  value before it leaves the service and the administrative controls are left
  out of the page. Who may see money is asked of the authoriser rather than
  written as a role test, so the answer comes from the table rather than from a
  second copy of it. Assignments had never been narrowed for any role, and an
  assignment's rate is the most specific of the three — it overrides the
  project's, which overrides the customer's.
* **The tag vocabulary was the whole instance's**, names and counts, to anybody
  with an account. A tag is created by being used, so the vocabulary describes
  the work it labels: "globex-escalation" with forty entries behind it is a
  sentence about somebody else's engagement. It is scoped like the entries
  listing now, so the labels a filter offers are the labels it can match and a
  tag's count agrees with the rows behind it. The administrative listing stays
  whole, since tidying a vocabulary means seeing all of it.
* **A member with no project memberships could record time and then not see
  it.** `scopeFor` fills `OwnUserID` and documents "member — the projects they
  are a member of, plus their own records"; the SQL never rendered it, so an
  empty project list became `1 = 0` and the hour they had just recorded was
  absent from the listing, the day and the week. ADR-0008 says every new and
  every SSO-provisioned account starts exactly there, seeing "their own (empty)
  timesheet". The own-records dimension is now a column each query names
  explicitly, including as "": a member's timesheet includes the hour they
  recorded off-project, and a project's budget does not appear to them because
  of it.
* **The navigation offered a member two links that refuse them**, the tag editor
  and the user list. Its own comment states the rule — "offering a link whose
  only outcome is a refusal is a worse answer than not offering it" — and it had
  only ever been applied to a client. A sweep now walks the rendered navigation
  for each role and follows every link.
* **Nine screens were reachable by a client because nothing asked.** The
  navigation has never offered them more than the entries listing and the guide,
  and its own comment says that presentation is never the enforcement — for
  these it was the only thing there, and typing the URL reached them
  ([ADR-0008](adr/0008-rbac-model.md)).

  Four were dead forms for recording time a client does not record (`/routines`,
  `/move`, `/import`, `/calendar`), as was the expenses screen, which lists the
  acting user's own claims and is therefore empty for them. Those now send a
  client to their listing, as the day, week and month already did. The rest were
  disclosures: `/tags` listed the whole instance's vocabulary, and tag names
  carry other customers' work in them — which is exactly why the projection
  strips tags from a client's entries, so the screen said the opposite of the
  projection, and so did the correction form's datalist. `/settings` asked
  nothing at all and carries the instance's default hourly rate, which any
  member could read there. And `/attachments/{id}` served a receipt in full to
  anybody who could view the record it hung on, against the projection's own
  stated premise — it drops the attachment count because "a client cannot fetch
  an attachment", and they could.
* **Four edit forms were authorised as reads.** The entry, customer, project and
  assignment forms loaded their record with a view check while the save they
  submit to requires update or manage. So a client was handed an assignment's
  negotiated hourly rate and a project's budget typed into form fields, and a
  member on the project got the same — the figures the projection removes from
  those very records elsewhere. A form cannot be narrowed instead: it writes its
  fields back on save, so narrowing it would write the narrowing into the
  record. The check is what had to change.

  A sweep now walks the route table and requires a decided answer for every GET
  a client makes, so a screen added later cannot be reachable merely because no
  handler thought to ask.
* **Three reads were not scoped by project membership**, so a member could read
  a record from a project they are not on by its id — another user's time entry
  with its note and billing snapshot, any customer with its negotiated rate, or
  the audit trail of any record of any type, which carries the values each
  change moved between. One cause: `requireMembership` permits a resource that
  names no project, which is right for one that genuinely has none (the instance
  settings, a user account), and `entryResource` built a time entry without one,
  so the question was answered as though it had been asked about a global
  setting. Ids are sequential; the listings were never affected, because they go
  through `effectiveScope` and are narrowed there, which is why this appeared on
  no screen that shows a list ([ADR-0008](adr/0008-rbac-model.md)).

  The resources now say where they sit, a customer — which has no single
  project — is scoped by membership of any of its projects, and a named record
  of a project-scoped type that says nothing about where it sits is refused
  rather than permitted, so the next omission of this kind fails closed. The
  audit trail resolves its own subject and asks the question that reading the
  subject asks; the history of a deleted record, which deliberately outlives it,
  is left to whoever administers the instance. A failing membership lookup is an
  error rather than a refusal, since a refusal reaches the caller as "not found"
  and a database that is merely unreachable should not read as data loss.
* **A client's access was checked against any customer rather than their own.**
  The authoriser asked only that the resource name *a* customer; it was correct
  because every call site happened to pass the acting client's own id, which is
  one call site away from being wrong. One of the role matrix's own cases said
  "client cannot read another customer" and expected that it could.
* **Every amount was parsed as having two decimal places**, whatever the
  currency, and a currency code is validated as any three letters — so an
  instance invoicing in JPY, KRW, ISK or CLP held every amount, every rate and
  every budget at a hundred times its value, with the arithmetic correct
  throughout and nothing in the application disagreeing with itself. The
  exponent is the currency's own now, in one function that parsing and rendering
  both read ([ADR-0014](adr/0014-exact-money-and-duration.md)). A yen is written
  and read as a whole number, a Kuwaiti dinar to three places, and what is
  written can be typed back in every currency. (Pre-release only: there is no
  released version whose stored amounts this reinterprets.)
* **Copying a day onto itself doubled it.** A copy adds to the target rather
  than replacing it — deliberately, since replacing would silently delete work —
  which is what made this destructive in the quiet way: every row twice, the
  day's total twice what was worked, and nothing saying so. The form has a "copy
  from" field, so typing today's date into it was all it took. `CopyWeek` had
  refused the same thing all along.
* **Restoring a bare `.json` backup said nothing about the attachments it could
  not carry**, although the field's own comment promised it "reports rather than
  hides" them: the reporting lived in the archive path, which is reached only
  when there are files to read. It now names them — a handful, then a count —
  so a missing receipt is known at the restore rather than discovered by opening
  a billed expense.
* **Two of the four decisions that take a typed reason did not bound its
  length**: declining an expense and reopening an approved week, where declining
  a time entry and rejecting a week did. The reason is stored, shown, audited and
  exported. One check now, counting characters rather than bytes, because that
  is what its message says.
* **A timer clamped for a backwards clock was not flagged**, though the comment
  on the clamp said "clamp and flag it for a human instead". A zero-second entry
  on a day somebody worked is not a plausible record, and the clamp made it look
  like one. It is flagged now, excluded from totals until somebody corrects it,
  and the trail records that the interval was clamped rather than merely long —
  the two need different corrections.
* **A client was refused outright from `/week` and redirected from `/today` and
  `/month`**, because the redirect was four lines copied twice rather than one
  helper: a client following a week link from anywhere got a bare "not
  permitted" where the other two links took them somewhere useful. Every screen
  about somebody's own timesheet answers the same way now. The administrative
  screens still refuse, which is right — they have no client equivalent to be
  sent to.
* **The upload allow-list matched the text/plain family by prefix**, so
  "text/plainish" passed, and two of its keys carried a charset parameter, which
  made the lookup miss for the same type sniffed without one — "text/csv" alone
  was refused outright. Matched on the media type now, parameters cut and case
  folded.
* **Swedish weekday names were capitalised**, against the date formatter's own
  comment that Swedish orthography requires lower case. Every long date on every
  Swedish screen was written wrong, as were the weekday list in the routine
  editor and the week-start option in settings.
* **The backup screen was open to a member with no project memberships.** It
  asked whether the caller may view time entries, which such a member may. What
  they could take was narrowed by their own scope, so it was a weak gate rather
  than a disclosure — until the preview of a stored archive, narrowed by nobody,
  made the difference matter. Every read of the backup directory is
  administrative now.
* **A backup described its own scope by database id and by the wrong day.** It
  said "customer 1", which is no answer to "which backup is this" and is not
  even the same number in the instance the file would be restored into; it now
  names the customer and the project from the catalogue the backup itself
  carries, falling back to the id only for a record the file does not hold. And
  it reported the exclusive end of its range, so a backup of March described
  itself as running "to 2026-04-01" - a day it does not contain. The stored
  bound is unchanged, so anything comparing it against an entry's date still
  gets the right answer.
* **A client could not use the application at all.** `GetUser`, the query that
  resolves the acting user on every request, did not select
  `client_customer_id`. Every client arrived with a customer of zero, which the
  authoriser reads as "scoped to no customer", so the role could sign in and
  then be refused every screen. One column, and the entire role.
* **A client could download a backup**, which carries the catalogue whole -
  including the customer's negotiated hourly rate. The check asked whether the
  actor may view their customer's time, which a client may; that is not the
  same question. Backups are now refused to the role, before the response is
  committed to, so it is a refusal rather than a 200 carrying an empty file.
* **A client could open the catalogue screen**, which showed that same rate in
  a table beside forms they could not submit. The administrative screens refuse
  the role, and the catalogue values are narrowed too - rate, notes, rounding
  rule and budget are removed from what a client receives.

* **Exports were silently truncated at 1000 entries.** The Entries screen capped
  its rows at a thousand, that cap was part of the filter, and the export handler
  built its download from the same filter — so any range with more entries than
  the cap lost the rest, oldest first, in a file somebody was about to invoice
  from. Worse, the amount lost depended on which page of the screen they were
  looking at. An export now covers everything the filter matches, whatever the
  screen is showing.
* **A tag lookup could exceed SQLite's bound-parameter limit.** Every entry id in
  the lookup is a parameter, and the whole statement is rejected past the
  ceiling — so the symptom is a 500 on a download, not a missing tag. It had been
  hidden by the export truncation above: the screen's thousand-row cap was, by
  accident, a cap on the query. The lookup batches now.
* **Every screen took about 300 ms against a realistic database**, where the
  budget is 100. Three queries on the page shell each walked every entry the user
  had, and each had an index that should have prevented it
  ([ADR-0032](adr/0032-measured-before-tuned.md)): a partial index the planner
  declined in favour of a broader one, a predicate that did not match the partial
  index it was written for, and `date()` wrapped around an indexed column, which
  makes a condition no index can answer. The day view is now 27 ms, the week
  view 32 ms, timer start/stop 28 ms — down from 365, 350 and 303.
  `ANALYZE` was tried and rejected: it made one query 230× faster and another 3×
  slower in the same run.
* **The inbox badge built the inbox.** A number shown on every screen was
  fetching every pending entry with its assignment, project, customer, both users
  and an attachment count. It is a count query now.
* **`make test-perf` passed with nothing behind it.** The target ran
  `-run TestPerf` and no test of that name existed, so it exited 0 in silence
  while TEST.md claimed ASR-012 was proved by it. The suite now exists, measures
  through the HTTP handler, logs every figure, and asserts the budgets.
* **An encrypted archive was structurally perfect and no other archiver could
  open it.** The general-purpose "encrypted" flag bit was never set, so every
  real tool handed the ciphertext straight to its inflater and failed with a
  decompression error. Nothing testable against our own reader could see it —
  found by opening an archive in another implementation, which is now a release
  step rather than a nicety.
* **No TIFF could ever be uploaded.** `image/tiff` was on the accepted list, but
  Go's content sniffer implements the WHATWG list and has no TIFF rule, so a TIFF
  arrived as `application/octet-stream` — which the same list explicitly refuses.
  Pre-2007 `.doc` and `.xls` were unreachable for the same reason. The allow-list
  said one thing and the code did another.
* **Every attachment in a backup lost its file extension.** A guard meant to keep
  path separators out of an archive entry name passed `".."` to `ContainsAny`,
  which matches the dot in every extension.
* **A downloaded export could cover more than the screen it was taken from.** The
  links were assembled by hand once per format and carried the customer but not
  the tags, the kind or the search query. They are built once now, from the same
  struct the screen was rendered with.
* **Expenses were backed up and never restored.** `RestoreResult` had a field for
  them and nothing filled it.
* **The day pane could claim a full day was empty.** With a fixed window and every
  entry outside it, the empty state was rendered without asking whether anything
  had been pushed out.

* **Two themes were below WCAG AA on text, and nothing was checking.** The
  contrast test only ever examined the theme named for contrast; the sand
  accent was 4.29:1 as link text and the spring accent 3.77:1 as link text and
  4.07:1 under the white text of a primary button. Both are corrected by
  darkening one token each, and every theme is now held to AA on text by test.
  Found while adding the terminal theme — looking at a colour is not a way of
  measuring it, which is the whole argument for computing this.
* **The light theme's colours were never actually tested.** `themeBlock` looked
  for a `[data-theme]` block and the default theme is declared on `:root`, so it
  returned nothing and the callers skipped it — one of them with a comment
  claiming it was covered elsewhere. It now knows about `:root`, and a theme
  that is offered but undefined is an error rather than a silent skip.
* **A migration wrote timestamps the application could not read.** The carry-over
  in 0007 used SQLite's `datetime()`, which separates the date and time with a
  space where every timestamp here is RFC 3339. No test on a fresh database
  could see it, because a fresh database has nothing to carry over. Migrations
  can now be applied up to a version so an upgrade with real rows in it is
  testable, and a content check rejects `datetime()` in any migration.
* **The header clock showed `--:--:--` and never updated.** Three defects, one
  symptom. The value was a placeholder for JavaScript to replace, so a script
  that never ran, one that failed before reaching it, and a broken clock were
  indistinguishable and all silent — the time is now rendered by the server, so
  the worst case is a stale clock rather than a visibly broken one, and it works
  with no script at all. It read the *browser's* zone while every other time on
  the page used the user's. And `init()` ran seven features in sequence with no
  isolation, so the first to throw silently disabled the six after it; the clock
  was second, which made almost any early fault produce exactly this symptom.
  Each feature now starts independently and a failure is logged.
* **The inbox returned 500 as soon as it held a proposal.** A custom template
  function named `index` shadowed the Go template builtin, so an ordinary map
  lookup failed with "wrong type for value; expected []int64" — an error that
  says nothing about the cause. The expenses screen would have done the same.
  Renamed to `nth`; both screens have regression tests that keep a row on the
  page, since the fault only appears when there is one.
* **The service layer kept its own copy of the time-entry insert and update.**
  The copies had already drifted — the transactional update never wrote
  `time_zone` — and a newly added column was written by one and not the other,
  so a field the application believed it was storing was not stored at all.
  There is now one statement each, in the store, with the service calling the
  transactional form.
* **Editing an entry was implemented but unreachable.** The service, the routes
  and the form all existed; no screen ever rendered a link to any of them, so
  the only way in was to type a URL. Rows on the day and entries screens now
  carry an edit control, and a regression test asserts the link rather than the
  handler - the handler was never the broken part.
* **A completed form was rejected as empty.** Creating a customer through the
  browser failed with "customer name is required" even with every field filled
  in. `fetch(FormData)` sends `multipart/form-data`; `r.ParseForm` does not parse
  a multipart body but *does* set `r.Form`, so the later `r.FormValue` never fell
  back to the multipart parser and every field arrived empty. Form decoding now
  goes through one helper that picks the parser from the content type, and the
  client sends URL-encoded bodies so the JavaScript and no-JavaScript paths are
  handled by identical code. Covered by a regression test that submits the same
  form in both encodings.

### Added

* **A terminal theme**: green phosphor on near-black, monospace throughout,
  square corners, a faint glow and static scan lines, and a blinking block
  cursor on the running-timer clock — the one genuinely live thing on the
  screen, which is where a terminal would have put it. It is the only theme
  that changes the typeface, deliberately: green-on-black in a proportional
  face is a dark theme with an unusual accent, not a terminal. The glow and
  scan lines are removed under `prefers-contrast: more` and
  `prefers-reduced-transparency`, and the cursor stops blinking under
  `prefers-reduced-motion`. The entity palette stays a palette — a phosphor
  tube could not have shown seven colours, but a timesheet that cannot tell one
  customer from another is a worse anachronism than a colour CRT.
* **Contract terms are dated, and attach to a project as well as a customer.**
  ADR-0024 named two costs it was accepting — no history, one set of terms per
  customer — and both have now been asked for. A revision records when it takes
  effect and why; the terms that price an entry are the latest in force on the
  day that entry belongs to, with a project's laid over its customer's field by
  field. A project that differs only in overtime says only that. Backdating an
  entry into an earlier contract period now prices it at that period's
  agreement. See [ADR-0026](adr/0026-dated-contract-terms.md).
* **Tags.** The tables have existed since the first migration and never held a
  row: quick-add parsed `#travel` out of the line and threw it away, which made
  the sigil a way of deleting a word from your own note. Tags now persist,
  normalise (`#Travel` and `travel` are one tag), filter, appear on rows linking
  to themselves, and reach the exports. They are created by use — a labelling
  system that has to be set up first does not get used.
* **Search**, over the note, assignment, project, customer and tags. Three
  mechanisms, chosen per query and named on screen: a trigram full-text index
  for ordinary substring search (`redir` finds `login redirect`, which a
  word-boundary index cannot); a scan for queries too short to trigram, which
  the index would answer with silence rather than everything; and regular
  expressions on request, RE2 so a pathological pattern cannot hang the process.
  The query is always literal — a user typing `C++` means those characters.
  See [ADR-0029](adr/0029-searching-with-trigram-and-regexp.md).
* **Copy a day or a week.** Times of day, tags and kinds come across, so a
  copied day looks like the day it came from; a week copy aligns day for day.
  Amounts are priced afresh, because the target may fall in a different contract
  period. Running timers are skipped — one has no length yet.
* **Routines**: lunch, the stand-up, Friday admin. A template, not a scheduler.
  The day view offers what is due and a person clicks it; nothing is created by
  the passage of time, because an entry created because the calendar said
  Tuesday is an hour nobody worked and it reaches an invoice looking exactly
  like the forty around it. See
  [ADR-0027](adr/0027-routines-are-offered-not-fired.md).
* **Calendar import** from Outlook, Google Calendar or any iCalendar export.
  The format is the easy half; a calendar also contains cancelled meetings,
  declined meetings, public holidays and blocks somebody made to protect an
  afternoon. Every event is listed in a preview that writes nothing, with the
  ones that are not work shown as such **by name** — a count is not enough,
  because somebody has to be able to see that the missing hour was a meeting
  they declined. Matching produces one candidate or none, never a guess.
  See [ADR-0028](adr/0028-calendar-import-is-a-conversation.md).
* **A day timeline** with drag to move and drag-the-edge to resize. Overlapping
  work sits side by side in lanes rather than one block hiding another, which is
  the whole reason it is worth drawing in an application that allows concurrent
  timers. Positions are CSS grid slots chosen by the server, not inline styles:
  the content security policy forbids those, and weakening it for geometry would
  weaken it for everything. Every block also carries a plain time-and-length
  form, so the whole view works with no JavaScript at all.
* **One-click starts** ordered by favourites first, then what has been used most
  in the last six weeks — frequency before recency, because a list that
  reshuffles after every entry is one nobody builds muscle memory for.
* **"Switch to X"**, which stops what is running and starts one thing in a
  single action. Concurrent timers remain the model for genuinely parallel work;
  this is the one-click version of "and now instead", which as stop-then-start
  leaves a gap if somebody is interrupted between the two clicks.
* **Customer contract terms: overtime, travel time and reimbursement.** Overtime
  and travel are a *kind* on the entry, chosen by the person; the customer's
  rules say what each is worth. Nothing is reclassified automatically — whether
  an hour counts as overtime is a contractual judgement, and a threshold that is
  exceeded produces a notice on the week view rather than a rate nobody agreed
  to. Travel a customer does not pay for is its own state, not a zero rate: the
  time is recorded in full and carries no amount. Reimbursement covers a default
  markup, mileage per kilometre and per diem per day — a quantity is priced from
  the customer's rate, with the working shown on the claim — and a receipt
  threshold enforced when the week is submitted. The kind reaches CSV, JSON, PDF
  and DOCX, because a line billed at one and a half times the base rate has to
  say why on the document carrying the figure. See
  [ADR-0024](adr/0024-customer-rate-rules.md).
* **An approval status report**, per person per week. The queue answers "what is
  waiting for me"; this answers "who has not submitted", which no queue can show
  because a submission that was never made has no row. Weeks with time recorded
  and nothing handed in are marked; weeks nobody worked stay blank, so the cells
  that matter are not buried. Scoped like everything else: without the manage
  permission it is your own weeks.
* **A task-oriented guide** at `/guide`, alongside the per-screen help. Ten
  how-tos in numbered steps — recording time, fixing an entry, moving time,
  **recording time for a colleague**, submitting a week, approving one, expenses,
  exporting, backup, and setting up customers and contract terms. It exists
  because per-screen help cannot reach somebody who does not yet know which
  screen they need, which is exactly the position of anyone asked to put a
  colleague's hours in. Catalogue content, so translated and escaped like the
  rest; topics that cannot apply in the running mode are not offered. See
  [ADR-0025](adr/0025-task-oriented-guide.md).
* **Weekly submit and approve.** A person declares a week finished; a manager
  accepts it or sends it back with a reason; an approved week can be reopened,
  deliberately and audibly. Submitting locks the week - creating, editing,
  moving or deleting time in it is refused, as is starting a timer inside it or
  stopping one into it - and **an administrator is not exempt**, because a lock
  the most privileged user walks through is not a lock. Nobody decides on their
  own timesheet whatever their role, and the single-user build refuses the
  action outright rather than offering a control that means nothing. Enforcement
  is one function that every mutation calls; the tests prove that disabling it
  fails every one of those paths. See
  [ADR-0023](adr/0023-week-as-the-unit-of-approval.md).
* **Correcting an entry that is already recorded.** A screen of its own for the
  mistake this exists to fix: eight minutes typed where eight hours were meant.
  The duration is shown in the notation it accepts (`8m`, `8h`, `1h 30m`) beside
  the day and the start time, so a wrong value is legible as wrong. The end-time
  field is deliberately left empty: an end time takes precedence over a
  duration, so a prefilled one would silently discard the correction just typed.
  Every change is audited with the previous value.
* **PDF and DOCX export**, both generated in-process. The PDF writer is
  hand-written against the standard 14 fonts; its cross-reference table is
  verified by an independent parse in the tests, which is what a strict reader
  checks. DOCX is OOXML written into a zip with the standard library.
* **Attachments** on time entries and expenses: a content-addressed blob store
  (identical files stored once), uploads size-capped and type-sniffed rather
  than trusted, SVG refused as script-capable, the extension required to agree
  with the content, and every byte served through an authorising handler.
  Pasting an image from the clipboard attaches it, through the same endpoint and
  the same checks as a file input.
* **Expenses**, keeping billable and reimbursable as independent questions
  throughout, with markup on the billable side only and the billed amount frozen
  when recorded.
* **Proxy entries**, completing the consent workflow: time proposed for a
  colleague counts for nothing until they accept it, only the subject can
  decide, a rejection is kept with its reason, and overlapping proposals are
  flagged.
* **CSV import of hours** — previews every row with its problems and writes
  nothing, then imports all or none ([ADR-0022](adr/0022-two-pass-csv-import.md)).
  Ambiguous dates are refused rather than guessed.
* **Backup and restore** as a single JSON file, whole or partial by customer,
  project or date range, merging rather than replacing so a mistaken restore
  cannot lose data, with optional scheduled backups
  ([ADR-0021](adr/0021-json-backups-that-merge.md)).
* **A YAML configuration file**, found automatically or named with `--config`,
  plus `--verbose` and `--debug`.
* **Minimum 2h/4h/8h rounding presets**, alongside the increment rules.
* **Editable customers, projects and assignments**, one-click favourites, and
  **moving time between assignments** — across projects and customers — with the
  billing snapshot recomputed from the target and the move recorded in the audit
  trail.
* **Rate inheritance from the customer** when neither the assignment nor the
  project sets one.
* **Administrator toggles** for the header clock and the current date.
* **Regression tests** for every defect that reached a running build, and
  `make coverage-check` with per-package floors, wired into `make check`.

* **HTTPS, certificate scripts and platform hardening.**
  * TLS terminated by the application itself (`--tls-cert`, `--tls-key`), with a
    TLS 1.2 floor and 1.2 suites restricted to AEAD constructions with forward
    secrecy. An optional listener redirects plain HTTP with a 308. HSTS
    available but off by default, because it is hard to undo.
  * Server mode refuses to bind a non-loopback address without TLS, an upstream
    TLS declaration, or an explicit `--allow-insecure`. A group- or
    world-readable private key is refused with a message saying how to fix it.
  * `scripts/gen-cert.sh` and `gen-cert.ps1` generate ECDSA P-256 certificates
    with proper SANs and constrained key usage, self-signed or from a local CA.
  * **Landlock** self-sandboxing on Linux (`--hardening=auto|enforce`),
    implemented against the raw syscalls and trimmed to the kernel's ABI
    version. Off by default; the shipped systemd unit enables it.
  * `deploy/` carries a hardened systemd unit, an AppArmor profile, an SELinux
    policy module, a launchd job with a `sandbox-exec` profile, and a Windows
    service installer using a virtual account with a restricted token.
  * `scripts/harden-check.sh` reports what is actually active for a running
    instance.

* **Internationalisation, with Swedish.**
  * Embedded JSON message catalogues, resolved entirely on the server so the
    correct language and `lang` attribute are present in the first byte.
  * Localisation beyond strings: Swedish renders `1 234,50` and `1 tim 30 min`
    where English renders `1,234.50` and `1h 30m`, with locale-aware dates,
    weekday and month names, and money.
  * Language chosen from the user's stored preference, then `Accept-Language`
    with quality values parsed properly, then English.
  * A parity test fails the build when a catalogue lacks a key, and every screen
    is rendered in every language and scanned for leaked keys.

* **Accessibility.**
  * A skip link, labelled landmarks, `aria-current` on the current page, an
    accessible name on every form control, `aria-live` on the totals, and text
    alternatives wherever colour or an icon carries meaning.
  * The high-contrast theme is verified against WCAG 2.1 AA by computing real
    contrast ratios from the stylesheet — and the contrast maths is itself
    checked against known reference points.

* **Context-sensitive help.**
  * Each screen has its own help topics, translated like everything else,
    covering the behaviours that are deliberate but surprising: overlapping
    timers, the two totals, the quick-add parser's refusal to guess, frozen
    rates.
  * A real link, so it works without JavaScript; with script it loads into a
    panel that manages focus in both directions.

* **Server mode** (layer 2 of [MVP_PLAN.md](MVP_PLAN.md)). `--mode=server` now
  runs a real multi-user service.
  * **Local accounts** with Argon2id hashing (OWASP parameters, stored inside the
    hash so they can be raised later and upgraded transparently on next login),
    constant-time verification, and a uniform failure response so the login form
    cannot be used to discover which accounts exist.
  * **OIDC single sign-on** — Authorization Code with PKCE, `state` and `nonce`
    verified, ID token signature checked against the provider's JWKS with an
    RS256 allow-list, issuer, audience and expiry validated. Accounts link on the
    immutable `sub` claim, never on email.
  * **Server-side sessions** with an opaque cookie whose SHA-256 is what gets
    stored, `HttpOnly`/`Secure`/`SameSite=Lax`, host-only, idle *and* absolute
    lifetimes, and immediate revocation on sign-out, password change, role change
    or account disablement.
  * **CSRF protection** on every unsafe request, with the token bound to the
    session and carried both as a hidden field and a header, so the
    no-JavaScript path is protected too.
  * **Login rate limiting** per account *and* per source address, with capped
    exponential backoff.
  * **RBAC**: admin, manager, member and client, scoped by project membership,
    enforced at one point in the service layer and covered by an exhaustive
    role × action × scope test matrix.
  * **Scoped listing queries** ([ADR-0016](adr/0016-scoped-listing-queries.md)) —
    the store offers no unscoped list, and the empty scope renders as "match
    nothing", so a forgotten scope shows an empty screen rather than everyone's
    data.
  * **rsyslog forwarding** in RFC 5424 through a bounded non-blocking queue, so a
    dead collector can never block or fail a user's request; drops are counted.
  * **Per-person project rates**, the level between the assignment and the
    project in rate resolution.
  * **Users screen** for accounts, roles and project access, and a first-admin
    bootstrap that refuses once any account exists.

* **Working local-mode application** (layer 1 of [MVP_PLAN.md](MVP_PLAN.md)).
  `bin/timetracker` starts, migrates its own database, and serves the UI on
  loopback with no configuration.
  * **Domain layer** — `Money` as integer minor units with currency checking,
    duration parsing (`1.5`, `1h30`, `90m`, `1:30`), rounding rules applied at
    one documented point, entity types and validation, interval union
    arithmetic.
  * **Storage** — SQLite through the pure-Go driver with WAL, foreign keys and a
    single write connection; embedded forward-only migrations with checksum
    verification, a newer-schema guard and a pre-migration backup.
  * **Service layer** — the single enforcement point: every method consults the
    authoriser, every mutation writes its audit row inside the same transaction
    as the change.
  * **Concurrent timers** — any number may run at once; overlapping intervals
    are recorded and reported, never auto-split. Stopping is idempotent, and a
    timer past the configured maximum is flagged for review rather than billed.
  * **Totals** — summed and elapsed reported side by side wherever entries can
    overlap, with the overlap stated explicitly.
  * **Billing** — layered rate resolution (assignment → project → customer →
    instance default) with the resolved rate and applied rounding rule stored on
    the entry, so a later rate change cannot rewrite an invoiced amount.
  * **Screens** — Today (timeline, gaps, quick add, one-click start), Week
    (assignment × day grid), Entries (filterable, the basis of every export),
    Admin (customers, projects, assignments with colours and icons).
  * **Quick add** — `2h acme/migration fixed the login redirect #travel`, with
    ambiguity reported rather than guessed.
  * **Gap detection** — unaccounted stretches surfaced on the day view as
    prompts, never filled in automatically.
  * **Seven themes** — light, dark, gold, sand, spring, autumn and high
    contrast, as redefinitions of one semantic token set, applied server-side
    before first paint.
  * **Exports** — CSV (UTF-8 with BOM so Excel reads it correctly) and JSON
    against a versioned schema, both rendered from one `Report` value so they
    cannot disagree.
  * **Keyboard shortcuts**, live client-side timer clocks, and a background
    submit layer, all degrading to plain form posts without JavaScript.
* **Tests** — domain, store, service, HTTP and architecture suites, including a
  test that fails the build if `internal/web` ever imports `internal/store`, and
  one that checks every theme defines every semantic token.

* **Documentation set.** `MVP_PLAN.md`, `DESIGN.md`, `ARCHITECTURE.md`, `TEST.md`,
  `SECURITY.md` and this changelog.
* **Architecturally Significant Requirements register** ([ASR.md](ASR.md)) — 14
  requirements, each with a quality attribute, an objective fit criterion, a
  rationale and the ADRs that realise it.
* **Architecture Decision Records** ([adr/](adr/README.md)) — 15 accepted records
  with an index, a template and the process rules (one decision per record,
  immutable once accepted, superseded rather than edited):
  * ADR-0001 single binary with two run modes
  * ADR-0002 server-rendered HTML with HTMX, no SPA
  * ADR-0003 SQLite through a pure-Go driver
  * ADR-0004 multiple concurrent timers, overlaps allowed
  * ADR-0005 proxy entries require the subject's confirmation
  * ADR-0006 local accounts plus OIDC, session cookies
  * ADR-0007 pure-Go PDF and DOCX generation
  * ADR-0008 four roles scoped by project membership
  * ADR-0009 embedded assets and forward-only migrations
  * ADR-0010 append-only audit log, rsyslog via RFC 5424
  * ADR-0011 theming via CSS custom properties only
  * ADR-0012 layered packages with a service boundary
  * ADR-0013 content-addressed attachments on disk
  * ADR-0014 integer minor units and whole seconds
  * ADR-0015 timestamps stored in UTC, displayed local
* **Makefile** producing `bin/timetracker`, with cross-compilation for
  macOS/Linux/Windows on amd64 and arm64, plus test, lint, vet, fmt, coverage and
  clean targets.
* Go module and layered package skeleton.

### Known gaps

Current as of this release. Everything the earlier version of this section
listed as outstanding - attachments, expenses, proxy entries, tags, approvals,
weekly submit-and-approve, PDF and DOCX export, zip backups carrying their
attachments, the narrowed client projection, budget burn - has shipped. A list
of gaps that is not maintained is worse than none: it tells a reader the
application is less finished than it is, and hides the gaps that are real.

* **Deleting an attachment on its own is not recoverable.** The blob is swept
  before the row, so a bin entry could not produce the file
  ([ADR-0037](adr/0037-deletion-is-recoverable.md)). An expense carries its
  receipt rows into the bin; a restored one whose file has since been swept
  reports the receipt as missing.
* **Billing covers time, not expenses.** A billing run stamps time entries, so
  "unbilled" is true of time only ([ADR-0039](adr/0039-billing-is-a-run.md)).
  Extending a run to expenses is additive.
* **CSV import writes row by row rather than in one transaction.** The preview
  makes a mid-import failure vanishingly unlikely, but it is not impossible.
* **The PDF layout engine is minimal**: text, rules, tables and page breaks. No
  images, no embedded fonts. Its output is structurally verified but is opened
  in a real viewer only by the manual checks in [TEST.md](TEST.md) §5.
* **Recurring events are not expanded on import.** A calendar's recurrence rule
  is not read, so only the occurrence actually present in the file is offered,
  and it says so. This bites hardest on a public holiday feed that states "every
  25 December" rather than listing them.
* **TOTP and API tokens are designed for but not built.** Neither is
  load-bearing for a small team behind SSO, and both are additive.
* **The HTMX library is not vendored.** The templates use HTMX's attribute
  vocabulary, and `static/js/app.js` implements the subset the application
  relies on (`hx-post`, `hx-confirm`, and the `HX-Request`/`HX-Refresh` header
  protocol). Dropping the upstream library in its place needs no template
  changes. Until then the tree contains no third-party JavaScript at all.
* **Nothing is scheduled.** Reminders are computed when a screen is drawn
  ([ADR-0034](adr/0034-reminders-are-shown-not-sent.md)) and nothing is sent, so
  a person who does not open the application is not nudged by it.

[Unreleased]: https://github.com/rom/timetracker/commits/main
