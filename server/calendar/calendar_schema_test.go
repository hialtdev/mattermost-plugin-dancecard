package calendar

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

func TestCalendarSchemaUpgradeRecovery(t *testing.T) {
	_, db, _ := sqlFixture(t)
	_, err := db.Exec(dropAllTables)
	require.NoError(t, err)
	require.NoError(t, migrateSQL(db, sqlMigrations[:5]))
	channel, gone, event, series, occurrence, reminder, user := model.NewId(), model.NewId(), model.NewId(), model.NewId(), model.NewId(), model.NewId(), model.NewId()
	_, err = db.Exec("INSERT INTO dancecard_channels VALUES($1)", channel)
	require.NoError(t, err)
	// Seed actual schema-5 rows, including a deleted target's invitation
	// receipt and a mixed-channel notice whose snapshots must not be lost.
	for _, q := range []string{
		`INSERT INTO dancecard_events(id,channel_id,revision,data,all_day,start_date,end_date) VALUES($1,$2,7,'{"title":"unchanged","channel_id":"` + channel + `"}',true,'2026-12-01','2026-12-02')`,
		`INSERT INTO dancecard_event_months VALUES($1,$2,'202612')`,
	} {
		_, err = db.Exec(q, event, channel)
		require.NoError(t, err)
	}
	_, err = db.Exec(`INSERT INTO dancecard_series VALUES($1,$2,9,'{"rrule":"FREQ=DAILY;COUNT=1"}')`, series, channel)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO dancecard_occurrences(id,series_id,channel_id,occurrence_key,position,kind,times,all_day,start_date,end_date) VALUES($1,$2,$3,'2026-12-01',0,'generated','{}',true,'2026-12-01','2026-12-02')`, occurrence, series, channel)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO dancecard_occurrence_months VALUES($1,$2,'202612')`, occurrence, channel)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO dancecard_reminders(id,channel_id,event_id,kind,recipient_id,setter_id,offset_minutes) VALUES($1,$2,$3,'personal',$4,$4,15)`, reminder, channel, event, user)
	require.NoError(t, err)
	for _, q := range []string{
		`INSERT INTO dancecard_reminder_sends VALUES($1,'','2026-12-01T08:45:00Z','sent','delivered')`,
		`INSERT INTO dancecard_reminder_recipient_sends VALUES($1,'','2026-12-01T08:45:00Z','` + user + `','sent','delivered')`,
	} {
		_, err = db.Exec(q, reminder)
		require.NoError(t, err)
	}
	_, err = db.Exec(`INSERT INTO dancecard_invitations(event_id,user_id) VALUES($1,$2)`, event, user)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO dancecard_responses(series_id,occurrence_id,user_id,response) VALUES($1,$2,$3,'yes')`, series, occurrence, user)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO dancecard_attendee_invitations_sent(id,event_id,channel_id,recipient_id,claimed_at) VALUES($1,$2,$3,$4,now())`, model.NewId(), model.NewId(), gone, user)
	require.NoError(t, err)
	items, err := json.Marshal([]attendeeNotice{{Event: Event{ID: event, ChannelID: channel}}, {Event: Event{ID: model.NewId(), ChannelID: gone}}})
	require.NoError(t, err)
	pending, completed, empty := model.NewId(), model.NewId(), model.NewId()
	_, err = db.Exec(`INSERT INTO dancecard_attendee_notices(id,recipient_id,due_at,items) VALUES($1,$2,'2026-12-01T09:00:00Z',$3)`, pending, user, string(items))
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO dancecard_attendee_notices(id,recipient_id,due_at,claimed_at) VALUES($1,$2,now(),now()),($3,$4,now(),NULL)`, completed, user, empty, model.NewId())
	require.NoError(t, err)

	snapshot := func(table string) string {
		var v string
		require.NoError(t, db.QueryRow("SELECT jsonb_agg(to_jsonb(x)-'calendar_id' ORDER BY to_jsonb(x)::text)::text FROM dancecard_"+table+" x").Scan(&v))
		return v
	}
	before := map[string]string{}
	for _, table := range []string{"events", "series", "occurrences", "event_months", "occurrence_months", "reminders", "reminder_sends", "reminder_recipient_sends", "invitations", "responses", "attendee_invitations_sent"} {
		before[table] = snapshot(table)
	}
	broken := calendarMigration
	broken.statements = append(slices.Clone(broken.statements), "SELECT 1/0")
	require.Error(t, migrateSQL(db, append(slices.Clone(sqlMigrations[:5]), broken)))
	version, floor := schemaVersion(t, db)
	require.Equal(t, 5, version)
	require.Equal(t, 5, floor)
	var exists bool
	require.NoError(t, db.QueryRow("SELECT to_regclass('dancecard_calendars') IS NOT NULL").Scan(&exists))
	require.False(t, exists)
	require.Equal(t, before["events"], snapshot("events"))
	require.Equal(t, []error{nil, nil}, reminderRace(func() error { return MigrateSQL(db) }, func() error { return MigrateSQL(db) }))
	version, floor = schemaVersion(t, db)
	require.Equal(t, 6, version)
	require.Equal(t, 6, floor)
	require.ErrorContains(t, migrateSQL(db, sqlMigrations[:5]), "version 6 is newer")
	for table, old := range before {
		require.JSONEq(t, old, snapshot(table), table)
		var count int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_"+table+" WHERE calendar_id IS NULL").Scan(&count))
		require.Zero(t, count, table)
	}
	var count, length int
	require.NoError(t, db.QueryRow("SELECT count(*),sum(jsonb_array_length(items)) FROM dancecard_attendee_notices WHERE claimed_at IS NULL").Scan(&count, &length))
	require.Equal(t, 2, count)
	require.Equal(t, 2, length)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_attendee_notices WHERE claimed_at IS NULL AND due_at='2026-12-01T09:00:00Z'").Scan(&count))
	require.Equal(t, 2, count)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_attendee_notices WHERE calendar_id IS NULL AND claimed_at IS NOT NULL AND items='[]'").Scan(&count))
	require.Equal(t, 2, count)
	require.NoError(t, MigrateSQL(db))
}

func TestCalendarSchemaOwnershipConstraints(t *testing.T) {
	s, db, _ := sqlFixture(t)
	e := sqlEvent(model.NewId(), allDay("2026-12-01", "2026-12-02"))
	require.NoError(t, s.Create(e))
	personal, team := "p:"+model.NewId(), "t:"+model.NewId()
	for _, v := range []struct{ id, kind string }{{personal, "personal"}, {team, "team"}} {
		_, err := db.Exec("INSERT INTO dancecard_calendars(id,kind,owner_id) VALUES($1,$2,$3)", v.id, v.kind, v.id[2:])
		require.NoError(t, err)
	}
	_, err := db.Exec("UPDATE dancecard_events SET calendar_id=$1 WHERE id=$2", personal, e.ID)
	require.Error(t, err, "channel identity must agree with calendar")
	_, err = db.Exec("UPDATE dancecard_event_months SET calendar_id=$1,channel_id=NULL WHERE event_id=$2", team, e.ID)
	require.Error(t, err, "child must belong to its parent's calendar")
	personalEvent := model.NewId()
	_, err = db.Exec(`INSERT INTO dancecard_events(id,calendar_id,revision,data,all_day,start_date,end_date) VALUES($1,$2,1,'{}',true,'2026-12-01','2026-12-02')`, personalEvent, personal)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO dancecard_responses(event_id,user_id,response,calendar_id) VALUES($1,$2,'yes',$3)`, personalEvent, e.CreatorID, personal)
	require.Error(t, err, "personal calendars have no attendees")
	_, err = db.Exec(`INSERT INTO dancecard_reminders(id,event_id,calendar_id,kind,setter_id,offset_minutes,audience) VALUES($1,$2,$3,'channel',$4,5,'channel')`, model.NewId(), personalEvent, personal, e.CreatorID)
	require.Error(t, err, "personal calendars have no channel reminders")
	_, err = db.Exec(`INSERT INTO dancecard_reminders(id,event_id,calendar_id,kind,recipient_id,setter_id,offset_minutes) VALUES($1,$2,$3,'personal',$4,$4,5)`, model.NewId(), personalEvent, personal, e.CreatorID)
	require.NoError(t, err)
}

func TestCalendarNoticeClaimsAcrossCalendars(t *testing.T) {
	s, db, _ := sqlFixture(t)
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	creator := model.NewId()
	for i := range 2 {
		e := sqlEvent(model.NewId(), allDay("2026-12-01", "2026-12-02"))
		e.CreatorID = creator
		require.NoError(t, s.Create(e))
		tx, err := s.beginWrite(t.Context(), e.ChannelID)
		require.NoError(t, err)
		err = queueNotice(context.Background(), tx, attendeeNotice{Event: e, Target: AttendeeTarget{EventID: e.ID}, Changes: []string{"time"}}, model.NewId(), now.Add(time.Duration(i)*time.Second))
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
	}
	var count int
	require.NoError(t, db.QueryRow("SELECT count(DISTINCT due_at) FROM dancecard_attendee_notices WHERE claimed_at IS NULL").Scan(&count))
	require.Equal(t, 1, count, "calendar rows keep one recipient deadline")
	claims := make([][]noticeDelivery, 2)
	errs := reminderRace(func() error { var err error; claims[0], err = s.claimNotices(now.Add(time.Minute)); return err }, func() error { var err error; claims[1], err = s.claimNotices(now.Add(time.Minute)); return err })
	require.Equal(t, []error{nil, nil}, errs)
	all := slices.Concat(claims[0], claims[1])
	require.Len(t, all, 1, "one combined send under concurrent runners")
	require.Len(t, all[0].Items, 2)
	require.Len(t, all[0].BatchIDs, 2)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_attendee_notices WHERE claimed_at IS NOT NULL AND items='[]' AND reason_code='delivery_unknown'").Scan(&count))
	require.Equal(t, 2, count)
	again, err := s.claimNotices(now.Add(2 * time.Minute))
	require.NoError(t, err)
	require.Empty(t, again, "crash after claim never resends")
}

// More than one batch can be due: preserve due-time fairness rather than
// postponing an older batch because its recipient sorts after newer ones.
func TestCalendarNoticeClaimOldestFirst(t *testing.T) {
	s, db, _ := sqlFixture(t)
	channel := model.NewId()
	_, err := db.Exec("INSERT INTO dancecard_calendars(id,kind,owner_id) VALUES('c:'||$1::varchar,'channel',$1)", channel)
	require.NoError(t, err)
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	_, err = db.Exec("INSERT INTO dancecard_attendee_notices(id,recipient_id,due_at,calendar_id) SELECT substr(md5(i::text),1,26),CASE WHEN i=101 THEN repeat('z',26) ELSE lpad(i::text,26,'a') END,$2::timestamptz-CASE WHEN i=101 THEN interval '2 minutes' ELSE interval '1 minute' END,'c:'||$1::varchar FROM generate_series(1,101) i", channel, now.Format(TimeLayout))
	require.NoError(t, err)
	claims, err := s.claimNotices(now)
	require.NoError(t, err)
	require.Len(t, claims, 100)
	found := false
	for _, claim := range claims {
		found = found || claim.RecipientID == "zzzzzzzzzzzzzzzzzzzzzzzzzz"
	}
	require.True(t, found, "oldest batch must be included even for a high-ID recipient")
}
