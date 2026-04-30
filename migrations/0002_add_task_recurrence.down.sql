DROP INDEX IF EXISTS idx_tasks_recurrence_due_date_unique;
DROP INDEX IF EXISTS idx_tasks_due_date;
DROP INDEX IF EXISTS idx_task_recurrences_next_run;

ALTER TABLE IF EXISTS tasks
	DROP CONSTRAINT IF EXISTS fk_tasks_recurrence;

ALTER TABLE IF EXISTS tasks
	DROP COLUMN IF EXISTS due_date,
	DROP COLUMN IF EXISTS recurrence_id;

DROP TABLE IF EXISTS task_recurrences;
