ALTER TABLE IF EXISTS task_recurrences
	ADD COLUMN IF NOT EXISTS specific_dates JSONB NOT NULL DEFAULT '[]'::jsonb;

DO $$
BEGIN
	IF EXISTS (
		SELECT 1
		FROM information_schema.tables
		WHERE table_schema = current_schema()
			AND table_name = 'task_recurrence_dates'
	) THEN
		UPDATE task_recurrences r
		SET specific_dates = COALESCE(d.dates, '[]'::jsonb)
		FROM (
			SELECT
				rrd.recurrence_id,
				jsonb_agg(to_char(rrd.recurrence_date, 'YYYY-MM-DD') ORDER BY rrd.recurrence_date) AS dates
			FROM task_recurrence_dates rrd
			GROUP BY rrd.recurrence_id
		) d
		WHERE r.id = d.recurrence_id;
	END IF;
END;
$$;

DROP INDEX IF EXISTS idx_task_recurrence_dates_date;
DROP TABLE IF EXISTS task_recurrence_dates;
