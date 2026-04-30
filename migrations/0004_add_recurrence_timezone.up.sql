ALTER TABLE task_recurrences
	ADD COLUMN IF NOT EXISTS timezone TEXT;

UPDATE task_recurrences
SET timezone = 'UTC'
WHERE timezone IS NULL OR btrim(timezone) = '';

ALTER TABLE task_recurrences
	ALTER COLUMN timezone SET DEFAULT 'UTC',
	ALTER COLUMN timezone SET NOT NULL;
