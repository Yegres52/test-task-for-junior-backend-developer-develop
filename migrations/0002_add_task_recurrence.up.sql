CREATE TABLE IF NOT EXISTS task_recurrences (
	id BIGSERIAL PRIMARY KEY,
	title TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	type TEXT NOT NULL,
	every_n_days INT,
	day_of_month INT,
	month_parity TEXT,
	specific_dates JSONB NOT NULL DEFAULT '[]'::jsonb,
	start_date DATE NOT NULL,
	next_run_date DATE,
	active BOOLEAN NOT NULL DEFAULT TRUE,
	created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE tasks
	ADD COLUMN IF NOT EXISTS due_date DATE,
	ADD COLUMN IF NOT EXISTS recurrence_id BIGINT;

ALTER TABLE tasks
	DROP CONSTRAINT IF EXISTS fk_tasks_recurrence,
	ADD CONSTRAINT fk_tasks_recurrence
		FOREIGN KEY (recurrence_id)
		REFERENCES task_recurrences(id)
		ON DELETE SET NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_tasks_recurrence_due_date_unique
	ON tasks (recurrence_id, due_date)
	WHERE recurrence_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_tasks_due_date ON tasks (due_date);
CREATE INDEX IF NOT EXISTS idx_task_recurrences_next_run ON task_recurrences (next_run_date) WHERE active = TRUE;
