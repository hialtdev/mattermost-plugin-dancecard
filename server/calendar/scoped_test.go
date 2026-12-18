package calendar

import (
	"sync"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

func scopedFixture(t *testing.T, kind string) (*serviceFixture, *SQLStore, string, *Service) {
	t.Helper()
	f := newServiceFixture(model.ChannelTypeOpen)
	store, _, _ := sqlFixture(t)
	f.service = NewService(f.host, store)
	f.service.now = f.clock.Now
	id := "p:" + f.creator
	if kind == CalendarTeam {
		team := model.NewId()
		id = "t:" + team
		f.host.teams[team] = &model.Team{Id: team, Name: "engineering"}
		for _, actor := range []string{f.creator, f.member, f.manager} {
			f.host.teamMembers[team+"/"+actor] = &model.TeamMember{TeamId: team, UserId: actor}
			f.host.grant(actor, team, model.PermissionViewTeam)
			f.host.users[actor] = &model.User{Id: actor}
		}
		f.host.grant(f.manager, team, model.PermissionManageTeam)
	}
	svc, err := f.service.ScopeCalendar(nil, "/test", f.creator, id, "", false)
	require.NoError(t, err)
	return f, store, id, svc
}

func TestSQLScopedEventsAndSeries(t *testing.T) {
	for _, kind := range []string{CalendarPersonal, CalendarTeam} {
		t.Run(kind, func(t *testing.T) {
			f, store, id, svc := scopedFixture(t, kind)
			ref, err := ParseCalendarID(id)
			require.NoError(t, err)
			event, err := svc.CreateEvent(nil, "/test", f.creator, ref.owner, timed("2026-12-01T17:00:00Z", "2026-12-01T18:00:00Z"))
			require.NoError(t, err)
			require.Equal(t, id, event.CalendarID)
			require.Empty(t, event.ChannelID)
			singleScope, err := f.service.ScopeCalendar(nil, "/test", f.creator, id, event.ID, false)
			require.NoError(t, err)
			got, err := singleScope.GetEffectiveEvent(nil, "/test", f.creator, event.ID)
			require.NoError(t, err)
			require.Equal(t, event, got)
			updated, err := singleScope.UpdateEvent(nil, "/test", f.creator, event.ID, allDay("2026-12-02", "2026-12-03"), event.UpdatedAt)
			require.NoError(t, err)
			require.ErrorIs(t, singleScope.DeleteEventAt(nil, "/test", f.creator, event.ID, event.UpdatedAt), ErrConflict)
			require.NoError(t, singleScope.DeleteEventAt(nil, "/test", f.creator, event.ID, updated.UpdatedAt))
			series, err := svc.CreateSeries(nil, "/test", f.creator, ref.owner, weekly("4"))
			require.NoError(t, err)
			require.Equal(t, id, series.CalendarID)
			rng := mustRange(t, "2026-12-01", "2027-01-01", "America/Denver")
			events, err := svc.ListEffectiveEvents(nil, "/test", f.creator, ref.owner, rng)
			require.NoError(t, err)
			require.Len(t, events, 4)
			require.Equal(t, id, events[0].CalendarID)
			seriesScope, err := f.service.ScopeCalendar(nil, "/test", f.creator, id, series.ID, true)
			require.NoError(t, err)
			_, err = seriesScope.UpdateOccurrence(nil, "/test", f.creator, series.ID, events[0].OccurrenceKey, 1, OccurrenceChanges{Title: new("Changed")})
			require.NoError(t, err)
			_, following, err := seriesScope.UpdateFollowingOccurrences(nil, "/test", f.creator, series.ID, events[2].OccurrenceKey, 2, OccurrenceChanges{Title: new("Split")}, nil, nil)
			require.NoError(t, err)
			require.NotNil(t, following)
			require.Equal(t, id, following.CalendarID)
			req := reminderRequest(ReminderPersonal, 5)
			added, err := seriesScope.AddReminder(nil, "/test", f.creator, ReminderTarget{SeriesID: series.ID}, req)
			require.NoError(t, err)
			require.NotNil(t, added.Reminder)
			list, err := seriesScope.ListReminders(nil, "/test", f.creator, ReminderTarget{EventID: events[0].ID})
			require.NoError(t, err)
			require.Len(t, list.Reminders, 1)
			_, err = seriesScope.AddReminder(nil, "/test", f.creator, ReminderTarget{SeriesID: series.ID}, reminderRequest(ReminderChannel, 5))
			require.Error(t, err)
			if kind == CalendarPersonal {
				_, err = seriesScope.ListAttendees(nil, "/test", f.creator, AttendeeTarget{SeriesID: series.ID})
				var invalid *ValidationError
				require.ErrorAs(t, err, &invalid)
				require.Equal(t, "calendar_feature_unavailable", invalid.Code)
				var count int
				require.NoError(t, store.db.QueryRow("SELECT count(*) FROM dancecard_responses WHERE calendar_id=$1", id).Scan(&count))
				require.Zero(t, count)
			} else {
				response, err := seriesScope.ListAttendees(nil, "/test", f.creator, AttendeeTarget{SeriesID: series.ID})
				require.NoError(t, err)
				require.Equal(t, 1, response.Counts.Yes)
				memberScope, err := f.service.ScopeCalendar(nil, "/test", f.member, id, series.ID, true)
				require.NoError(t, err)
				_, err = memberScope.Respond(nil, "/test", f.member, AttendeeTarget{SeriesID: series.ID}, "maybe")
				require.NoError(t, err)
				_, err = memberScope.UpdateOccurrence(nil, "/test", f.member, series.ID, events[0].OccurrenceKey, 3, OccurrenceChanges{Title: new("Denied")})
				require.ErrorIs(t, err, ErrForbidden)
				current, err := store.GetSeries(series.ID)
				require.NoError(t, err)
				_, err = seriesScope.Invite(nil, "/test", f.creator, AttendeeTarget{SeriesID: series.ID}, InvitationRequest{UserIDs: []string{f.member}, ExpectedSeriesRevision: &current.Revision}, false)
				require.NoError(t, err)
				// Revoke after a scoped service was obtained: transaction rechecks deny.
				f.host.teamMembers[ref.owner+"/"+f.creator].DeleteAt = 1
				_, err = svc.CreateEvent(nil, "/test", f.creator, ref.owner, timed("2026-12-01T17:00:00Z", "2026-12-01T18:00:00Z"))
				require.ErrorIs(t, err, ErrNotFound)
			}
			for _, notice := range f.host.published {
				require.Empty(t, notice.broadcast.ChannelId)
				if kind == CalendarPersonal {
					require.Equal(t, f.creator, notice.broadcast.UserId)
				} else if notice.broadcast.UserId == "" {
					require.Equal(t, ref.owner, notice.broadcast.TeamId)
				}
			}
		})
	}
}

func TestSQLScopedReminderDelivery(t *testing.T) {
	for _, kind := range []string{CalendarPersonal, CalendarTeam} {
		for _, mode := range []string{"sent", "inactive", "revoked", "archived"} {
			if kind == CalendarPersonal && (mode == "revoked" || mode == "archived") {
				continue
			}
			t.Run(kind+"/"+mode, func(t *testing.T) {
				f, store, id, svc := scopedFixture(t, kind)
				ref, _ := ParseCalendarID(id)
				start := f.clock.Now().Add(5 * time.Minute)
				event, err := svc.CreateEvent(nil, "/test", f.creator, ref.owner, timed(start.Format(TimeLayout), start.Add(time.Hour).Format(TimeLayout)))
				require.NoError(t, err)
				reminder, err := svc.AddReminder(nil, "/test", f.creator, ReminderTarget{EventID: event.ID}, reminderRequest(ReminderPersonal, 5))
				require.NoError(t, err)
				host := &deliveryHost{fakeHost: f.host}
				delivery := NewReminderDelivery(host, store, model.NewId(), func() bool { return true })
				delivery.now = f.clock.Now
				if mode == "inactive" {
					host.users[f.creator] = &model.User{Id: f.creator, DeleteAt: 1}
				}
				if mode == "revoked" {
					host.teamMembers[ref.owner+"/"+f.creator].DeleteAt = 1
				}
				if mode == "archived" {
					host.teams[ref.owner].DeleteAt = 1
				}
				require.NoError(t, delivery.Run())
				require.NoError(t, delivery.Run(), "claims must not send twice")
				if mode == "sent" {
					require.Len(t, host.posts, 1)
					require.Contains(t, host.posts[0].Message, "calendar_id=")
					require.Equal(t, f.creator, host.posts[0].ChannelId)
				} else {
					require.Empty(t, host.posts)
				}
				// Read the recorded status directly: revoked scopes may no longer read it.
				list, err := store.ListReminders(ReminderTarget{EventID: event.ID}, f.creator, false)
				require.NoError(t, err)
				require.Len(t, list.Reminders, 1)
				require.Equal(t, reminder.Reminder.ID, list.Reminders[0].ID)
				require.NotNil(t, list.Reminders[0].LatestSend)
				if mode == "sent" {
					require.Equal(t, "sent", list.Reminders[0].LatestSend.Status)
				} else {
					require.Equal(t, "skipped", list.Reminders[0].LatestSend.Status)
				}
			})
		}
	}
}

func TestSQLTeamInvitationDeliveryAndActions(t *testing.T) {
	f, store, id, svc := scopedFixture(t, CalendarTeam)
	ref, _ := ParseCalendarID(id)
	event, err := svc.CreateEvent(nil, "/test", f.creator, ref.owner, timed("2026-12-01T17:00:00Z", "2026-12-01T18:00:00Z"))
	require.NoError(t, err)
	_, err = svc.Invite(nil, "/test", f.creator, AttendeeTarget{EventID: event.ID}, InvitationRequest{UserIDs: []string{f.member}}, false)
	require.NoError(t, err)
	host := &attendeeDeliveryHost{deliveryHost: &deliveryHost{fakeHost: f.host}}
	delivery := NewAttendeeDelivery(host, store, f.service, model.NewId(), func() bool { return true })
	delivery.now = f.clock.Now
	require.NoError(t, delivery.Run())
	require.Len(t, host.posts, 1)
	post := host.posts[0]
	action := invitationActionID(t, post, "yes")
	out, actionErr := delivery.InvitationActionCalendar(nil, "/action", f.member, action, post.Id, id)
	require.NoError(t, actionErr)
	require.Empty(t, out.EphemeralText)
	require.NotEmpty(t, delivery.InvitationAction(nil, "/legacy-action", f.member, action, post.Id).EphemeralText)
	_, actionErr = delivery.InvitationActionCalendar(nil, "/wrong-action", f.member, action, post.Id, "t:"+model.NewId())
	require.ErrorIs(t, actionErr, ErrNotFound)
	f.host.teamMembers[ref.owner+"/"+f.member].DeleteAt = 1
	out, _ = delivery.InvitationActionCalendar(nil, "/revoked-action", f.member, action, post.Id, id)
	require.NotEmpty(t, out.EphemeralText)
}

type revokeBeforeWriteHost struct {
	Host
	lookups int
	revoke  func()
}

func (h *revokeBeforeWriteHost) GetTeamMember(team, user string) (*model.TeamMember, *model.AppError) {
	m, e := h.Host.GetTeamMember(team, user)
	h.lookups++
	if e == nil && h.lookups == 2 {
		copyMember := *m
		h.revoke()
		return &copyMember, nil
	}
	return m, e
}

func TestSQLTeamMembershipRecheckedBeforeCommit(t *testing.T) {
	f, s, id, _ := scopedFixture(t, CalendarTeam)
	ref, _ := ParseCalendarID(id)
	f.service.host = &revokeBeforeWriteHost{Host: f.host, revoke: func() { f.host.teamMembers[ref.owner+"/"+f.creator].DeleteAt = 1 }}
	scoped, err := f.service.ScopeCalendar(nil, "/test", f.creator, id, "", false)
	require.NoError(t, err)
	_, err = scoped.CreateEvent(nil, "/test", f.creator, ref.owner, timed("2026-12-01T17:00:00Z", "2026-12-01T18:00:00Z"))
	require.ErrorIs(t, err, ErrNotFound)
	var count int
	require.NoError(t, s.db.QueryRow("SELECT count(*) FROM dancecard_calendars WHERE id=$1", id).Scan(&count))
	require.Zero(t, count, "first-write root is rolled back with the denied write")
}

func TestSQLScopedCalendarCapacity(t *testing.T) {
	for _, kind := range []string{CalendarPersonal, CalendarTeam} {
		t.Run(kind, func(t *testing.T) {
			f, s, id, svc := scopedFixture(t, kind)
			ref, _ := ParseCalendarID(id)
			fields := allDay("2026-12-01", "2026-12-02")
			for range 499 {
				require.NoError(t, s.Create(Event{ID: model.NewId(), CalendarID: id, CreatorID: f.creator, CreatedAt: 1, UpdatedAt: 1, EventFields: fields}))
			}
			results := make(chan error, 2)
			var writers sync.WaitGroup
			for range 2 {
				writers.Go(func() { _, e := svc.CreateEvent(nil, "/race", f.creator, ref.owner, fields); results <- e })
			}
			writers.Wait()
			close(results)
			success, full := 0, 0
			for err := range results {
				if err == nil {
					success++
				} else {
					require.ErrorIs(t, err, ErrMonthFull)
					full++
				}
			}
			require.Equal(t, 1, success)
			require.Equal(t, 1, full)
			require.NoError(t, s.Create(Event{ID: model.NewId(), CalendarID: "p:" + model.NewId(), CreatorID: f.creator, CreatedAt: 1, UpdatedAt: 1, EventFields: fields}), "another calendar has independent capacity")
		})
	}
}

func TestSQLTeamAndChannelNoticeBatch(t *testing.T) {
	for _, mode := range []string{"both", "revoked", "archived"} {
		t.Run(mode, func(t *testing.T) {
			f, s, id, svc := scopedFixture(t, CalendarTeam)
			ref, _ := ParseCalendarID(id)
			fields := timed("2026-12-01T17:00:00Z", "2026-12-01T18:00:00Z")
			teamEvent, err := svc.CreateEvent(nil, "/test", f.creator, ref.owner, fields)
			require.NoError(t, err)
			channelEvent, err := f.service.CreateEvent(nil, "/test", f.creator, f.channel, fields)
			require.NoError(t, err)
			_, err = svc.Respond(nil, "/test", f.member, AttendeeTarget{EventID: teamEvent.ID}, "yes")
			require.NoError(t, err)
			_, err = f.service.Respond(nil, "/test", f.member, AttendeeTarget{EventID: channelEvent.ID}, "yes")
			require.NoError(t, err)
			fields.Title = "Team change"
			fields.Location = "Changed room"
			_, err = svc.UpdateEvent(nil, "/test", f.creator, teamEvent.ID, fields, teamEvent.UpdatedAt)
			require.NoError(t, err)
			fields.Title = "Channel change"
			_, err = f.service.UpdateEvent(nil, "/test", f.creator, channelEvent.ID, fields, channelEvent.UpdatedAt)
			require.NoError(t, err)
			host := &attendeeDeliveryHost{deliveryHost: &deliveryHost{fakeHost: f.host}}
			delivery := NewAttendeeDelivery(host, s, f.service, model.NewId(), func() bool { return true })
			delivery.now = f.clock.Now
			f.clock.Advance(time.Minute)
			if mode == "revoked" {
				f.host.teamMembers[ref.owner+"/"+f.member].DeleteAt = 1
			}
			if mode == "archived" {
				f.host.teams[ref.owner].DeleteAt = 1
			}
			require.NoError(t, delivery.Run())
			require.NoError(t, delivery.Run())
			require.Len(t, host.posts, 1, "one shared recipient batch across calendar kinds")
			require.Contains(t, host.posts[0].Message, "Channel change")
			if mode == "both" {
				require.Contains(t, host.posts[0].Message, "Team change")
			} else {
				require.NotContains(t, host.posts[0].Message, "Team change")
			}
		})
	}
}
