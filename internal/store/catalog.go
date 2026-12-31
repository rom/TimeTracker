package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rom/timetracker/internal/domain"
)

// ErrNotFound is returned when a row does not exist. The service layer also
// returns it in place of a permission error for resources the caller may not know
// exist, so an unauthorised probe cannot be used to enumerate records.
var ErrNotFound = errors.New("not found")

// --------------------------------------------------------------------- users --

// CreateUser inserts a user and returns it with its assigned id.
func (db *DB) CreateUser(ctx context.Context, u domain.User) (domain.User, error) {
	now := time.Now()
	res, err := db.write.ExecContext(ctx, `
		INSERT INTO users (display_name, email, role, time_zone, theme, language, active, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		u.DisplayName, u.Email, string(u.Role), u.TimeZone, u.Theme, u.Language,
		boolToInt(u.Active), formatTime(now))
	if err != nil {
		return domain.User{}, fmt.Errorf("create user: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.User{}, err
	}
	u.ID = id
	u.CreatedAt = now
	return u, nil
}

// GetUser loads one user by id.
func (db *DB) GetUser(ctx context.Context, id int64) (domain.User, error) {
	row := db.read.QueryRowContext(ctx, `
		SELECT id, display_name, email, role, time_zone, theme, language, active, created_at,
		       client_customer_id,
		       clock_format, date_format, nav_position, day_overflow,
		       day_start_hour, day_end_hour, expected_weekly_minutes,
	       balance_starts_on
		FROM users WHERE id = ?`, id)
	return scanUser(row)
}

// FirstUser returns the lowest-numbered user, which in local mode is the only
// one. It is how the single-user identity is resolved at startup.
func (db *DB) FirstUser(ctx context.Context) (domain.User, error) {
	row := db.read.QueryRowContext(ctx, `
		SELECT id, display_name, email, role, time_zone, theme, language, active, created_at,
		       client_customer_id,
		       clock_format, date_format, nav_position, day_overflow,
		       day_start_hour, day_end_hour, expected_weekly_minutes,
	       balance_starts_on
		FROM users ORDER BY id LIMIT 1`)
	return scanUser(row)
}

// UpdateUserPreferences saves the display settings a user can change themselves.
func (db *DB) UpdateUserPreferences(ctx context.Context, id int64, theme, timeZone, language string) error {
	return UpdateUserPreferencesTx(ctx, db.write, id, theme, timeZone, language)
}

// UpdateUserPreferencesTx is UpdateUserPreferences on the caller's executor.
func UpdateUserPreferencesTx(ctx context.Context, db Execer, id int64, theme, timeZone, language string) error {
	_, err := db.ExecContext(ctx,
		`UPDATE users SET theme = ?, time_zone = ?, language = ? WHERE id = ?`,
		theme, timeZone, language, id)
	return err
}

// rowScanner is satisfied by both *sql.Row and *sql.Rows, so the per-entity scan
// helpers can serve single-row and multi-row queries alike.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanUser(row rowScanner) (domain.User, error) {
	var u domain.User
	var role, createdAt string
	var active int
	// client_customer_id is part of the identity, not a detail of the
	// administration screen. Leaving it out of this scan gave every client a
	// customer of zero on every request, which the authoriser reads as "scoped
	// to no customer" and refuses - so the role could sign in and then be
	// refused every screen. One column, and the entire role.
	err := row.Scan(&u.ID, &u.DisplayName, &u.Email, &role, &u.TimeZone, &u.Theme,
		&u.Language, &active, &createdAt, &u.ClientCustomerID,
		&u.ClockFormat, &u.DateFormat, &u.NavPosition, &u.DayOverflow,
		&u.DayStartHour, &u.DayEndHour, &u.ExpectedWeeklyMinutes,
		&u.BalanceStartsOn)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, ErrNotFound
	}
	if err != nil {
		return domain.User{}, err
	}
	u.Role = domain.Role(role)
	u.Active = active != 0
	if u.CreatedAt, err = parseTime(createdAt); err != nil {
		return domain.User{}, err
	}
	return u, nil
}

// ----------------------------------------------------------------- customers --

// customerColumns is the column list every customer query uses.
//
// One list rather than four copies: the rate rules add a dozen columns, and a
// rule that is written by the insert but missing from the select would be a
// silently forgotten contract term - the kind of bug that shows up as an
// under-billed invoice months later.
// The HasTerms flag is a correlated EXISTS rather than a join, so a customer
// with fifty dated revisions still produces one row.
const customerColumns = `id, name, code, currency, colour_key, icon, notes, rate_minor,
	contact_name, contact_email, contact_phone, billing_address, reference,
	EXISTS (SELECT 1 FROM contract_terms t
	         WHERE t.scope = 'customer' AND t.scope_id = customers.id),
	archived_at, created_at`

// The catalogue mutations come in pairs: a method on *DB that runs the statement
// on its own, and a Tx function that runs it on an executor the caller supplies.
//
// The pair exists for ASR-006. A change and its audit row have to commit
// together, and the audit insert takes a *sql.Tx - so the service runs both
// inside one transaction, which it can only do if the change accepts the same
// transaction. The plain methods stay for the callers that have no audit row to
// write: the restore path, which rebuilds the catalogue wholesale, and the
// store's own tests.

// CreateCustomer inserts a customer.
func (db *DB) CreateCustomer(ctx context.Context, c domain.Customer) (domain.Customer, error) {
	return CreateCustomerTx(ctx, db.write, c)
}

// CreateCustomerTx inserts a customer using the given executor.
func CreateCustomerTx(ctx context.Context, db Execer, c domain.Customer) (domain.Customer, error) {
	now := time.Now()
	res, err := db.ExecContext(ctx, `
		INSERT INTO customers (name, code, currency, colour_key, icon, notes, rate_minor,
		       contact_name, contact_email, contact_phone, billing_address, reference,
		       created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.Name, c.Code, c.Currency, c.ColourKey, c.Icon, c.Notes, c.RateMinor,
		c.ContactName, c.ContactEmail, c.ContactPhone, c.BillingAddress, c.Reference,
		formatTime(now))
	if err != nil {
		return domain.Customer{}, fmt.Errorf("create customer: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.Customer{}, err
	}
	c.ID = id
	c.CreatedAt = now
	return c, nil
}

// UpdateCustomer saves the editable fields of an existing customer.
func (db *DB) UpdateCustomer(ctx context.Context, c domain.Customer) error {
	return UpdateCustomerTx(ctx, db.write, c)
}

// UpdateCustomerTx is UpdateCustomer on the caller's executor.
func UpdateCustomerTx(ctx context.Context, db Execer, c domain.Customer) error {
	res, err := db.ExecContext(ctx, `
		UPDATE customers SET name = ?, code = ?, currency = ?, colour_key = ?, icon = ?,
		       notes = ?, rate_minor = ?, contact_name = ?, contact_email = ?,
		       contact_phone = ?, billing_address = ?, reference = ?
		WHERE id = ?`,
		c.Name, c.Code, c.Currency, c.ColourKey, c.Icon, c.Notes, c.RateMinor,
		c.ContactName, c.ContactEmail, c.ContactPhone, c.BillingAddress, c.Reference,
		c.ID)
	if err != nil {
		return fmt.Errorf("update customer: %w", err)
	}
	return requireOneRow(res)
}

// SetCustomerArchived archives or restores a customer. Customers are never
// deleted, because deleting one would orphan invoiced history.
func (db *DB) SetCustomerArchived(ctx context.Context, id int64, archived bool) error {
	return SetCustomerArchivedTx(ctx, db.write, id, archived)
}

// SetCustomerArchivedTx is SetCustomerArchived on the caller's executor.
func SetCustomerArchivedTx(ctx context.Context, db Execer, id int64, archived bool) error {
	var res sql.Result
	var err error
	if archived {
		res, err = db.ExecContext(ctx,
			`UPDATE customers SET archived_at = ? WHERE id = ?`, formatTime(time.Now()), id)
	} else {
		res, err = db.ExecContext(ctx,
			`UPDATE customers SET archived_at = NULL WHERE id = ?`, id)
	}
	if err != nil {
		return err
	}
	return requireOneRow(res)
}

// GetCustomer loads one customer.
func (db *DB) GetCustomer(ctx context.Context, id int64) (domain.Customer, error) {
	row := db.read.QueryRowContext(ctx, `
		SELECT `+customerColumns+`
		FROM customers WHERE id = ?`, id)
	return scanCustomer(row)
}

// ListCustomers returns customers ordered by name, restricted to the actor's
// scope and optionally including archived ones (needed when reporting over a
// historical period).
func (db *DB) ListCustomers(ctx context.Context, scope Scope, includeArchived bool) ([]domain.Customer, error) {
	var conditions []string
	var args []any
	if !includeArchived {
		conditions = append(conditions, `archived_at IS NULL`)
	}
	// A customer is in scope if the actor is a client of it, or is a member of
	// one of its projects.
	if !scope.Unrestricted {
		switch {
		case scope.CustomerID != 0:
			conditions = append(conditions, `id = ?`)
			args = append(args, scope.CustomerID)
		case len(scope.ProjectIDs) == 0:
			conditions = append(conditions, `1 = 0`)
		default:
			placeholders := strings.TrimSuffix(strings.Repeat("?,", len(scope.ProjectIDs)), ",")
			conditions = append(conditions,
				`id IN (SELECT customer_id FROM projects WHERE id IN (`+placeholders+`))`)
			for _, id := range scope.ProjectIDs {
				args = append(args, id)
			}
		}
	}

	query := `
		SELECT ` + customerColumns + `
		FROM customers` + whereClause(conditions) + ` ORDER BY name COLLATE NOCASE`

	rows, err := db.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list customers: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var customers []domain.Customer
	for rows.Next() {
		c, err := scanCustomer(rows)
		if err != nil {
			return nil, err
		}
		customers = append(customers, c)
	}
	return customers, rows.Err()
}

func scanCustomer(row rowScanner) (domain.Customer, error) {
	var c domain.Customer
	var archivedAt sql.NullString
	var createdAt string
	var hasTerms int
	err := row.Scan(&c.ID, &c.Name, &c.Code, &c.Currency, &c.ColourKey, &c.Icon,
		&c.Notes, &c.RateMinor,
		&c.ContactName, &c.ContactEmail, &c.ContactPhone, &c.BillingAddress, &c.Reference,
		&hasTerms, &archivedAt, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Customer{}, ErrNotFound
	}
	if err != nil {
		return domain.Customer{}, err
	}
	if c.ArchivedAt, err = nullableTime(archivedAt); err != nil {
		return domain.Customer{}, err
	}
	if c.CreatedAt, err = parseTime(createdAt); err != nil {
		return domain.Customer{}, err
	}
	c.HasTerms = hasTerms != 0
	return c, nil
}

// ------------------------------------------------------------------ projects --

// CreateProject inserts a project.
func (db *DB) CreateProject(ctx context.Context, p domain.Project) (domain.Project, error) {
	return CreateProjectTx(ctx, db.write, p)
}

// CreateProjectTx inserts a project using the given executor.
func CreateProjectTx(ctx context.Context, db Execer, p domain.Project) (domain.Project, error) {
	now := time.Now()
	res, err := db.ExecContext(ctx, `
		INSERT INTO projects (customer_id, name, code, colour_key, icon, billable_default,
		                      rate_minor, rounding_rule, budget_seconds, budget_minor, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.CustomerID, p.Name, p.Code, p.ColourKey, p.Icon, boolToInt(p.BillableDefault),
		p.RateMinor, p.RoundingRule, p.BudgetSeconds, p.BudgetMinor, formatTime(now))
	if err != nil {
		return domain.Project{}, fmt.Errorf("create project: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.Project{}, err
	}
	p.ID = id
	p.CreatedAt = now
	return p, nil
}

// UpdateProject saves the editable fields of a project.
func (db *DB) UpdateProject(ctx context.Context, p domain.Project) error {
	return UpdateProjectTx(ctx, db.write, p)
}

// UpdateProjectTx is UpdateProject on the caller's executor.
func UpdateProjectTx(ctx context.Context, db Execer, p domain.Project) error {
	res, err := db.ExecContext(ctx, `
		UPDATE projects SET customer_id = ?, name = ?, code = ?, colour_key = ?, icon = ?,
		       billable_default = ?, rate_minor = ?, rounding_rule = ?,
		       budget_seconds = ?, budget_minor = ?
		WHERE id = ?`,
		p.CustomerID, p.Name, p.Code, p.ColourKey, p.Icon, boolToInt(p.BillableDefault),
		p.RateMinor, p.RoundingRule, p.BudgetSeconds, p.BudgetMinor, p.ID)
	if err != nil {
		return fmt.Errorf("update project: %w", err)
	}
	return requireOneRow(res)
}

// SetProjectArchived archives or restores a project.
func (db *DB) SetProjectArchived(ctx context.Context, id int64, archived bool) error {
	return SetProjectArchivedTx(ctx, db.write, id, archived)
}

// SetProjectArchivedTx is SetProjectArchived on the caller's executor.
func SetProjectArchivedTx(ctx context.Context, db Execer, id int64, archived bool) error {
	var res sql.Result
	var err error
	if archived {
		res, err = db.ExecContext(ctx,
			`UPDATE projects SET archived_at = ? WHERE id = ?`, formatTime(time.Now()), id)
	} else {
		res, err = db.ExecContext(ctx, `UPDATE projects SET archived_at = NULL WHERE id = ?`, id)
	}
	if err != nil {
		return err
	}
	return requireOneRow(res)
}

// projectSelect is shared by the single-row and list queries so the two cannot
// drift in column order, which is the classic way a Scan starts reading the wrong
// field.
const projectSelect = `
	SELECT p.id, p.customer_id, p.name, p.code, p.colour_key, p.icon, p.billable_default,
	       p.rate_minor, p.rounding_rule, p.budget_seconds, p.budget_minor,
	       p.archived_at, p.created_at, c.name, c.currency
	FROM projects p
	JOIN customers c ON c.id = p.customer_id`

// GetProject loads one project with its customer name.
func (db *DB) GetProject(ctx context.Context, id int64) (domain.Project, error) {
	row := db.read.QueryRowContext(ctx, projectSelect+` WHERE p.id = ?`, id)
	return scanProject(row)
}

// ListProjects returns projects within the actor's scope, optionally filtered to
// one customer.
func (db *DB) ListProjects(ctx context.Context, scope Scope, customerID int64, includeArchived bool) ([]domain.Project, error) {
	query := projectSelect
	var args []any
	var conditions []string
	// No owner column: the catalogue is what somebody may work on, which is
	// membership. An entry on a project does not add it to their catalogue -
	// and the entry itself still lists the project's name, which is what they
	// need to read their own timesheet.
	if scoped, scopeArgs := scope.condition("p.id", "p.customer_id", ""); scoped != "" {
		conditions = append(conditions, scoped)
		args = append(args, scopeArgs...)
	}
	if customerID != 0 {
		conditions = append(conditions, `p.customer_id = ?`)
		args = append(args, customerID)
	}
	if !includeArchived {
		conditions = append(conditions, `p.archived_at IS NULL`)
	}
	query += whereClause(conditions) + ` ORDER BY c.name COLLATE NOCASE, p.name COLLATE NOCASE`

	rows, err := db.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var projects []domain.Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		projects = append(projects, p)
	}
	return projects, rows.Err()
}

func scanProject(row rowScanner) (domain.Project, error) {
	var p domain.Project
	var archivedAt sql.NullString
	var createdAt string
	var billable int
	err := row.Scan(&p.ID, &p.CustomerID, &p.Name, &p.Code, &p.ColourKey, &p.Icon, &billable,
		&p.RateMinor, &p.RoundingRule, &p.BudgetSeconds, &p.BudgetMinor,
		&archivedAt, &createdAt, &p.CustomerName, &p.Currency)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Project{}, ErrNotFound
	}
	if err != nil {
		return domain.Project{}, err
	}
	p.BillableDefault = billable != 0
	if p.ArchivedAt, err = nullableTime(archivedAt); err != nil {
		return domain.Project{}, err
	}
	if p.CreatedAt, err = parseTime(createdAt); err != nil {
		return domain.Project{}, err
	}
	return p, nil
}

// --------------------------------------------------------------- assignments --

// CreateAssignment inserts an assignment.
func (db *DB) CreateAssignment(ctx context.Context, a domain.Assignment) (domain.Assignment, error) {
	return CreateAssignmentTx(ctx, db.write, a)
}

// CreateAssignmentTx inserts an assignment using the given executor.
func CreateAssignmentTx(ctx context.Context, db Execer, a domain.Assignment) (domain.Assignment, error) {
	now := time.Now()
	res, err := db.ExecContext(ctx, `
		INSERT INTO assignments (project_id, name, code, colour_key, icon, billable_default,
		                         rate_minor, sort_order, favourite, finished_on, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ProjectID, a.Name, a.Code, a.ColourKey, a.Icon, boolToInt(a.BillableDefault),
		a.RateMinor, a.SortOrder, boolToInt(a.Favourite), a.FinishedOn, formatTime(now))
	if err != nil {
		return domain.Assignment{}, fmt.Errorf("create assignment: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.Assignment{}, err
	}
	a.ID = id
	a.CreatedAt = now
	return a, nil
}

// UpdateAssignment saves the editable fields of an assignment.
func (db *DB) UpdateAssignment(ctx context.Context, a domain.Assignment) error {
	return UpdateAssignmentTx(ctx, db.write, a)
}

// UpdateAssignmentTx is UpdateAssignment on the caller's executor.
func UpdateAssignmentTx(ctx context.Context, db Execer, a domain.Assignment) error {
	res, err := db.ExecContext(ctx, `
		UPDATE assignments SET project_id = ?, name = ?, code = ?, colour_key = ?, icon = ?,
		       billable_default = ?, rate_minor = ?, sort_order = ?, favourite = ?,
		       finished_on = ?
		WHERE id = ?`,
		a.ProjectID, a.Name, a.Code, a.ColourKey, a.Icon, boolToInt(a.BillableDefault),
		a.RateMinor, a.SortOrder, boolToInt(a.Favourite), a.FinishedOn, a.ID)
	if err != nil {
		return fmt.Errorf("update assignment: %w", err)
	}
	return requireOneRow(res)
}

// SetAssignmentArchived archives or restores an assignment.
func (db *DB) SetAssignmentArchived(ctx context.Context, id int64, archived bool) error {
	return SetAssignmentArchivedTx(ctx, db.write, id, archived)
}

// SetAssignmentArchivedTx is SetAssignmentArchived on the caller's executor.
func SetAssignmentArchivedTx(ctx context.Context, db Execer, id int64, archived bool) error {
	var res sql.Result
	var err error
	if archived {
		res, err = db.ExecContext(ctx,
			`UPDATE assignments SET archived_at = ? WHERE id = ?`, formatTime(time.Now()), id)
	} else {
		res, err = db.ExecContext(ctx, `UPDATE assignments SET archived_at = NULL WHERE id = ?`, id)
	}
	if err != nil {
		return err
	}
	return requireOneRow(res)
}

// assignmentSelect joins up to the customer so that every assignment carries the
// full path needed for display, pickers and exports without a second query.
//
// Every query that scans an assignment uses this, including the two that add a
// further join of their own - SQL is happy to take another JOIN after these.
// They each carried their own copy of the column list until adding one column
// broke both of them at once, in a Scan that counted sixteen destinations and
// was handed seventeen.
const assignmentSelect = `
	SELECT a.id, a.project_id, a.name, a.code, a.colour_key, a.icon, a.billable_default,
	       a.rate_minor, a.sort_order, a.favourite, a.finished_on, a.archived_at, a.created_at,
	       p.name, p.customer_id, c.name, c.currency
	FROM assignments a
	JOIN projects  p ON p.id = a.project_id
	JOIN customers c ON c.id = p.customer_id`

// GetAssignment loads one assignment with its project and customer names.
func (db *DB) GetAssignment(ctx context.Context, id int64) (domain.Assignment, error) {
	row := db.read.QueryRowContext(ctx, assignmentSelect+` WHERE a.id = ?`, id)
	return scanAssignment(row)
}

// ListAssignments returns assignments within the actor's scope, optionally
// filtered to one project. Favourites sort first, since the point of marking one
// is to reach it quickly.
func (db *DB) ListAssignments(ctx context.Context, scope Scope, projectID int64, includeArchived bool) ([]domain.Assignment, error) {
	query := assignmentSelect
	var args []any
	var conditions []string
	// As the project list above.
	if scoped, scopeArgs := scope.condition("a.project_id", "p.customer_id", ""); scoped != "" {
		conditions = append(conditions, scoped)
		args = append(args, scopeArgs...)
	}
	if projectID != 0 {
		conditions = append(conditions, `a.project_id = ?`)
		args = append(args, projectID)
	}
	if !includeArchived {
		conditions = append(conditions, `a.archived_at IS NULL`)
	}
	query += whereClause(conditions) +
		` ORDER BY a.favourite DESC, c.name COLLATE NOCASE, p.name COLLATE NOCASE,
		           a.sort_order, a.name COLLATE NOCASE`

	rows, err := db.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list assignments: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var assignments []domain.Assignment
	for rows.Next() {
		a, err := scanAssignment(rows)
		if err != nil {
			return nil, err
		}
		assignments = append(assignments, a)
	}
	return assignments, rows.Err()
}

func scanAssignment(row rowScanner) (domain.Assignment, error) {
	var a domain.Assignment
	var archivedAt sql.NullString
	var createdAt string
	var billable, favourite int
	err := row.Scan(&a.ID, &a.ProjectID, &a.Name, &a.Code, &a.ColourKey, &a.Icon, &billable,
		&a.RateMinor, &a.SortOrder, &favourite, &a.FinishedOn, &archivedAt, &createdAt,
		&a.ProjectName, &a.CustomerID, &a.CustomerName, &a.Currency)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Assignment{}, ErrNotFound
	}
	if err != nil {
		return domain.Assignment{}, err
	}
	a.BillableDefault = billable != 0
	a.Favourite = favourite != 0
	if a.ArchivedAt, err = nullableTime(archivedAt); err != nil {
		return domain.Assignment{}, err
	}
	if a.CreatedAt, err = parseTime(createdAt); err != nil {
		return domain.Assignment{}, err
	}
	return a, nil
}

// ------------------------------------------------------------------ settings --

// Settings holds the instance-wide defaults from the single settings row.
type Settings struct {
	DefaultCurrency  string
	DefaultRounding  string
	DefaultRateMinor int64
	WeekStart        int
	MaxTimerSeconds  int64
	// IdleSeconds is how long a stretch the application saw nothing has to be
	// before the page reports it. Zero turns idle observation off entirely, as
	// zero turns off the long-timer flag.
	IdleSeconds int64
	// RemindersEnabled and ReminderHour drive the end-of-day and end-of-week
	// nudges: whether to show them at all, and from which hour of the person's
	// own local day.
	RemindersEnabled bool
	ReminderHour     int
	// Display toggles an administrator sets for the whole instance. A clock in
	// the header is useful to some people and a distraction to others, so it is
	// a choice rather than a decision made for everyone by the designer.
	ShowClock       bool
	ShowTimeAndDate bool
	// NavPosition is "top" or "left".
	NavPosition string
	// ClockFormat is "auto", "24h" or "12h"; DateFormat is "auto", "iso", "dmy"
	// or "mdy". "auto" means "whatever the interface language uses", which is
	// what the application did before these columns existed.
	ClockFormat string
	DateFormat  string
	// DayStartHour and DayEndHour bound the day pane's default window.
	DayStartHour int
	DayEndHour   int
	// DayOverflow is "expand" or "arrows": what the day pane does with time
	// recorded outside that window.
	DayOverflow string
	// WeekendRecording is whether time may be recorded on a Saturday or a
	// Sunday at all. False refuses new and moved time there; it never touches
	// time already recorded on one, which stays editable and deletable.
	WeekendRecording bool
	// ExpectedWeeklyMinutes is a full working week, for saying whether one is
	// on track. Zero turns the comparison off entirely.
	ExpectedWeeklyMinutes int
	// BalanceStartsOn is the day the running over-or-under begins counting,
	// as an ISO date. Empty shows no balance at all, which is the default: a
	// running figure is read as hours owed, in both directions, by people who
	// did not choose to be measured that way.
	BalanceStartsOn string
	// WeekendColour is the entity palette key the day numbers of a weekend are
	// drawn in: "red", "blue", "slate" and so on. A key rather than a colour,
	// so each theme maps it to a value that works on its own background.
	WeekendColour string
	// TimesheetOrder is "asc" or "desc": the direction a compiled timesheet's
	// days run in. An instance default, overridable on one export.
	TimesheetOrder string
	// BackupPassword encrypts a backup archive, or is empty for a plain one.
	// It is deliberately never rendered back into a form
	// (docs/adr/0030-encrypted-backup-archives.md).
	BackupPassword string
}

// GetSettings reads the single settings row.
func (db *DB) GetSettings(ctx context.Context) (Settings, error) {
	var s Settings
	var showClock, showTimeAndDate, remindersEnabled, weekendRecording int
	err := db.read.QueryRowContext(ctx, `
		SELECT default_currency, default_rounding, default_rate_minor, week_start,
		       max_timer_seconds, idle_seconds, reminders_enabled, reminder_hour,
		       show_clock, show_time_and_date,
		       nav_position, clock_format, date_format,
		       day_start_hour, day_end_hour, day_overflow,
		       weekend_recording, weekend_colour, expected_weekly_minutes,
		       balance_starts_on, timesheet_order, backup_password
		FROM settings WHERE id = 1`).
		Scan(&s.DefaultCurrency, &s.DefaultRounding, &s.DefaultRateMinor, &s.WeekStart,
			&s.MaxTimerSeconds, &s.IdleSeconds, &remindersEnabled, &s.ReminderHour,
			&showClock, &showTimeAndDate,
			&s.NavPosition, &s.ClockFormat, &s.DateFormat,
			&s.DayStartHour, &s.DayEndHour, &s.DayOverflow,
			&weekendRecording, &s.WeekendColour, &s.ExpectedWeeklyMinutes,
			&s.BalanceStartsOn, &s.TimesheetOrder, &s.BackupPassword)
	if err != nil {
		return Settings{}, fmt.Errorf("read settings: %w", err)
	}
	s.RemindersEnabled = remindersEnabled != 0
	s.ShowClock = showClock != 0
	s.ShowTimeAndDate = showTimeAndDate != 0
	s.WeekendRecording = weekendRecording != 0
	return s, nil
}

// UpdateSettings saves the instance-wide defaults.
func (db *DB) UpdateSettings(ctx context.Context, s Settings) error {
	return UpdateSettingsTx(ctx, db.write, s)
}

// UpdateSettingsTx is UpdateSettings on the caller's executor.
func UpdateSettingsTx(ctx context.Context, db Execer, s Settings) error {
	_, err := db.ExecContext(ctx, `
		UPDATE settings SET default_currency = ?, default_rounding = ?, default_rate_minor = ?,
		       week_start = ?, max_timer_seconds = ?, idle_seconds = ?,
		       reminders_enabled = ?, reminder_hour = ?,
		       show_clock = ?, show_time_and_date = ?,
		       nav_position = ?, clock_format = ?, date_format = ?,
		       day_start_hour = ?, day_end_hour = ?, day_overflow = ?,
		       weekend_recording = ?, weekend_colour = ?,
		       expected_weekly_minutes = ?, balance_starts_on = ?,
		       timesheet_order = ?, backup_password = ?
		WHERE id = 1`,
		s.DefaultCurrency, s.DefaultRounding, s.DefaultRateMinor, s.WeekStart,
		s.MaxTimerSeconds, s.IdleSeconds,
		boolToInt(s.RemindersEnabled), s.ReminderHour,
		boolToInt(s.ShowClock), boolToInt(s.ShowTimeAndDate),
		s.NavPosition, s.ClockFormat, s.DateFormat,
		s.DayStartHour, s.DayEndHour, s.DayOverflow,
		boolToInt(s.WeekendRecording), s.WeekendColour,
		s.ExpectedWeeklyMinutes, s.BalanceStartsOn,
		s.TimesheetOrder, s.BackupPassword)
	return err
}

// ------------------------------------------------------------------- helpers --

// boolToInt converts a Go bool to the integer SQLite stores.
func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// whereClause assembles an optional WHERE from a list of already-parameterised
// conditions. The conditions are always literals from this package; user input
// only ever travels as a bound argument.
func whereClause(conditions []string) string {
	if len(conditions) == 0 {
		return ""
	}
	clause := " WHERE " + conditions[0]
	for _, c := range conditions[1:] {
		clause += " AND " + c
	}
	return clause
}

// requireOneRow turns "the UPDATE matched nothing" into ErrNotFound, so a caller
// updating a record that has been deleted underneath them gets a clear answer
// instead of a silent success.
func requireOneRow(res sql.Result) error {
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateUserPresentation saves the presentation choices a person makes for
// themselves.
//
// Separate from UpdateUserPreferences, which saves the theme, the zone and the
// language, because these six are the ones that were the instance's until the
// account was given the option: an empty string, or a negative hour, stores
// "no preference" and leaves the instance deciding.
func (db *DB) UpdateUserPresentation(ctx context.Context, id int64, p domain.User) error {
	_, err := db.write.ExecContext(ctx, `
		UPDATE users SET clock_format = ?, date_format = ?, nav_position = ?,
		                 day_overflow = ?, day_start_hour = ?, day_end_hour = ?,
		                 expected_weekly_minutes = ?, balance_starts_on = ?
		WHERE id = ?`,
		p.ClockFormat, p.DateFormat, p.NavPosition, p.DayOverflow,
		p.DayStartHour, p.DayEndHour, p.ExpectedWeeklyMinutes,
		p.BalanceStartsOn, id)
	return err
}
