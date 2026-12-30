# ADR-0040: A fee is not an hour, and not an expense either

Date: 2026-12-30

Status: Accepted

## Context

Everything this application charges for has been a quantity times a rate: an
hour at a rate ([ADR-0014](0014-exact-money-and-duration.md)), a kilometre at a
rate, a receipt plus a markup ([ADR-0024](0024-customer-rate-rules.md) and
[ADR-0026](0026-dated-contract-terms.md)).

Plenty of engagements are not shaped like that:

* a retainer, which is a figure a month whatever happens;
* a fixed deliverable, which is a figure once;
* a licence or a subscription re-charged to the client, which has no quantity
  behind it at all.

Until now the only way to put one on an invoice was to record it as an expense.
That is the wrong record twice over. An expense is a cost somebody incurred and
may be owed back — [`0004`](../../internal/store/migrations/0004_expenses_attachments.sql)
is explicit that billable and reimbursable are independent questions — and a
fee is neither incurred nor owed back. It also lands in the expense reports,
where it makes every figure about *what the work cost* wrong by the size of the
fee.

## Decision

A fee is its own record: a customer or a project, a day, a description, an
amount and a currency.

**It is charged alongside the hours, not instead of them.** The engagement is
still billed for its time and the fee is on top. This is the decision, and it
is worth stating because the other reading — a fixed price that replaces the
hourly one, so an hour on that project is worth nothing separately — is a
different feature with different arithmetic everywhere. It is not this one, and
nothing here is built to grow into it quietly.

**One scope, never two.** A fee belongs to a customer or to one of its
projects, which is the pair dated contract terms already use ([ADR-0026](0026-dated-contract-terms.md)), because an agreement is
struck at one level or the other. The schema enforces it with a `CHECK`, not
just the Go: the constraint should be true of the data rather than of whichever
code path happened to write it.

**Dated, not standing.** "500 a month from March" is three rows by May. A
single standing row edited in place would silently restate what had already
been invoiced.

**It goes on the same billing run as the time.** Same stamping, same
all-or-nothing, same release on void ([ADR-0039](0039-billing-is-a-run.md)). A
fee that was not stamped would be charged again by the next run, which is the
failure runs exist to prevent; a run that released its hours and kept its
retainer would leave that retainer unbillable for ever.

**The run's total is the invoice total — hours plus fees — and the fee half is
stored separately.** One figure is what the customer is charged. Two more make
it answerable: "how much of that was the retainer" is the first question asked
of an invoice months later.

**Charging is the customer's administrator's**, the same authority that sets
their rates and makes their billing runs. Agreeing a retainer is that act.

## Consequences

Good:

* A retainer stops being an expense, so the expense reports go back to being
  about what the work cost.
* A month with a retainer and no hours is an invoice, which it was not before.
* A negative fee is a credit, and is allowed: refusing one would mean the only
  way to correct an over-charge is to delete the record of it.

Accepted costs:

* **Two things now put money on an invoice**, and somebody has to decide which
  a charge is. The rule is short — did we incur it (expense) or did we agree it
  (fee) — but it is a rule where there was none.
* **A fee is not pro-rated.** A retainer dated 1 March belongs to a run that
  covers 1 March, whole. Splitting one across a period boundary would need a
  rule about which part lands where, and every rule we could pick would be
  wrong for somebody.
* **The reports screen totals time, not fees.** A fee reaches the billing run
  and the exports; "what is this customer worth" on `/reports` is still the
  hours. That is a gap, it is stated here rather than discovered, and closing
  it means deciding whether a report grouped by *person* should show a fee at
  all — which it should not, and which is why it was not done in passing.
