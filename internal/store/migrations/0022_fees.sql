-- 0022_fees.sql - money that is not an hour.
--
-- Everything this application charges for has been a quantity times a rate: an
-- hour at a rate, a kilometre at a rate, a receipt plus a markup. Plenty of
-- engagements are not shaped like that. A retainer is a figure a month
-- whatever happens; a fixed deliverable is a figure once; a licence re-charged
-- to the client is a figure with no quantity behind it at all.
--
-- Until now the only way to put one on an invoice was to invent an expense,
-- which is the wrong record twice over: an expense is a cost somebody incurred
-- and may be owed back (0004 is explicit that billable and reimbursable are
-- independent questions), and a fee is neither. It also showed up in the
-- expense reports, where it made every figure about what the work cost wrong.
--
-- So: a fee is its own record, on a customer or on a project, with a date and
-- an amount. It is charged ALONGSIDE the hours rather than instead of them -
-- the engagement is still billed for its time, and this is on top. That is the
-- decision; the other reading, where a fixed price replaces the hourly one, is
-- a different feature and is not this one.
--
-- Dated rather than standing, because a retainer changes and an invoice must
-- be reproducible: "500 a month from March" is three rows by May, and a single
-- row edited in place would silently restate what was already billed.
CREATE TABLE fees (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    -- Exactly one of these is set. A fee belongs to a customer or to one of
    -- its projects, which is the same two scopes contract terms use, for the
    -- same reason: an agreement is struck at one level or the other.
    customer_id INTEGER REFERENCES customers(id),
    project_id  INTEGER REFERENCES projects(id),
    -- The day the fee is charged for, as YYYY-MM-DD. A date rather than an
    -- instant, like an expense: a charge has a day, not a moment.
    charged_on  TEXT    NOT NULL,
    description TEXT    NOT NULL DEFAULT '',
    -- Money in minor units with an explicit currency, as everywhere else
    -- (docs/adr/0014-exact-money-and-duration.md).
    amount_minor INTEGER NOT NULL DEFAULT 0,
    currency     TEXT    NOT NULL DEFAULT '',
    -- Zero until the fee goes out on an invoice, exactly as a time entry is
    -- stamped. Without it a fee would be billed every time a run covered its
    -- date, which is the failure billing runs exist to prevent
    -- (docs/adr/0039-billing-is-a-run.md).
    billing_run_id INTEGER NOT NULL DEFAULT 0,
    created_by   INTEGER NOT NULL,
    created_at   TEXT    NOT NULL,
    -- A fee belongs to one scope or the other, never both and never neither.
    -- Stated here rather than only in Go: the constraint is what makes the
    -- "exactly one" above true of the data rather than of the code path that
    -- happens to write it.
    CHECK ((customer_id IS NULL) <> (project_id IS NULL))
);

CREATE INDEX idx_fees_customer ON fees(customer_id, charged_on);
CREATE INDEX idx_fees_project  ON fees(project_id, charged_on);
-- "What is still to invoice" asks this of fees exactly as it asks it of time.
CREATE INDEX idx_fees_unbilled ON fees(billing_run_id);

-- A run says how much of its total was fees rather than hours.
--
-- The total itself stays one figure, because that is what the customer is
-- charged and what the invoice says. These two make the second half legible on
-- its own: "what did we charge beyond the hours" is a question somebody asks
-- of an invoice months later, and a single total cannot answer it.
ALTER TABLE billing_runs ADD COLUMN fee_count   INTEGER NOT NULL DEFAULT 0;
ALTER TABLE billing_runs ADD COLUMN fees_minor  INTEGER NOT NULL DEFAULT 0;
