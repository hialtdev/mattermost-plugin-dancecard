package calendar

import (
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

type ownerPurgeHost struct {
	*purgeHost
	users map[string]*model.User
	teams map[string]*model.Team
}

func (h *ownerPurgeHost) GetUser(id string) (*model.User, *model.AppError) {
	if e := h.errors["p:"+id]; e != nil {
		return nil, e
	}
	if u := h.users[id]; u != nil {
		return u, nil
	}
	return nil, model.NewAppError("user", "missing", nil, "", 404)
}

func (h *ownerPurgeHost) GetTeam(id string) (*model.Team, *model.AppError) {
	if e := h.errors["t:"+id]; e != nil {
		return nil, e
	}
	if team := h.teams[id]; team != nil {
		return team, nil
	}
	return nil, model.NewAppError("team", "missing", nil, "", 404)
}

func TestSQLCalendarCleanupOwnersAndPreferences(t *testing.T) {
	f, s, id, svc := scopedFixture(t, CalendarTeam)
	ref, err := ParseCalendarID(id)
	require.NoError(t, err)
	team := ref.owner
	e, err := svc.CreateEvent(nil, "/test", f.creator, ref.owner, timed("2026-12-01T17:00:00Z", "2026-12-01T18:00:00Z"))
	require.NoError(t, err)
	_, err = svc.AddReminder(nil, "/test", f.creator, ReminderTarget{EventID: e.ID}, reminderRequest(ReminderPersonal, 5))
	require.NoError(t, err)
	_, err = svc.Invite(nil, "/test", f.creator, AttendeeTarget{EventID: e.ID}, InvitationRequest{UserIDs: []string{f.member}}, false)
	require.NoError(t, err)
	series, err := svc.CreateSeries(nil, "/test", f.creator, ref.owner, weekly("3"))
	require.NoError(t, err)
	seriesReminder, err := svc.AddReminder(nil, "/test", f.creator, ReminderTarget{SeriesID: series.ID}, reminderRequest(ReminderPersonal, 5))
	require.NoError(t, err)
	_, err = s.db.Exec("INSERT INTO dancecard_reminder_sends(reminder_id,calendar_id,occurrence_key,fire_at,status,reason_code) VALUES($1,$2,'2026-12-01','2026-12-01T15:55:00Z','sent','delivered')", seriesReminder.Reminder.ID, id)
	require.NoError(t, err)
	_, err = svc.Respond(nil, "/test", f.member, AttendeeTarget{EventID: e.ID}, "yes")
	require.NoError(t, err)
	current, _, err := s.Get(e.ID)
	require.NoError(t, err)
	fields := current.EventFields
	fields.Location = "A different room"
	_, err = svc.UpdateEvent(nil, "/test", f.creator, e.ID, fields, current.UpdatedAt)
	require.NoError(t, err)
	personal, err := f.service.ScopeCalendar(nil, "/test", f.creator, "p:"+f.creator, "", false)
	require.NoError(t, err)
	keptEvent, err := personal.CreateEvent(nil, "/test", f.creator, f.creator, timed("2026-12-01T17:00:00Z", "2026-12-01T18:00:00Z"))
	require.NoError(t, err)
	_, err = s.db.Exec("INSERT INTO dancecard_attendee_notices(id,recipient_id,due_at,claimed_at,items) VALUES($1,$2,now(),now(),'[]')", model.NewId(), f.member)
	require.NoError(t, err)
	// Include a preference-only deleted user, deactivation, archived team and
	// a selected channel with no root. No explicit calendar creation is needed.
	missingUser, keptUser, missingChannel := model.NewId(), model.NewId(), model.NewId()
	save := func(user, team string, choices []CalendarSelection) {
		_, saveErr := s.PutCalendarPreferences(user, team, 0, choices, func() error { return nil })
		require.NoError(t, saveErr)
	}
	save(f.creator, team, []CalendarSelection{{CalendarID: id, Enabled: true}})
	save(missingUser, "", nil)
	save(keptUser, "", []CalendarSelection{{CalendarID: "c:" + missingChannel, Color: "red"}})
	host := &ownerPurgeHost{purgeHost: newPurgeHost(), users: map[string]*model.User{f.creator: {Id: f.creator}, keptUser: {Id: keptUser, DeleteAt: 1}}, teams: map[string]*model.Team{team: {Id: team, DeleteAt: 1}}}
	clock := &testClock{now: time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC)}
	job := NewCalendarPurge(host, s)
	job.now = clock.Now
	require.NoError(t, job.Run())
	require.Contains(t, host.kv, "purge_calendar_missing_p:"+missingUser)
	require.NotContains(t, host.kv, "purge_calendar_missing_t:"+team)
	clock.Advance(purgeGrace)
	require.NoError(t, job.Run())
	var count int
	require.NoError(t, s.db.QueryRow("SELECT count(*) FROM dancecard_calendar_preferences WHERE user_id=$1", missingUser).Scan(&count))
	require.Zero(t, count)
	rev, choices, err := s.GetCalendarPreferences(keptUser, "")
	require.NoError(t, err)
	require.EqualValues(t, 2, rev)
	require.Empty(t, choices)
	_, _, err = s.Get(e.ID)
	require.NoError(t, err, "archival never purges")
	delete(host.teams, team)
	require.NoError(t, job.Run())
	clock.Advance(purgeGrace - time.Second)
	require.NoError(t, job.Run())
	_, _, err = s.Get(e.ID)
	require.NoError(t, err)
	// Ambiguous errors don't advance a permanent missing observation.
	host.errors[id] = model.NewAppError("team", "unavailable", nil, "", 500)
	clock.Advance(time.Second)
	require.NoError(t, job.Run())
	_, _, err = s.Get(e.ID)
	require.NoError(t, err)
	delete(host.errors, id)
	require.NoError(t, job.Run())
	_, _, err = s.Get(e.ID)
	require.ErrorIs(t, err, ErrNotFound)
	for _, table := range []string{"events", "event_months", "series", "occurrences", "occurrence_months", "reminders", "reminder_sends", "invitations", "responses", "attendee_invitations_sent", "attendee_notices", "calendars"} {
		column := "calendar_id"
		if table == "calendars" {
			column = "id"
		}
		require.NoError(t, s.db.QueryRow("SELECT count(*) FROM dancecard_"+table+" WHERE "+column+"=$1", id).Scan(&count))
		require.Zero(t, count, table)
	}
	require.NoError(t, s.db.QueryRow("SELECT count(*) FROM dancecard_calendar_preferences WHERE team_id=$1", team).Scan(&count))
	require.Zero(t, count)
	_, _, err = s.Get(keptEvent.ID)
	require.NoError(t, err, "other calendar objects survive")
	require.NoError(t, s.db.QueryRow("SELECT count(*) FROM dancecard_attendee_notices WHERE calendar_id IS NULL").Scan(&count))
	require.Equal(t, 1, count, "legacy unscoped receipts are retained")
	require.NotEmpty(t, host.audits)
	for _, audit := range host.audits {
		require.Equal(t, model.AuditStatusSuccess, audit.Status)
	}
}
