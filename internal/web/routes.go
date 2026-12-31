package web

// routes registers every URL the application serves.
//
// Kept in one function on purpose: the route table is the map of the
// application's surface, and a reader should be able to see all of it at once.
// Go's ServeMux patterns carry the method, so an endpoint that only accepts POST
// says so here rather than inside the handler.
func (s *Server) routes() {
	mux := s.mux

	// Static assets.
	mux.Handle("GET /static/", s.staticHandler())

	// Root-path aliases. A browser requests /favicon.ico whether or not a page
	// links to one, and several tools and scrapers probe /apple-touch-icon.png
	// the same way. Serving them from the embedded set costs three lines and
	// keeps a 404 off every log for something that is right there.
	for path, asset := range map[string]string{
		"GET /favicon.ico":                      "icons/favicon.ico",
		"GET /apple-touch-icon.png":             "icons/apple-touch-icon.png",
		"GET /apple-touch-icon-precomposed.png": "icons/apple-touch-icon.png",
		"GET /site.webmanifest":                 "icons/site.webmanifest",
	} {
		mux.Handle(path, s.staticAsset(asset))
	}

	// Health, for a reverse proxy or a monitoring check.
	mux.HandleFunc("GET /healthz", s.handleHealth)

	// Authentication. Registered in both modes; every handler returns 404 when
	// there is no account service, so a local instance exposes nothing.
	mux.HandleFunc("GET /login", s.handleLoginForm)
	mux.HandleFunc("POST /login", s.handleLogin)
	mux.HandleFunc("POST /logout", s.handleLogout)
	mux.HandleFunc("GET /auth/oidc/start", s.handleOIDCStart)
	mux.HandleFunc("GET /auth/oidc/callback", s.handleOIDCCallback)

	// Accounts and project membership - the server-mode administration screen.
	mux.HandleFunc("GET /users", s.handleUsers)
	mux.HandleFunc("POST /users", s.handleCreateUser)
	mux.HandleFunc("POST /users/{id}", s.handleUpdateUser)
	mux.HandleFunc("POST /users/{id}/password", s.handleSetPassword)
	mux.HandleFunc("POST /members", s.handleAddMember)
	mux.HandleFunc("POST /members/remove", s.handleRemoveMember)

	// Screens.
	mux.HandleFunc("GET /{$}", s.handleToday)   // {$} matches only "/"
	mux.HandleFunc("GET /today", s.handleToday) // with an optional ?date=
	mux.HandleFunc("GET /week", s.handleWeek)
	mux.HandleFunc("GET /month", s.handleMonth) // with ?month=YYYY-MM or ?date=
	mux.HandleFunc("GET /entries", s.handleEntries)
	mux.HandleFunc("GET /admin", s.handleAdmin)

	// Year-end archival. Assignments that are over keep filling every picker
	// and every report filter until somebody retires them; this is the screen
	// that offers them all at once, with the figures needed to decide.
	mux.HandleFunc("GET /year-end", s.handleYearEnd)
	mux.HandleFunc("POST /year-end/archive", s.handleArchiveYearEnd)
	// Declaring an assignment over, which does not retire it: the last invoice
	// usually goes out after the work stops.
	mux.HandleFunc("POST /assignments/{id}/finished", s.handleAssignmentFinished)

	// Timers. All state-changing, so all POST: a GET that starts a timer would
	// fire on a prefetch or a bookmark.
	mux.HandleFunc("POST /timers/start", s.handleStartTimer)
	mux.HandleFunc("POST /timers/{id}/stop", s.handleStopTimer)
	mux.HandleFunc("POST /timers/stop-all", s.handleStopAllTimers)

	// Idle observation. The page reports what it saw; a person decides what it
	// meant. Both POST, because one writes a row and the other rewrites a
	// timesheet (docs/adr/0033-idle-time-is-observed.md).
	mux.HandleFunc("POST /idle", s.handleRecordIdle)
	mux.HandleFunc("POST /idle/{id}/resolve", s.handleResolveIdle)

	// Reminders. One route, because a nudge is computed rather than stored and
	// dismissing it is the only thing there is to write
	// (docs/adr/0034-reminders-are-shown-not-sent.md).
	mux.HandleFunc("POST /reminders/{kind}/dismiss", s.handleDismissReminder)

	// Time entries.
	mux.HandleFunc("POST /entries", s.handleCreateEntry)
	mux.HandleFunc("POST /entries/quick", s.handleQuickAdd)
	mux.HandleFunc("GET /entries/{id}/edit", s.handleEditEntryForm)
	mux.HandleFunc("POST /entries/{id}", s.handleUpdateEntry)
	// The timeline's drag, resize and keyboard nudges all land here.
	mux.HandleFunc("POST /entries/{id}/move", s.handleMoveEntryBlock)
	mux.HandleFunc("POST /entries/{id}/delete", s.handleDeleteEntry)

	// Catalogue administration.
	mux.HandleFunc("POST /customers", s.handleCreateCustomer)
	mux.HandleFunc("POST /customers/{id}/archive", s.handleArchiveCustomer)
	mux.HandleFunc("POST /projects", s.handleCreateProject)
	mux.HandleFunc("POST /projects/{id}/archive", s.handleArchiveProject)
	mux.HandleFunc("POST /assignments", s.handleCreateAssignment)
	mux.HandleFunc("POST /assignments/{id}/archive", s.handleArchiveAssignment)

	// Preferences. The theme is stored per user rather than only in the browser,
	// so it follows a person between devices in server mode.
	// The personal half of the settings, which anybody may change for
	// themselves; /settings is the instance's and is the administrator's.
	mux.HandleFunc("GET /preferences", s.handlePreferences)
	mux.HandleFunc("POST /preferences", s.handleUpdatePreferences)
	mux.HandleFunc("POST /preferences/theme", s.handleSetTheme)
	mux.HandleFunc("POST /preferences/language", s.handleSetLanguage)

	// Context-sensitive help. A plain link, so it works without JavaScript; with
	// script it is swapped into a panel instead of navigating.
	mux.HandleFunc("GET /help/{screen}", s.handleHelp)

	// Expenses.
	mux.HandleFunc("GET /expenses", s.handleExpenses)
	mux.HandleFunc("POST /expenses", s.handleCreateExpense)
	mux.HandleFunc("POST /expenses/{id}", s.handleUpdateExpense)
	mux.HandleFunc("POST /expenses/{id}/delete", s.handleDeleteExpense)

	// Attachments. The upload route is the only one that accepts multipart,
	// because that is how a browser sends a file; everything else uses
	// URL-encoded bodies so both submission paths parse identically.
	mux.HandleFunc("POST /attachments/{owner}/{id}", s.handleUpload)
	mux.HandleFunc("GET /attachments/{id}", s.handleDownloadAttachment)
	// The one route that serves stored bytes inline. Its response headers are
	// what make that safe; see handlePreviewAttachment.
	mux.HandleFunc("GET /attachments/{id}/preview", s.handlePreviewAttachment)
	mux.HandleFunc("POST /attachments/{id}/delete", s.handleDeleteAttachment)

	// The proxy inbox: time and costs awaiting the acting user's decision.
	mux.HandleFunc("GET /inbox", s.handleInbox)
	mux.HandleFunc("POST /inbox/entries/{id}/accept", s.handleAcceptEntry)
	mux.HandleFunc("POST /inbox/entries/{id}/reject", s.handleRejectEntry)
	mux.HandleFunc("POST /inbox/expenses/{id}/accept", s.handleAcceptExpense)
	mux.HandleFunc("POST /inbox/expenses/{id}/reject", s.handleRejectExpense)

	// Editing the catalogue.
	mux.HandleFunc("GET /customers/{id}/edit", s.handleEditCustomer)
	mux.HandleFunc("POST /customers/{id}", s.handleUpdateCustomer)
	// Contract terms beyond the base rate: overtime, travel, reimbursement.
	// Dated, and attached to a customer or a project.
	mux.HandleFunc("GET /terms/{scope}/{id}", s.handleContractTerms)
	mux.HandleFunc("POST /terms/{scope}/{id}", s.handleSaveContractTerms)
	mux.HandleFunc("POST /terms/{scope}/{id}/delete", s.handleDeleteContractTerms)
	mux.HandleFunc("GET /projects/{id}/edit", s.handleEditProject)
	mux.HandleFunc("POST /projects/{id}", s.handleUpdateProject)
	mux.HandleFunc("GET /assignments/{id}/edit", s.handleEditAssignment)
	mux.HandleFunc("POST /assignments/{id}", s.handleUpdateAssignment)
	mux.HandleFunc("POST /assignments/{id}/favourite", s.handleToggleFavourite)

	// Weekly submit and approve. The review is a GET between the week and the
	// submission: the refusals that enforce a submission fire after the button
	// has been pressed, and this asks the same questions before it.
	mux.HandleFunc("GET /week/review", s.handleReviewSubmission)
	mux.HandleFunc("POST /week/submit", s.handleSubmitWeek)
	mux.HandleFunc("POST /week/withdraw", s.handleWithdrawWeek)
	// Recording again what was recorded before.
	mux.HandleFunc("POST /days/copy", s.handleCopyDay)
	mux.HandleFunc("POST /weeks/copy", s.handleCopyWeek)
	mux.HandleFunc("POST /timers/switch", s.handleSwitchTimer)
	mux.HandleFunc("GET /routines", s.handleRoutines)
	mux.HandleFunc("POST /routines", s.handleSaveRoutine)
	mux.HandleFunc("POST /routines/{id}/apply", s.handleApplyRoutine)
	mux.HandleFunc("POST /routines/{id}/delete", s.handleDeleteRoutine)
	mux.HandleFunc("POST /routines/apply-all", s.handleApplyAllRoutines)

	// Tags, and the search index they feed.
	mux.HandleFunc("GET /tags", s.handleTags)
	mux.HandleFunc("POST /tags/{id}", s.handleUpdateTag)
	mux.HandleFunc("POST /tags/{id}/delete", s.handleDeleteTag)

	// One change applied to many entries at once.
	mux.HandleFunc("POST /entries/bulk", s.handleBulkEntries)

	// The days somebody was not working.
	// What has been billed. Reading it is bounded by who administers the
	// customer, which the service enforces; the link is offered to everybody
	// but a client, and somebody who may not bill anything sees an empty list
	// rather than a refusal.
	// The instance's own history. Administration: the trail crosses every
	// project and names people whose work the reader may have no business
	// seeing, which is the same reasoning that keeps the user list and the
	// settings out of a manager's reach.
	mux.HandleFunc("GET /audit", s.handleAudit)

	mux.HandleFunc("GET /billing", s.handleBilling)
	mux.HandleFunc("POST /billing", s.handleRecordBilling)
	mux.HandleFunc("POST /billing/{id}/void", s.handleVoidBilling)

	// What is charged beyond the hours. On the billing screen rather than one
	// of its own: a fee is only ever read in the same breath as what is still
	// to invoice, and a separate screen would mean checking two places before
	// raising one invoice.
	mux.HandleFunc("POST /fees", s.handleRecordFee)
	mux.HandleFunc("POST /fees/{id}", s.handleUpdateFee)
	mux.HandleFunc("POST /fees/{id}/delete", s.handleDeleteFee)

	mux.HandleFunc("GET /absence", s.handleAbsence)
	mux.HandleFunc("POST /absence", s.handleRecordAbsence)
	mux.HandleFunc("GET /absence/{id}/edit", s.handleEditAbsence)
	mux.HandleFunc("POST /absence/{id}", s.handleUpdateAbsence)
	mux.HandleFunc("POST /absence/{id}/delete", s.handleDeleteAbsence)

	// Where the time went, over a range, grouped. The budget report beside it
	// answers a different question: how much of a cap has been used.
	mux.HandleFunc("GET /reports", s.handleReports)

	// The recycle bin. A deletion is recoverable rather than merely recorded
	// (docs/adr/0037-deletion-is-recoverable.md).
	mux.HandleFunc("GET /deleted", s.handleDeleted)
	mux.HandleFunc("POST /deleted/{id}/restore", s.handleRestoreDeleted)
	mux.HandleFunc("POST /search/reindex", s.handleReindexSearch)

	// The user guide: how to do things, as opposed to what a screen is.
	mux.HandleFunc("GET /guide", s.handleGuide)
	mux.HandleFunc("GET /guide/{topic}", s.handleGuide)
	mux.HandleFunc("GET /approvals", s.handleApprovals)
	mux.HandleFunc("GET /approvals/report", s.handleApprovalReport)
	// Budget consumption and burn. Under /reports rather than /approvals: it is
	// about engagements rather than about timesheets, and the only thing it
	// shares with the approval report is the audience.
	mux.HandleFunc("GET /reports/budgets", s.handleBudgetReport)
	// One year read four ways at once: the roll call of who was worked for,
	// and the hours per customer, per project, per assignment and per month.
	mux.HandleFunc("GET /reports/year", s.handleYearOverview)
	mux.HandleFunc("GET /reports/year/export.csv", s.handleYearOverviewExport)
	mux.HandleFunc("POST /approvals/approve", s.handleApproveWeek)
	mux.HandleFunc("POST /approvals/reject", s.handleRejectWeek)
	mux.HandleFunc("POST /approvals/reopen", s.handleReopenWeek)

	// Moving time that was recorded against the wrong assignment.
	mux.HandleFunc("GET /move", s.handleMoveForm)
	mux.HandleFunc("POST /move", s.handleMoveEntries)

	// Instance settings.
	mux.HandleFunc("GET /settings", s.handleSettings)
	mux.HandleFunc("POST /settings", s.handleUpdateSettings)

	// Bulk import of hours from CSV.
	mux.HandleFunc("GET /calendar", s.handleCalendarForm)
	mux.HandleFunc("POST /calendar/preview", s.handleCalendarPreview)
	mux.HandleFunc("POST /calendar", s.handleCalendarImport)
	mux.HandleFunc("GET /import", s.handleImportForm)
	mux.HandleFunc("POST /import/preview", s.handleImportPreview)
	mux.HandleFunc("POST /import", s.handleImportCommit)

	// Backup and restore.
	mux.HandleFunc("GET /backup", s.handleBackup)
	mux.HandleFunc("GET /backup/download", s.handleDownloadBackup)
	// What one archive holds, before it is restored.
	mux.HandleFunc("GET /backup/preview", s.handleBackupPreview)
	mux.HandleFunc("POST /backup/create", s.handleCreateBackupFile)
	mux.HandleFunc("POST /backup/restore", s.handleRestore)

	// Exports. The preview comes first in the table because it comes first in
	// the flow: an export is the basis of an invoice, and what it holds is
	// worth seeing before it is a file on somebody's disk.
	mux.HandleFunc("GET /export/preview", s.handleExportPreview)
	// The document itself, shown rather than saved: the preview above says what
	// a download will contain, and this says what it will look like.
	mux.HandleFunc("GET /export/{format}/view", s.handleExportView)
	mux.HandleFunc("GET /export/{format}", s.handleExport)
}
