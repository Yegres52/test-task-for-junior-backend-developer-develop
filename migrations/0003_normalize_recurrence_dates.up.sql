CREATE TABLE IF NOT EXISTS task_recurrence_dates (
	recurrence_id BIGINT NOT NULL,
	recurrence_date DATE NOT NULL,
	PRIMARY KEY (recurrence_id, recurrence_date),
	CONSTRAINT fk_task_recurrence_dates_recurrence
		FOREIGN KEY (recurrence_id)
		REFERENCES task_recurrences(id)
		ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_task_recurrence_dates_date
	ON task_recurrence_dates (recurrence_date);

DO $$
BEGIN
	IF EXISTS (
		SELECT 1
		FROM information_schema.columns
		WHERE table_schema = current_schema()
			AND table_name = 'task_recurrences'
			AND column_name = 'specific_dates'
	) THEN
		INSERT INTO task_recurrence_dates (recurrence_id, recurrence_date)
		SELECT
			r.id,
			to_date(d.value, 'YYYY-MM-DD')
		FROM task_recurrences r
		CROSS JOIN LATERAL jsonb_array_elements_text(COALESCE(r.specific_dates, '[]'::jsonb)) AS d(value)
		ON CONFLICT DO NOTHING;

		ALTER TABLE task_recurrences
			DROP COLUMN specific_dates;
	END IF;
END;
$$;
