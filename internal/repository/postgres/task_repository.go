package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	taskdomain "example.com/taskservice/internal/domain/task"
)

const (
	dateLayout = "2006-01-02"
)

type Repository struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) Create(ctx context.Context, task *taskdomain.Task) (*taskdomain.Task, error) {
	const query = `
		WITH inserted AS (
			INSERT INTO tasks (title, description, status, due_date, recurrence_id, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id, title, description, status, due_date, recurrence_id, created_at, updated_at
		)
		SELECT
			t.id, t.title, t.description, t.status, t.due_date, t.recurrence_id, t.created_at, t.updated_at,
			r.type, r.every_n_days, r.day_of_month, r.month_parity, rd.specific_dates, r.timezone, r.start_date
		FROM inserted t
		LEFT JOIN task_recurrences r ON r.id = t.recurrence_id
		LEFT JOIN LATERAL (
			SELECT COALESCE(
				jsonb_agg(to_char(rrd.recurrence_date, 'YYYY-MM-DD') ORDER BY rrd.recurrence_date),
				'[]'::jsonb
			) AS specific_dates
			FROM task_recurrence_dates rrd
			WHERE rrd.recurrence_id = r.id
		) rd ON true
	`

	row := r.pool.QueryRow(ctx, query, task.Title, task.Description, task.Status, task.DueDate, task.RecurrenceID, task.CreatedAt, task.UpdatedAt)
	created, err := scanTask(row)
	if err != nil {
		return nil, err
	}

	return created, nil
}

func (r *Repository) CreateIfNotExists(ctx context.Context, task *taskdomain.Task) (*taskdomain.Task, bool, error) {
	const query = `
		WITH inserted AS (
			INSERT INTO tasks (title, description, status, due_date, recurrence_id, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (recurrence_id, due_date) WHERE recurrence_id IS NOT NULL DO NOTHING
			RETURNING id, title, description, status, due_date, recurrence_id, created_at, updated_at
		)
		SELECT
			t.id, t.title, t.description, t.status, t.due_date, t.recurrence_id, t.created_at, t.updated_at,
			r.type, r.every_n_days, r.day_of_month, r.month_parity, rd.specific_dates, r.timezone, r.start_date
		FROM inserted t
		LEFT JOIN task_recurrences r ON r.id = t.recurrence_id
		LEFT JOIN LATERAL (
			SELECT COALESCE(
				jsonb_agg(to_char(rrd.recurrence_date, 'YYYY-MM-DD') ORDER BY rrd.recurrence_date),
				'[]'::jsonb
			) AS specific_dates
			FROM task_recurrence_dates rrd
			WHERE rrd.recurrence_id = r.id
		) rd ON true
	`

	row := r.pool.QueryRow(ctx, query, task.Title, task.Description, task.Status, task.DueDate, task.RecurrenceID, task.CreatedAt, task.UpdatedAt)
	created, err := scanTask(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, err
	}

	return created, true, nil
}

func (r *Repository) CreateRecurrenceRule(ctx context.Context, rule *taskdomain.RecurrenceRule) (*taskdomain.RecurrenceRule, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	const query = `
		INSERT INTO task_recurrences (
			title, description, status, type,
			every_n_days, day_of_month, month_parity,
			timezone, start_date, next_run_date, active, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		RETURNING id
	`

	var recurrenceID int64
	if err := tx.QueryRow(
		ctx,
		query,
		rule.Title,
		rule.Description,
		rule.Status,
		rule.Schedule.Type,
		nullableInt(rule.Schedule.EveryNDays),
		nullableInt(rule.Schedule.DayOfMonth),
		nullableString(string(rule.Schedule.MonthParity)),
		recurrenceTimezone(rule.Schedule.Timezone),
		rule.Schedule.StartDate,
		rule.NextRunDate,
		rule.Active,
		rule.CreatedAt,
		rule.UpdatedAt,
	).Scan(&recurrenceID); err != nil {
		return nil, err
	}

	if err := replaceRecurrenceDatesTx(ctx, tx, recurrenceID, rule.Schedule.SpecificDates); err != nil {
		return nil, err
	}

	created, err := getRecurrenceRuleByIDTx(ctx, tx, recurrenceID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return created, nil
}

func (r *Repository) UpdateRecurrenceRule(ctx context.Context, rule *taskdomain.RecurrenceRule) (*taskdomain.RecurrenceRule, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	const query = `
		UPDATE task_recurrences
		SET title = $1,
			description = $2,
			status = $3,
			type = $4,
			every_n_days = $5,
			day_of_month = $6,
			month_parity = $7,
			timezone = $8,
			start_date = $9,
			next_run_date = $10,
			active = $11,
			updated_at = $12
		WHERE id = $13
		RETURNING id
	`

	var updatedID int64
	if err := tx.QueryRow(
		ctx,
		query,
		rule.Title,
		rule.Description,
		rule.Status,
		rule.Schedule.Type,
		nullableInt(rule.Schedule.EveryNDays),
		nullableInt(rule.Schedule.DayOfMonth),
		nullableString(string(rule.Schedule.MonthParity)),
		recurrenceTimezone(rule.Schedule.Timezone),
		rule.Schedule.StartDate,
		rule.NextRunDate,
		rule.Active,
		rule.UpdatedAt,
		rule.ID,
	).Scan(&updatedID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, taskdomain.ErrNotFound
		}
		return nil, err
	}

	if err := replaceRecurrenceDatesTx(ctx, tx, updatedID, rule.Schedule.SpecificDates); err != nil {
		return nil, err
	}

	updated, err := getRecurrenceRuleByIDTx(ctx, tx, updatedID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return updated, nil
}

func (r *Repository) ListDueRecurrenceRules(ctx context.Context, dueAtOrBefore time.Time, limit int) ([]taskdomain.RecurrenceRule, error) {
	const query = `
		SELECT
			r.id, r.title, r.description, r.status, r.type,
			r.every_n_days, r.day_of_month, r.month_parity, rd.specific_dates, r.timezone,
			r.start_date, r.next_run_date, r.active, r.created_at, r.updated_at
		FROM task_recurrences r
		LEFT JOIN LATERAL (
			SELECT COALESCE(
				jsonb_agg(to_char(rrd.recurrence_date, 'YYYY-MM-DD') ORDER BY rrd.recurrence_date),
				'[]'::jsonb
			) AS specific_dates
			FROM task_recurrence_dates rrd
			WHERE rrd.recurrence_id = r.id
		) rd ON true
		WHERE r.active = true
			AND r.next_run_date IS NOT NULL
			AND r.next_run_date <= $1
		ORDER BY r.next_run_date ASC, r.id ASC
		LIMIT $2
	`

	rows, err := r.pool.Query(ctx, query, dueAtOrBefore, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	rules := make([]taskdomain.RecurrenceRule, 0)
	for rows.Next() {
		rule, err := scanRecurrenceRule(rows)
		if err != nil {
			return nil, err
		}
		rules = append(rules, *rule)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return rules, nil
}

func (r *Repository) UpdateRecurrenceRuleNextRun(ctx context.Context, ruleID int64, nextRunDate *time.Time, active bool, updatedAt time.Time) error {
	const query = `
		UPDATE task_recurrences
		SET next_run_date = $1,
			active = $2,
			updated_at = $3
		WHERE id = $4
	`

	_, err := r.pool.Exec(ctx, query, nextRunDate, active, updatedAt, ruleID)
	return err
}

func (r *Repository) DeleteRecurrenceTasksAfterDate(ctx context.Context, recurrenceID int64, date time.Time) error {
	const query = `
		DELETE FROM tasks
		WHERE recurrence_id = $1
			AND due_date > $2
	`

	_, err := r.pool.Exec(ctx, query, recurrenceID, date)
	return err
}

func (r *Repository) DeleteSeries(ctx context.Context, recurrenceID int64) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `DELETE FROM tasks WHERE recurrence_id = $1`, recurrenceID); err != nil {
		return err
	}

	result, err := tx.Exec(ctx, `DELETE FROM task_recurrences WHERE id = $1`, recurrenceID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return taskdomain.ErrNotFound
	}

	return tx.Commit(ctx)
}

func (r *Repository) GetByID(ctx context.Context, id int64) (*taskdomain.Task, error) {
	const query = `
		SELECT
			t.id, t.title, t.description, t.status, t.due_date, t.recurrence_id, t.created_at, t.updated_at,
			r.type, r.every_n_days, r.day_of_month, r.month_parity, rd.specific_dates, r.timezone, r.start_date
		FROM tasks t
		LEFT JOIN task_recurrences r ON r.id = t.recurrence_id
		LEFT JOIN LATERAL (
			SELECT COALESCE(
				jsonb_agg(to_char(rrd.recurrence_date, 'YYYY-MM-DD') ORDER BY rrd.recurrence_date),
				'[]'::jsonb
			) AS specific_dates
			FROM task_recurrence_dates rrd
			WHERE rrd.recurrence_id = r.id
		) rd ON true
		WHERE t.id = $1
	`

	row := r.pool.QueryRow(ctx, query, id)
	found, err := scanTask(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, taskdomain.ErrNotFound
		}

		return nil, err
	}

	return found, nil
}

func (r *Repository) Update(ctx context.Context, task *taskdomain.Task) (*taskdomain.Task, error) {
	const query = `
		WITH updated AS (
			UPDATE tasks
			SET title = $1,
				description = $2,
				status = $3,
				updated_at = $4
			WHERE id = $5
			RETURNING id, title, description, status, due_date, recurrence_id, created_at, updated_at
		)
		SELECT
			t.id, t.title, t.description, t.status, t.due_date, t.recurrence_id, t.created_at, t.updated_at,
			r.type, r.every_n_days, r.day_of_month, r.month_parity, rd.specific_dates, r.timezone, r.start_date
		FROM updated t
		LEFT JOIN task_recurrences r ON r.id = t.recurrence_id
		LEFT JOIN LATERAL (
			SELECT COALESCE(
				jsonb_agg(to_char(rrd.recurrence_date, 'YYYY-MM-DD') ORDER BY rrd.recurrence_date),
				'[]'::jsonb
			) AS specific_dates
			FROM task_recurrence_dates rrd
			WHERE rrd.recurrence_id = r.id
		) rd ON true
	`

	row := r.pool.QueryRow(ctx, query, task.Title, task.Description, task.Status, task.UpdatedAt, task.ID)
	updated, err := scanTask(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, taskdomain.ErrNotFound
		}

		return nil, err
	}

	return updated, nil
}

func (r *Repository) Delete(ctx context.Context, id int64) error {
	const query = `DELETE FROM tasks WHERE id = $1`

	result, err := r.pool.Exec(ctx, query, id)
	if err != nil {
		return err
	}

	if result.RowsAffected() == 0 {
		return taskdomain.ErrNotFound
	}

	return nil
}

func (r *Repository) List(ctx context.Context) ([]taskdomain.Task, error) {
	const query = `
		SELECT
			t.id, t.title, t.description, t.status, t.due_date, t.recurrence_id, t.created_at, t.updated_at,
			r.type, r.every_n_days, r.day_of_month, r.month_parity, rd.specific_dates, r.timezone, r.start_date
		FROM tasks t
		LEFT JOIN task_recurrences r ON r.id = t.recurrence_id
		LEFT JOIN LATERAL (
			SELECT COALESCE(
				jsonb_agg(to_char(rrd.recurrence_date, 'YYYY-MM-DD') ORDER BY rrd.recurrence_date),
				'[]'::jsonb
			) AS specific_dates
			FROM task_recurrence_dates rrd
			WHERE rrd.recurrence_id = r.id
		) rd ON true
		ORDER BY t.id DESC
	`

	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tasks := make([]taskdomain.Task, 0)
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}

		tasks = append(tasks, *task)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return tasks, nil
}

type taskScanner interface {
	Scan(dest ...any) error
}

func scanTask(scanner taskScanner) (*taskdomain.Task, error) {
	var (
		task            taskdomain.Task
		status          string
		dueDate         *time.Time
		recurrenceID    *int64
		recurrenceType  *string
		everyNDays      *int32
		dayOfMonth      *int32
		monthParity     *string
		specificDates   []byte
		recurrenceTZ    *string
		recurrenceStart *time.Time
	)

	if err := scanner.Scan(
		&task.ID,
		&task.Title,
		&task.Description,
		&status,
		&dueDate,
		&recurrenceID,
		&task.CreatedAt,
		&task.UpdatedAt,
		&recurrenceType,
		&everyNDays,
		&dayOfMonth,
		&monthParity,
		&specificDates,
		&recurrenceTZ,
		&recurrenceStart,
	); err != nil {
		return nil, err
	}

	task.Status = taskdomain.Status(status)
	if dueDate != nil {
		d := dateOnly(*dueDate)
		task.DueDate = &d
	}
	task.RecurrenceID = recurrenceID

	if recurrenceType != nil {
		schedule := taskdomain.Recurrence{
			Type: taskdomain.RecurrenceType(*recurrenceType),
		}
		if everyNDays != nil {
			schedule.EveryNDays = int(*everyNDays)
		}
		if dayOfMonth != nil {
			schedule.DayOfMonth = int(*dayOfMonth)
		}
		if monthParity != nil {
			schedule.MonthParity = taskdomain.MonthParity(*monthParity)
		}
		schedule.Timezone = recurrenceTimezone(derefStringPtr(recurrenceTZ))
		if recurrenceStart != nil {
			d := dateOnly(*recurrenceStart)
			schedule.StartDate = d
		}

		dates, err := deserializeSpecificDates(specificDates)
		if err != nil {
			return nil, err
		}
		schedule.SpecificDates = dates
		task.Recurrence = &schedule
	}

	return &task, nil
}

func scanRecurrenceRule(scanner taskScanner) (*taskdomain.RecurrenceRule, error) {
	var (
		rule           taskdomain.RecurrenceRule
		status         string
		recurrenceType string
		everyNDays     *int32
		dayOfMonth     *int32
		monthParity    *string
		specificDates  []byte
		timezone       string
		startDate      time.Time
		nextRunDate    *time.Time
	)

	if err := scanner.Scan(
		&rule.ID,
		&rule.Title,
		&rule.Description,
		&status,
		&recurrenceType,
		&everyNDays,
		&dayOfMonth,
		&monthParity,
		&specificDates,
		&timezone,
		&startDate,
		&nextRunDate,
		&rule.Active,
		&rule.CreatedAt,
		&rule.UpdatedAt,
	); err != nil {
		return nil, err
	}

	rule.Status = taskdomain.Status(status)
	rule.Schedule.Type = taskdomain.RecurrenceType(recurrenceType)
	rule.Schedule.StartDate = dateOnly(startDate)
	if everyNDays != nil {
		rule.Schedule.EveryNDays = int(*everyNDays)
	}
	if dayOfMonth != nil {
		rule.Schedule.DayOfMonth = int(*dayOfMonth)
	}
	if monthParity != nil {
		rule.Schedule.MonthParity = taskdomain.MonthParity(*monthParity)
	}
	rule.Schedule.Timezone = recurrenceTimezone(timezone)

	dates, err := deserializeSpecificDates(specificDates)
	if err != nil {
		return nil, err
	}
	rule.Schedule.SpecificDates = dates
	if nextRunDate != nil {
		d := dateOnly(*nextRunDate)
		rule.NextRunDate = &d
	}

	return &rule, nil
}

func getRecurrenceRuleByIDTx(ctx context.Context, tx pgx.Tx, recurrenceID int64) (*taskdomain.RecurrenceRule, error) {
	const query = `
		SELECT
			r.id, r.title, r.description, r.status, r.type,
			r.every_n_days, r.day_of_month, r.month_parity, rd.specific_dates, r.timezone,
			r.start_date, r.next_run_date, r.active, r.created_at, r.updated_at
		FROM task_recurrences r
		LEFT JOIN LATERAL (
			SELECT COALESCE(
				jsonb_agg(to_char(rrd.recurrence_date, 'YYYY-MM-DD') ORDER BY rrd.recurrence_date),
				'[]'::jsonb
			) AS specific_dates
			FROM task_recurrence_dates rrd
			WHERE rrd.recurrence_id = r.id
		) rd ON true
		WHERE r.id = $1
	`

	row := tx.QueryRow(ctx, query, recurrenceID)
	rule, err := scanRecurrenceRule(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, taskdomain.ErrNotFound
		}
		return nil, err
	}

	return rule, nil
}

func replaceRecurrenceDatesTx(ctx context.Context, tx pgx.Tx, recurrenceID int64, dates []time.Time) error {
	if _, err := tx.Exec(ctx, `DELETE FROM task_recurrence_dates WHERE recurrence_id = $1`, recurrenceID); err != nil {
		return err
	}

	if len(dates) == 0 {
		return nil
	}

	for i := range dates {
		d := dateOnly(dates[i])
		if _, err := tx.Exec(
			ctx,
			`INSERT INTO task_recurrence_dates (recurrence_id, recurrence_date) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			recurrenceID,
			d,
		); err != nil {
			return err
		}
	}

	return nil
}

func deserializeSpecificDates(payload []byte) ([]time.Time, error) {
	if len(payload) == 0 {
		return nil, nil
	}

	var encoded []string
	if err := json.Unmarshal(payload, &encoded); err != nil {
		return nil, err
	}

	decoded := make([]time.Time, 0, len(encoded))
	for i := range encoded {
		parsed, err := time.Parse(dateLayout, encoded[i])
		if err != nil {
			return nil, err
		}
		decoded = append(decoded, dateOnly(parsed))
	}

	return decoded, nil
}

func nullableInt(value int) *int {
	if value == 0 {
		return nil
	}
	copy := value
	return &copy
}

func nullableString(value string) *string {
	if value == "" {
		return nil
	}
	copy := value
	return &copy
}

func recurrenceTimezone(value string) string {
	if value == "" {
		return "UTC"
	}
	return value
}

func derefStringPtr(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func dateOnly(value time.Time) time.Time {
	year, month, day := value.UTC().Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}
