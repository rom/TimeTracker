# Architecture Decision Records

An **ADR** records one architecturally significant decision: the context it was made
in, the decision itself, and the consequences accepted along with it.

## Rules

1. **One decision per record.** If a record needs the word "also", it is two records.
2. **Immutable once accepted.** An accepted ADR is never edited to change its
   decision. Reversing a decision means writing a *new* ADR that supersedes the old
   one; the old record stays, with its status updated to `superseded by ADR-NNNN`.
   The value of an ADR is the reasoning at the time, including reasoning later
   proved wrong.
3. **Every ADR links to the [ASRs](../ASR.md) it realises.** A decision that serves
   no requirement is either missing an ASR or is not architecturally significant.
4. **Alternatives are recorded with why they lost**, not just that they existed.

## Format

Lightweight [MADR](https://adr.github.io/madr/): Status · Context · Decision ·
Consequences · Alternatives considered · Related.

Statuses: `proposed` → `accepted` → `superseded by ADR-NNNN` | `deprecated`.

## Index

| ID | Title | Status | Date | Addresses |
|---|---|---|---|---|
| [0001](0001-single-binary-two-modes.md) | Single binary with two run modes | accepted | 2026-08-18 | ASR-004 |
| [0002](0002-server-rendered-htmx.md) | Server-rendered HTML with HTMX, no SPA | accepted | 2026-08-18 | ASR-003, ASR-012 |
| [0003](0003-pure-go-sqlite.md) | SQLite through a pure-Go driver | accepted | 2026-08-18 | ASR-002, ASR-003, ASR-012 |
| [0004](0004-concurrent-timers.md) | Multiple concurrent timers, overlaps allowed | accepted | 2026-08-18 | ASR-001 |
| [0005](0005-proxy-time-entry.md) | Proxy entries require the subject's confirmation |  superseded by [0041](0041-time-recorded-for-a-colleague-counts-at-once.md)  | 2026-08-18 | ASR-008 |
| [0006](0006-authentication-model.md) | Local accounts plus OIDC, session cookies | accepted | 2026-08-18 | ASR-004, ASR-005 |
| [0007](0007-pure-go-document-generation.md) | Pure-Go PDF and DOCX generation | accepted | 2026-08-18 | ASR-002, ASR-007 |
| [0008](0008-rbac-model.md) | Four roles scoped by project membership | accepted | 2026-08-18 | ASR-005 |
| [0009](0009-embedded-assets-and-migrations.md) | Embedded assets and forward-only migrations | accepted | 2026-08-18 | ASR-003, ASR-010 |
| [0010](0010-audit-log-and-rsyslog.md) | Append-only audit log, rsyslog via RFC 5424 | accepted | 2026-08-18 | ASR-006 |
| [0011](0011-theming-via-css-custom-properties.md) | Theming via CSS custom properties only | accepted | 2026-08-18 | ASR-009 |
| [0012](0012-layered-package-structure.md) | Layered packages with a service boundary | accepted | 2026-08-18 | ASR-006, ASR-011 |
| [0013](0013-attachment-storage.md) | Content-addressed attachments on disk | accepted | 2026-08-18 | ASR-013 |
| [0014](0014-exact-money-and-duration.md) | Integer minor units and whole seconds | accepted | 2026-08-18 | ASR-014 |
| [0015](0015-utc-storage-local-display.md) | Timestamps stored in UTC, displayed local | accepted | 2026-08-18 | ASR-014 |
| [0016](0016-scoped-listing-queries.md) | Listing queries take the actor's scope | accepted | 2026-08-18 | ASR-005 |
| [0017](0017-defence-in-depth-hardening.md) | Layered platform hardening, opt-in in the process | accepted | 2026-08-18 | ASR-002, ASR-005, ASR-015 |
| [0018](0018-tls-termination.md) | The application can terminate TLS itself | accepted | 2026-08-18 | ASR-003, ASR-005 |
| [0019](0019-message-catalogues-and-server-side-localisation.md) | Message catalogues, resolved on the server | accepted | 2026-08-18 | ASR-016 |
| [0020](0020-context-sensitive-help.md) | Context-sensitive help, translated, no-JS | accepted | 2026-08-18 | ASR-017, ASR-016 |
| [0021](0021-json-backups-that-merge.md) | Backups are JSON, and restoring merges | accepted | 2026-08-18 | ASR-010, ASR-018 |
| [0022](0022-two-pass-csv-import.md) | CSV import previews, then imports all or nothing | accepted | 2026-08-18 | ASR-019 |
| [0023](0023-week-as-the-unit-of-approval.md) | The week is the unit of submission, approval and locking | accepted | 2026-08-18 | ASR-020 |
| [0024](0024-customer-rate-rules.md) | Overtime and travel are a kind on the entry, priced by customer rules | accepted | 2026-08-18 | ASR-021 |
| [0025](0025-task-oriented-guide.md) | A task-oriented guide alongside per-screen help | accepted | 2026-08-18 | ASR-022 |
| [0026](0026-dated-contract-terms.md) | Contract terms are dated records, resolved per project | accepted | 2026-08-18 | ASR-021 |
| [0027](0027-routines-are-offered-not-fired.md) | Recurring entries are offered, never created on a schedule | accepted | 2026-08-18 | ASR-023 |
| [0028](0028-calendar-import-is-a-conversation.md) | A calendar is not a timesheet, so importing one is a conversation | accepted | 2026-08-18 | ASR-024 |
| [0029](0029-searching-with-trigram-and-regexp.md) | Trigram full text, with a scan fallback and optional regexp | accepted | 2026-08-18 | ASR-025 |
| [0030](0030-encrypted-backup-archives.md) | A backup is a zip archive, optionally AES-encrypted with a stored password | accepted | 2026-08-19 | ASR-013, ASR-019 |
| [0031](0031-attachment-previews.md) | Attachments are previewed inline, and SVG is made safe rather than refused | accepted | 2026-08-19 | ASR-013 |
| [0032](0032-measured-before-tuned.md) | Index for the query that is written, not the one that is meant | accepted | 2026-08-19 | ASR-012 |
| [0033](0033-idle-time-is-observed.md) | Idle time is observed, never inferred | accepted | 2026-08-20 | ASR-026 |
| [0034](0034-reminders-are-shown-not-sent.md) | Reminders are shown, not sent | accepted | 2026-08-29 | ASR-027 |
| [0035](0035-burn-is-a-projection.md) | A burn rate is a projection, and says so | accepted | 2026-08-30 | ASR-028 |
| [0036](0036-the-weekend-is-a-policy-not-a-lock.md) | The weekend is a policy about arrival, not a lock on what is there | accepted | 2026-11-26 | ASR-020 |
| [0037](0037-deletion-is-recoverable.md) | A deletion is recoverable, not merely recorded | accepted | 2026-11-27 | ASR-010, ASR-020 |
| [0038](0038-absence-is-its-own-record.md) | Absence is its own record, not a kind of time | accepted | 2026-11-27 | ASR-020, ASR-027 |
| [0039](0039-billing-is-a-run.md) | Billing is a run, not a flag | accepted | 2026-11-27 | ASR-014, ASR-021 |
| [0040](0040-a-fee-is-not-an-hour.md) | A fee is not an hour, and not an expense either | accepted | 2026-12-30 | ASR-014, ASR-021 |
| [0041](0041-time-recorded-for-a-colleague-counts-at-once.md) | Time recorded for a colleague counts at once (supersedes 0005) | accepted | 2026-12-30 | ASR-008, ASR-006 |

## Writing a new one

Copy [`template.md`](template.md), take the next free number, add a row above.
