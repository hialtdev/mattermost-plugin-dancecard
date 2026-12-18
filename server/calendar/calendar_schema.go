package calendar

import "fmt"

// One schema for channel, personal and team calendars (D-51). This migration
// deliberately raises the reader floor: old workers assume channel ownership.
var calendarMigration = sqlMigration{version: 6, readableFrom: 6, statements: calendarSchemaStatements()}

func calendarSchemaStatements() []string {
	q := []string{
		`CREATE TABLE dancecard_calendars (id varchar(28) PRIMARY KEY, kind varchar(8) NOT NULL CHECK(kind IN ('channel','personal','team')), owner_id varchar(26) NOT NULL CHECK(owner_id ~ '^[a-z0-9]{26}$'), UNIQUE(kind,owner_id), CHECK(id=(CASE kind WHEN 'channel' THEN 'c:' WHEN 'personal' THEN 'p:' ELSE 't:' END)||owner_id))`,
		`INSERT INTO dancecard_calendars SELECT 'c:'||id,'channel',id FROM dancecard_channels`,
		`INSERT INTO dancecard_calendars SELECT DISTINCT 'c:'||channel_id,'channel',channel_id FROM dancecard_attendee_invitations_sent ON CONFLICT DO NOTHING`,
		`INSERT INTO dancecard_calendars SELECT DISTINCT 'c:'||(i->'event'->>'channel_id'),'channel',i->'event'->>'channel_id' FROM dancecard_attendee_notices n CROSS JOIN LATERAL jsonb_array_elements(n.items) i WHERE n.claimed_at IS NULL ON CONFLICT DO NOTHING`,
		`CREATE TABLE dancecard_calendar_preferences (user_id varchar(26) NOT NULL CHECK(user_id ~ '^[a-z0-9]{26}$'), team_id varchar(26) NOT NULL CHECK(team_id='' OR team_id ~ '^[a-z0-9]{26}$'), revision bigint NOT NULL CHECK(revision>0), data jsonb NOT NULL, PRIMARY KEY(user_id,team_id))`,
	}
	// Every row that already carries a channel gets its reference without
	// touching object JSON, IDs, revisions, keys or history timestamps.
	for _, table := range []string{"events", "series", "occurrences", "event_months", "occurrence_months", "reminders", "attendee_invitations_sent"} {
		q = append(q,
			fmt.Sprintf("ALTER TABLE dancecard_%s ADD COLUMN calendar_id varchar(28)", table),
			fmt.Sprintf("UPDATE dancecard_%s SET calendar_id='c:'||channel_id", table),
			fmt.Sprintf("ALTER TABLE dancecard_%s ALTER COLUMN calendar_id SET NOT NULL, ALTER COLUMN channel_id DROP NOT NULL, ADD FOREIGN KEY(calendar_id) REFERENCES dancecard_calendars(id), ADD CHECK((channel_id IS NOT NULL AND calendar_id='c:'||channel_id) OR (channel_id IS NULL AND left(calendar_id,2)<>'c:'))", table),
		)
	}
	for _, table := range []string{"events", "series", "reminders"} {
		q = append(q, fmt.Sprintf("ALTER TABLE dancecard_%s ADD UNIQUE(id,calendar_id)", table))
	}
	q = append(q,
		`ALTER TABLE dancecard_occurrences ADD UNIQUE(id,calendar_id), ADD UNIQUE(id,series_id,calendar_id), ADD FOREIGN KEY(series_id,calendar_id) REFERENCES dancecard_series(id,calendar_id) ON DELETE CASCADE`,
		`ALTER TABLE dancecard_event_months ADD FOREIGN KEY(event_id,calendar_id) REFERENCES dancecard_events(id,calendar_id) ON DELETE CASCADE`,
		`ALTER TABLE dancecard_occurrence_months ADD FOREIGN KEY(occurrence_id,calendar_id) REFERENCES dancecard_occurrences(id,calendar_id) ON DELETE CASCADE`,
		`ALTER TABLE dancecard_reminders ADD FOREIGN KEY(event_id,calendar_id) REFERENCES dancecard_events(id,calendar_id) ON DELETE CASCADE, ADD FOREIGN KEY(series_id,calendar_id) REFERENCES dancecard_series(id,calendar_id) ON DELETE CASCADE, ADD CHECK(left(calendar_id,2)='c:' OR kind='personal')`,
	)
	for _, table := range []string{"reminder_sends", "reminder_recipient_sends"} {
		q = append(q,
			fmt.Sprintf("ALTER TABLE dancecard_%s ADD COLUMN calendar_id varchar(28)", table),
			fmt.Sprintf("UPDATE dancecard_%s s SET calendar_id=r.calendar_id FROM dancecard_reminders r WHERE r.id=s.reminder_id", table),
			fmt.Sprintf("ALTER TABLE dancecard_%s ALTER COLUMN calendar_id SET NOT NULL, ADD FOREIGN KEY(reminder_id,calendar_id) REFERENCES dancecard_reminders(id,calendar_id) ON DELETE CASCADE", table),
			fmt.Sprintf("CREATE INDEX dancecard_%s_calendar ON dancecard_%s(calendar_id)", table, table),
		)
	}
	q = append(q, `ALTER TABLE dancecard_reminder_recipient_sends ADD CHECK(left(calendar_id,2)='c:')`)
	for _, table := range []string{"invitations", "responses"} {
		q = append(q,
			fmt.Sprintf("ALTER TABLE dancecard_%s ADD COLUMN calendar_id varchar(28)", table),
			fmt.Sprintf("UPDATE dancecard_%s a SET calendar_id=COALESCE((SELECT e.calendar_id FROM dancecard_events e WHERE e.id=a.event_id),(SELECT s.calendar_id FROM dancecard_series s WHERE s.id=a.series_id))", table),
			fmt.Sprintf("ALTER TABLE dancecard_%s ALTER COLUMN calendar_id SET NOT NULL, ADD FOREIGN KEY(calendar_id) REFERENCES dancecard_calendars(id), ADD FOREIGN KEY(event_id,calendar_id) REFERENCES dancecard_events(id,calendar_id) ON DELETE CASCADE, ADD FOREIGN KEY(series_id,calendar_id) REFERENCES dancecard_series(id,calendar_id) ON DELETE CASCADE, ADD CHECK(left(calendar_id,2)<>'p:')", table),
			fmt.Sprintf("CREATE INDEX dancecard_%s_calendar ON dancecard_%s(calendar_id)", table, table),
		)
	}
	q = append(q,
		`ALTER TABLE dancecard_responses ADD FOREIGN KEY(occurrence_id,series_id,calendar_id) REFERENCES dancecard_occurrences(id,series_id,calendar_id) ON DELETE CASCADE`,
		`ALTER TABLE dancecard_attendee_invitations_sent ADD CHECK(left(calendar_id,2)<>'p:')`,
		`ALTER TABLE dancecard_attendee_notices ADD COLUMN calendar_id varchar(28) REFERENCES dancecard_calendars(id)`,
		`DROP INDEX dancecard_attendee_notices_pending`,
		// Older purge runs may leave an empty pending batch. Consume that
		// metadata-only row, just as the old claim would; it has no delivery.
		`UPDATE dancecard_attendee_notices SET claimed_at=now(),reason_code='empty' WHERE claimed_at IS NULL AND items='[]'::jsonb`,
		`DO $$ DECLARE n record; g record; first_group boolean; BEGIN FOR n IN SELECT id,recipient_id,due_at,items FROM dancecard_attendee_notices WHERE claimed_at IS NULL ORDER BY id LOOP first_group:=true; FOR g IN SELECT 'c:'||(i->'event'->>'channel_id') AS calendar_id,jsonb_agg(i ORDER BY ord) AS items FROM jsonb_array_elements(n.items) WITH ORDINALITY x(i,ord) GROUP BY i->'event'->>'channel_id' ORDER BY i->'event'->>'channel_id' LOOP IF g.calendar_id IS NULL THEN RAISE EXCEPTION 'pending calendar notice has no owner'; END IF; IF first_group THEN UPDATE dancecard_attendee_notices SET calendar_id=g.calendar_id,items=g.items WHERE id=n.id; first_group:=false; ELSE INSERT INTO dancecard_attendee_notices(id,recipient_id,due_at,items,calendar_id) VALUES(substr(md5(n.id||g.calendar_id),1,26),n.recipient_id,n.due_at,g.items,g.calendar_id); END IF; END LOOP; END LOOP; END $$`,
		`ALTER TABLE dancecard_attendee_notices ADD CHECK(calendar_id IS NOT NULL OR (claimed_at IS NOT NULL AND items='[]'::jsonb)), ADD CHECK(calendar_id IS NULL OR left(calendar_id,2)<>'p:')`,
		`CREATE UNIQUE INDEX dancecard_attendee_notices_pending ON dancecard_attendee_notices(calendar_id,recipient_id) WHERE claimed_at IS NULL`,
		`CREATE INDEX dancecard_attendee_notices_calendar ON dancecard_attendee_notices(calendar_id)`,
		`CREATE INDEX dancecard_attendee_invitations_calendar ON dancecard_attendee_invitations_sent(calendar_id)`,
	)
	for _, table := range []string{"events", "occurrences"} {
		predicate := ""
		if table == "occurrences" {
			predicate = " AND kind<>'cancelled'"
		}
		q = append(q,
			fmt.Sprintf("DROP INDEX dancecard_%s_timed_range", table),
			fmt.Sprintf("DROP INDEX dancecard_%s_date_range", table),
			fmt.Sprintf("CREATE INDEX dancecard_%s_timed_range ON dancecard_%s(calendar_id,end_time,start_time) WHERE NOT all_day%s", table, table, predicate),
			fmt.Sprintf("CREATE INDEX dancecard_%s_date_range ON dancecard_%s(calendar_id,end_date,start_date) WHERE all_day%s", table, table, predicate),
		)
	}
	for _, table := range []string{"events", "series"} {
		q = append(q, fmt.Sprintf("CREATE INDEX dancecard_%s_calendar ON dancecard_%s(calendar_id)", table, table))
	}
	for _, table := range []string{"event_months", "occurrence_months"} {
		q = append(q,
			fmt.Sprintf("DROP INDEX dancecard_%s_channel_month", table),
			fmt.Sprintf("CREATE INDEX dancecard_%s_calendar_month ON dancecard_%s(calendar_id,month)", table, table),
		)
	}
	return q
}
