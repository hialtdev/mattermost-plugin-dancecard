package calendar

// Audience-aware delivery must never run with an older plugin: an old runner
// would interpret a Going reminder as a channel post (Rob, W7.2 rollback call).
var attendeeDeliveryMigration = sqlMigration{
	version: 5, readableFrom: 5,
	statements: []string{
		"ALTER TABLE dancecard_reminders ADD COLUMN audience varchar(7) NOT NULL DEFAULT ''",
		"UPDATE dancecard_reminders SET audience='channel' WHERE kind='channel'",
		"ALTER TABLE dancecard_reminders ADD CHECK ((kind='personal' AND audience='') OR (kind='channel' AND audience IN ('channel','going')))",
		"ALTER TABLE dancecard_reminders ADD CHECK (audience<>'going' OR NOT mention_here)",
		"DROP INDEX dancecard_reminders_duplicate",
		"CREATE UNIQUE INDEX dancecard_reminders_duplicate ON dancecard_reminders(COALESCE(event_id,''),COALESCE(series_id,''),kind,recipient_id,audience,COALESCE(offset_minutes,-1),COALESCE(offset_days,-1))",
		"CREATE TABLE dancecard_attendee_invitations_sent (id varchar(26) PRIMARY KEY, event_id varchar(26) NOT NULL DEFAULT '', series_id varchar(26) NOT NULL DEFAULT '', channel_id varchar(26) NOT NULL, recipient_id varchar(26) NOT NULL, claimed_at timestamptz, post_id varchar(26) NOT NULL DEFAULT '', revision bigint NOT NULL DEFAULT 0, reason_code varchar(64) NOT NULL DEFAULT 'pending', CHECK((event_id='')<>(series_id='')), UNIQUE(event_id,series_id,recipient_id))",
		"CREATE INDEX dancecard_attendee_invitations_pending ON dancecard_attendee_invitations_sent(id) WHERE claimed_at IS NULL",
		"CREATE TABLE dancecard_attendee_notices (id varchar(26) PRIMARY KEY, recipient_id varchar(26) NOT NULL, due_at timestamptz NOT NULL, claimed_at timestamptz, items jsonb NOT NULL DEFAULT '[]', reason_code varchar(64) NOT NULL DEFAULT 'pending')",
		"CREATE UNIQUE INDEX dancecard_attendee_notices_pending ON dancecard_attendee_notices(recipient_id) WHERE claimed_at IS NULL",
		"CREATE TABLE dancecard_reminder_recipient_sends (reminder_id varchar(26) NOT NULL REFERENCES dancecard_reminders(id) ON DELETE CASCADE, occurrence_key varchar(10) NOT NULL, fire_at timestamptz NOT NULL, recipient_id varchar(26) NOT NULL, status varchar(7) NOT NULL CHECK(status IN ('sent','skipped','missed')), reason_code varchar(64) NOT NULL, PRIMARY KEY(reminder_id,occurrence_key,fire_at,recipient_id))",
	},
}
