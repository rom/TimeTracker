-- The client information an export header carries.
--
-- A timesheet or invoice annex sent to a client is addressed to somebody: the
-- person who approves it, at the address it is billed to, under whatever
-- reference their accounts department needs to match it to a purchase order.
-- None of that was recorded anywhere, so every export had to be edited by hand
-- after it was produced, which is how a wrong reference reaches a client.
--
-- Stored on the customer because it is a property of the relationship rather
-- than of one document. The export screen can still override any of it for a
-- single export, for the stand-in signing while somebody is on leave.
ALTER TABLE customers ADD COLUMN contact_name TEXT NOT NULL DEFAULT '';
ALTER TABLE customers ADD COLUMN contact_email TEXT NOT NULL DEFAULT '';
ALTER TABLE customers ADD COLUMN contact_phone TEXT NOT NULL DEFAULT '';
ALTER TABLE customers ADD COLUMN billing_address TEXT NOT NULL DEFAULT '';
ALTER TABLE customers ADD COLUMN reference TEXT NOT NULL DEFAULT '';
