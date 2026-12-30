# ADR-0041: Time recorded for a colleague counts at once

Date: 2026-12-30

Status: Accepted — **supersedes [ADR-0005](0005-proxy-time-entry.md)**

## Context

[ADR-0005](0005-proxy-time-entry.md) decided that time recorded in somebody
else's name is a *proposal*: stored `pending`, excluded from every total,
report, export and invoice, and counting only once the subject accepts it in
their inbox. The reasoning was explicit and is still worth reading — hours in
somebody's name become invoices, payroll and utilisation assessments, and in
some jurisdictions records of another person's working time that they never saw
are a works-council problem.

Two things were true of that decision when this was revisited.

The first is that **it was never reachable**. The service implemented it in
full, the authoriser had its own action for it, the inbox accepted and rejected,
and the behaviour was thoroughly tested — and no template in the application
ever posted `on_behalf_of`. The one place the field appeared outside Go was a
badge on the audit screen. So the consent step protected nobody, because the
feature it guarded could not be used.

The second is that the owner of this application asked for the opposite
behaviour, knowing what it gives up: time recorded for a colleague should count
immediately.

## Decision

**Time recorded for a colleague is confirmed when it is written.** It counts
towards their day, their week, their timesheet and the invoice, with no
acceptance step.

The consent guarantee is gone. What replaces it is everything else that was in
ADR-0005, kept deliberately:

* **Both people stay on the record.** `user_id` is the subject and `entered_by`
  is the author, both persisted, never collapsed — which was ADR-0005's first
  bullet and remains true.
* **The audit row names both**, and the instance history is now readable
  ([ADR-0041's sibling work](../CHANGELOG.md)), so "who put this in my week" is
  a question with an answer on screen.
* **The entry says so where it is read.** The subject sees "entered by" on the
  entry itself.
* **It is the subject's to correct or delete.** It is their time; the remedy
  for a wrong entry is to fix it, which replaces the remedy of refusing it.
* **The bound stays.** `ActionProxy` is still its own action and still requires
  a shared project. Writing into somebody else's timesheet is a different power
  from writing into your own — more so now that it takes effect at once — so a
  picker offers only the people the actor shares a project with.

**An expense recorded for a colleague still waits for them.** This asymmetry is
deliberate. Time is a record of work somebody did; an expense claim is a request
for money owed *to them*, and putting one in their name without asking is a
different act. The inbox, the accept/reject path and the pending status all
remain, and are now reachable from the expense form — which, like the time
form, had no picker either.

**Pending entries are not removed.** A database upgraded from before this
decision can hold them. They are still excluded from every total until decided,
the inbox still lists them, and accept and reject still work. Nothing creates a
new one.

## Consequences

Good:

* The feature is usable at all, which it was not.
* A manager filling in a week for somebody on holiday does not need that person
  to come back and press a button before the week can be invoiced.
* The remedy moved from refusal to correction, which is the one somebody
  actually reaches for when an entry is nearly right.

Accepted costs, stated plainly because they are real:

* **ASR-008 no longer holds as written.** "Time attributed to a person requires
  that person's consent" was an architecturally significant requirement, and it
  has been changed to attribution rather than consent. ASR.md is updated rather
  than left to assert something untrue.
* **The works-council and labour-law exposure ADR-0005 named is real and is now
  accepted**, not mitigated. An instance operating where prior consent is
  legally required cannot get it from this application. There is no setting for
  it: adding one was considered and rejected as hedging a decision that was
  made, and if such an instance appears the honest answer is to reinstate the
  pending path behind a setting rather than to pretend this ADR covers them.
* **Somebody can put hours in a colleague's week that the colleague never
  notices.** The audit trail and the "entered by" column make it findable, not
  obvious. A notification would help and is not built.
