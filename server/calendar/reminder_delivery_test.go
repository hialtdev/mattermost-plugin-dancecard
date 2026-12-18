package calendar

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

type deliveryHost struct {
	*fakeHost
	postMu         sync.Mutex
	posts          []*model.Post
	failPost       bool
	left           bool
	channelMissing bool
	dmFailure      bool
	teamsMissing   bool
}

func (h *deliveryHost) GetChannelMember(channel, user string) (*model.ChannelMember, *model.AppError) {
	if h.left {
		return nil, model.NewAppError("member", "missing", nil, "", 404)
	}
	return &model.ChannelMember{ChannelId: channel, UserId: user}, nil
}

func (h *deliveryHost) GetDirectChannel(_, user string) (*model.Channel, *model.AppError) {
	if h.dmFailure {
		return nil, model.NewAppError("dm", "missing", nil, "", 500)
	}
	return &model.Channel{Id: user}, nil
}

func (h *deliveryHost) GetTeam(id string) (*model.Team, *model.AppError) {
	if h.teamsMissing {
		return nil, model.NewAppError("team", "missing", nil, "", 404)
	}
	if team := h.teams[id]; team != nil {
		return team, nil
	}
	return &model.Team{Name: "dancecard"}, nil
}

func (h *deliveryHost) GetTeamsForUser(string) ([]*model.Team, *model.AppError) {
	return []*model.Team{{Name: "dancecard"}}, nil
}

func (h *deliveryHost) GetConfig() *model.Config {
	c := &model.Config{}
	c.SetDefaults()
	c.ServiceSettings.SiteURL = new("https://host.example/mm")
	return c
}

func (h *deliveryHost) CreatePost(p *model.Post) (*model.Post, *model.AppError) {
	if h.failPost {
		return nil, model.NewAppError("post", "failed", nil, "PRIVATE MESSAGE MUST NOT LEAK", 500)
	}
	h.postMu.Lock()
	defer h.postMu.Unlock()
	h.posts = append(h.posts, p)
	return p, nil
}

func (h *deliveryHost) GetChannel(id string) (*model.Channel, *model.AppError) {
	if h.channelMissing {
		return nil, model.NewAppError("channel", "missing", nil, "", 404)
	}
	return h.fakeHost.GetChannel(id)
}

func deliveryFixture(t *testing.T) (*serviceFixture, *SQLStore, *deliveryHost, *ReminderDelivery, Event, Reminder) {
	t.Helper()
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	f.host.channels[f.channel].TeamId = "team"
	event := f.createAs(t, f.creator)
	reminder := addReminder(t, f, ReminderTarget{EventID: event.ID}, f.member, reminderRequest(ReminderPersonal, 60))
	h := &deliveryHost{fakeHost: f.host}
	d := NewReminderDelivery(h, store, model.NewId(), func() bool { return true })
	d.now = f.clock.Now
	f.clock.now = time.Date(2026, 3, 1, 16, 0, 0, 0, time.UTC)
	return f, store, h, d, event, reminder
}

func sendStatus(t *testing.T, s *SQLStore, id string) (string, string) {
	t.Helper()
	var status, reason string
	require.NoError(t, s.db.QueryRow("SELECT status,reason_code FROM dancecard_reminder_sends WHERE reminder_id=$1 ORDER BY fire_at DESC LIMIT 1", id).Scan(&status, &reason))
	return status, reason
}

func TestReminderDeliveryConcurrentRunnersAndCrash(t *testing.T) {
	f, store, h, d, event, r := deliveryFixture(t)
	d2 := NewReminderDelivery(h, NewSQLStore(store.db), d.botID, d.enabled)
	d2.now = f.clock.Now
	errs := reminderRace(d.Run, d2.Run)
	for _, err := range errs {
		require.NoError(t, err)
	}
	require.Len(t, h.posts, 1)
	require.Equal(t, r.RecipientID, h.posts[0].ChannelId)
	require.Contains(t, h.posts[0].Message, "/mm/dancecard/dev.hialt.dancecard/calendar/")
	require.Contains(t, h.posts[0].Message, "event_id="+event.ID)
	status, reason := sendStatus(t, store, r.ID)
	require.Equal(t, "sent", status)
	require.Equal(t, "delivered", reason)
	require.NoError(t, d.Run())
	require.Len(t, h.posts, 1)
	// A second fixture crashes after durable claim, before any external post.
	f2, s2, h2, runner, _, r2 := deliveryFixture(t)
	claims, err := s2.ClaimDueReminders(f2.clock.Now(), 100, runner.check)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	require.NoError(t, runner.Run())
	require.Empty(t, h2.posts)
	status, reason = sendStatus(t, s2, r2.ID)
	require.Equal(t, "skipped", status)
	require.Equal(t, "delivery_unknown", reason)
	// A crash after posting but before final classification also cannot replay.
	_, postErr := h2.CreatePost(&model.Post{Message: "fixture"})
	require.Nil(t, postErr)
	require.NoError(t, runner.Run())
	require.Len(t, h2.posts, 1)
}

func TestReminderDeliveryLateMissedAndSkips(t *testing.T) {
	for _, tc := range []struct {
		name, status, reason string
		change               func(*serviceFixture, *deliveryHost, *ReminderDelivery)
	}{
		{"late allowed", "sent", "delivered", func(f *serviceFixture, _ *deliveryHost, _ *ReminderDelivery) { f.clock.Advance(15 * time.Minute) }},
		{"too late", "missed", "too_late", func(f *serviceFixture, _ *deliveryHost, _ *ReminderDelivery) {
			f.clock.Advance(15*time.Minute + time.Second)
		}},

		{"archived", "skipped", "channel_archived", func(f *serviceFixture, _ *deliveryHost, _ *ReminderDelivery) { f.host.channels[f.channel].DeleteAt = 1 }},
		{"channel missing", "skipped", "channel_missing", func(_ *serviceFixture, h *deliveryHost, _ *ReminderDelivery) { h.channelMissing = true }},
		{"inactive", "skipped", "recipient_inactive", func(f *serviceFixture, _ *deliveryHost, _ *ReminderDelivery) {
			f.host.users[f.member] = &model.User{Id: f.member, DeleteAt: 1}
		}},
		{"bot", "skipped", "recipient_bot", func(f *serviceFixture, _ *deliveryHost, _ *ReminderDelivery) {
			f.host.users[f.member] = &model.User{Id: f.member, IsBot: true}
		}},
		{"recipient missing", "skipped", "recipient_missing", func(f *serviceFixture, _ *deliveryHost, _ *ReminderDelivery) {
			f.host.userErrors[f.member] = model.NewAppError("user", "missing", nil, "", 404)
		}},
		{"access lost", "skipped", "recipient_forbidden", func(f *serviceFixture, _ *deliveryHost, _ *ReminderDelivery) {
			delete(f.host.granted, f.member+"/"+f.channel+"/"+model.PermissionReadChannel.Id)
		}},
		{"team unavailable", "skipped", "team_unavailable", func(_ *serviceFixture, h *deliveryHost, _ *ReminderDelivery) { h.teamsMissing = true }},
		{"dm unavailable", "skipped", "dm_unavailable", func(_ *serviceFixture, h *deliveryHost, _ *ReminderDelivery) { h.dmFailure = true }},
		{"posting failure", "skipped", "delivery_unknown", func(_ *serviceFixture, h *deliveryHost, _ *ReminderDelivery) { h.failPost = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, s, h, d, _, r := deliveryFixture(t)
			tc.change(f, h, d)
			err := d.Run()
			if tc.name == "posting failure" {
				require.Error(t, err)
				require.NotContains(t, err.Error(), "PRIVATE")
			} else {
				require.NoError(t, err)
			}
			status, reason := sendStatus(t, s, r.ID)
			require.Equal(t, tc.status, status)
			require.Equal(t, tc.reason, reason)
			if status != "sent" {
				require.Empty(t, h.posts)
			}
		})
	}
}

func TestReminderDeliveryMentionsAndDisabled(t *testing.T) {
	f, s, h, d, event, _ := deliveryFixture(t)
	f.clock.now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	f.host.grant(f.creator, f.channel, model.PermissionUseChannelMentions)
	req := reminderRequest(ReminderChannel, 60)
	req.MentionHere = true
	r := addReminder(t, f, ReminderTarget{EventID: event.ID}, f.creator, req)
	f.clock.now = time.Date(2026, 3, 1, 16, 0, 0, 0, time.UTC)
	delete(f.host.granted, f.creator+"/"+f.channel+"/"+model.PermissionUseChannelMentions.Id)
	require.NoError(t, d.Run())
	var channelPost *model.Post
	for _, p := range h.posts {
		if p.ChannelId == f.channel {
			channelPost = p
		}
	}
	require.NotNil(t, channelPost)
	require.NotContains(t, channelPost.Message, "@here")
	// R-REM-18: channel reminder posts carry IDs and the due time, never content.
	props, ok := channelPost.GetProp("dancecard_reminder").(map[string]any)
	require.True(t, ok, "channel reminder post props: %v", channelPost.GetProps())
	require.Equal(t, map[string]any{
		"event_id": event.ID, "reminder_id": r.ID, "occurrence_key": props["occurrence_key"],
		"fire_at": "2026-03-01T16:00:00Z", "setter_id": f.creator,
	}, props)
	for _, p := range h.posts {
		if p.ChannelId != f.channel {
			require.Nil(t, p.GetProp("dancecard_reminder"), "personal reminder DMs carry no props")
		}
	}
	status, _ := sendStatus(t, s, r.ID)
	require.Equal(t, "sent", status)
	enabled := false
	f.service.SetRemindersEnabled(func() bool { return enabled })
	d.enabled = func() bool { return enabled }
	_, err := f.service.AddReminder(nil, "/r", f.creator, ReminderTarget{EventID: event.ID}, reminderRequest(ReminderChannel, 5))
	require.ErrorContains(t, err, "disabled")
	list, err := f.service.ListReminders(nil, "/r", f.creator, ReminderTarget{EventID: event.ID})
	require.NoError(t, err)
	require.False(t, list.Enabled)
	require.NoError(t, d.Run())
	_, err = f.service.RemoveReminder(nil, "/r", f.creator, ReminderTarget{EventID: event.ID}, r.ID, nil)
	require.NoError(t, err)
	require.NotContains(t, safeReminderContent("@here @channel @all **text** [link](bad)"), "@here")
	require.Contains(t, safeReminderContent("@here"), "@\u200bhere")
}

func TestReminderDeliveryZoneRefreshAndMovedOccurrences(t *testing.T) {
	f, s := newSeriesFixture(t, model.ChannelTypeOpen)
	f.host.channels[f.channel].TeamId = "team"
	f.clock.now = time.Date(2026, 3, 7, 0, 0, 0, 0, time.UTC)
	series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, dailyAllDay("2026-03-08", "3"))
	require.NoError(t, err)
	r := addReminder(t, f, ReminderTarget{SeriesID: series.ID}, f.member, ReminderRequest{Kind: ReminderPersonal, OffsetDays: new(0)})
	f.host.users[f.member] = &model.User{Id: f.member, Timezone: map[string]string{"useAutomaticTimezone": "false", "manualTimezone": "Asia/Tokyo"}}
	f.clock.now = time.Date(2026, 3, 8, 0, 5, 0, 0, time.UTC)
	h := &deliveryHost{fakeHost: f.host}
	d := NewReminderDelivery(h, s, model.NewId(), func() bool { return true })
	d.now = f.clock.Now
	require.NoError(t, d.Run())
	require.Len(t, h.posts, 1)
	require.Contains(t, h.posts[0].Message, "March 8, 2026")
	status, _ := sendStatus(t, s, r.ID)
	require.Equal(t, "sent", status)
	nextFire(t, s, ReminderTarget{SeriesID: series.ID}, r.ID, "2026-03-09T00:00:00Z")
	// Cancels and restores use the existing transactional scheduling path.
	series, err = s.GetSeries(series.ID)
	require.NoError(t, err)
	series, err = f.service.CancelOccurrence(nil, "/s", f.creator, series.ID, "2026-03-09", series.Revision)
	require.NoError(t, err)
	nextFire(t, s, ReminderTarget{SeriesID: series.ID}, r.ID, "2026-03-10T00:00:00Z")
	_, err = f.service.RestoreOccurrence(nil, "/s", f.creator, series.ID, "2026-03-09", series.Revision)
	require.NoError(t, err)
	nextFire(t, s, ReminderTarget{SeriesID: series.ID}, r.ID, "2026-03-09T00:00:00Z")
}

func TestReminderDeliveryLocksAndTransientFailure(t *testing.T) {
	f, s, h, d, _, r := deliveryFixture(t)
	tx, err := s.beginWrite(context.Background(), f.channel)
	require.NoError(t, err)
	var wg sync.WaitGroup
	wg.Add(1)
	var runErr error
	go func() { defer wg.Done(); runErr = d.Run() }()
	wg.Wait()
	require.NoError(t, runErr)
	require.Empty(t, h.posts)
	require.NoError(t, tx.Rollback())
	f.host.userErrors[f.member] = model.NewAppError("user", "unavailable", nil, "", http.StatusInternalServerError)
	require.Error(t, d.Run())
	var n int
	require.NoError(t, s.db.QueryRow("SELECT count(*) FROM dancecard_reminder_sends WHERE reminder_id=$1", r.ID).Scan(&n))
	require.Zero(t, n)
	delete(f.host.userErrors, f.member)
	require.NoError(t, d.Run())
	require.Len(t, h.posts, 1)
	require.True(t, strings.Contains(h.posts[0].Message, "Starts:"))
}

func TestReminderDeliveryEnded(t *testing.T) {
	f, s := newSeriesFixture(t, model.ChannelTypeOpen)
	f.host.channels[f.channel].TeamId = "team"
	e, err := f.service.CreateEvent(nil, "/e", f.creator, f.channel, timed("2026-03-01T16:00:00Z", "2026-03-01T16:05:00Z"))
	require.NoError(t, err)
	r := addReminder(t, f, ReminderTarget{EventID: e.ID}, f.member, reminderRequest(ReminderPersonal, 0))
	f.clock.now = time.Date(2026, 3, 1, 16, 10, 0, 0, time.UTC)
	h := &deliveryHost{fakeHost: f.host}
	d := NewReminderDelivery(h, s, model.NewId(), func() bool { return true })
	d.now = f.clock.Now
	require.NoError(t, d.Run())
	require.Empty(t, h.posts)
	status, reason := sendStatus(t, s, r.ID)
	require.Equal(t, "missed", status)
	require.Equal(t, "event_ended", reason)
}

func TestReminderDeliveryDST(t *testing.T) {
	for _, tc := range []struct{ seed, first, second string }{
		{"2026-03-07T09:00:00", "2026-03-07T15:00:00Z", "2026-03-08T14:00:00Z"},
		{"2026-10-31T09:00:00", "2026-10-31T14:00:00Z", "2026-11-01T15:00:00Z"},
	} {
		t.Run(tc.seed, func(t *testing.T) {
			f, s := newSeriesFixture(t, model.ChannelTypeOpen)
			f.host.channels[f.channel].TeamId = "team"
			first, err := time.Parse(TimeLayout, tc.first)
			require.NoError(t, err)
			f.clock.now = first.Add(-time.Hour)
			series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, SeriesFields{Title: "DST", Schedule: Schedule{StartLocal: tc.seed, TimeZone: "America/Denver", DurationSeconds: 3600}, RRule: "FREQ=DAILY;COUNT=3"})
			require.NoError(t, err)
			target := ReminderTarget{SeriesID: series.ID}
			r := addReminder(t, f, target, f.member, reminderRequest(ReminderPersonal, 60))
			h := &deliveryHost{fakeHost: f.host}
			d := NewReminderDelivery(h, s, model.NewId(), func() bool { return true })
			d.now = f.clock.Now
			f.clock.now = first.Add(time.Minute)
			require.NoError(t, d.Run())
			require.Len(t, h.posts, 1)
			nextFire(t, s, target, r.ID, tc.second)
			second, err := time.Parse(TimeLayout, tc.second)
			require.NoError(t, err)
			f.clock.now = second.Add(time.Minute)
			require.NoError(t, d.Run())
			require.Len(t, h.posts, 2)
			require.NoError(t, d.Run())
			require.Len(t, h.posts, 2)
		})
	}
}

func TestReminderDeliveryMovedRestoredAndSplit(t *testing.T) {
	f, s := newSeriesFixture(t, model.ChannelTypeOpen)
	f.host.channels[f.channel].TeamId = "team"
	series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("4"))
	require.NoError(t, err)
	addReminder(t, f, ReminderTarget{SeriesID: series.ID}, f.member, reminderRequest(ReminderPersonal, 60))
	series, err = f.service.UpdateOccurrence(nil, "/s", f.creator, series.ID, "2026-12-01", series.Revision, OccurrenceChanges{AllDay: new(false), StartTime: "2026-12-02T16:00:00Z", EndTime: "2026-12-02T17:00:00Z", TimeZone: "America/Denver"})
	require.NoError(t, err)
	h := &deliveryHost{fakeHost: f.host}
	d := NewReminderDelivery(h, s, model.NewId(), func() bool { return true })
	d.now = f.clock.Now
	f.clock.now = time.Date(2026, 12, 1, 15, 1, 0, 0, time.UTC)
	require.NoError(t, d.Run())
	require.Empty(t, h.posts)
	f.clock.now = time.Date(2026, 12, 2, 15, 1, 0, 0, time.UTC)
	require.NoError(t, d.Run())
	require.Len(t, h.posts, 1)
	series, err = f.service.CancelOccurrence(nil, "/s", f.creator, series.ID, "2026-12-08", series.Revision)
	require.NoError(t, err)
	series, err = f.service.RestoreOccurrence(nil, "/s", f.creator, series.ID, "2026-12-08", series.Revision)
	require.NoError(t, err)
	_, following, err := f.service.UpdateFollowingOccurrences(nil, "/s", f.creator, series.ID, "2026-12-08", series.Revision, OccurrenceChanges{Location: new("Split room")}, nil, nil)
	require.NoError(t, err)
	require.NotNil(t, following)
	f.clock.now = time.Date(2026, 12, 8, 15, 1, 0, 0, time.UTC)
	require.NoError(t, d.Run())
	require.Len(t, h.posts, 2)
	require.Contains(t, h.posts[1].Message, "Split room")
	require.NoError(t, d.Run())
	require.Len(t, h.posts, 2)
}

func TestReminderDeliveryFinalRechecks(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		change       func(*serviceFixture, *SQLStore, *deliveryHost, *ReminderDelivery, Event, Reminder)
	}{
		{"deleted", "event_missing", func(f *serviceFixture, _ *SQLStore, _ *deliveryHost, _ *ReminderDelivery, e Event, _ Reminder) {
			require.NoError(t, f.service.DeleteEvent(nil, "/e", f.creator, e.ID))
		}},
		{"moved", "event_changed", func(f *serviceFixture, _ *SQLStore, _ *deliveryHost, _ *ReminderDelivery, e Event, _ Reminder) {
			fields := e.EventFields
			fields.StartTime = "2026-03-01T19:00:00Z"
			fields.EndTime = "2026-03-01T20:00:00Z"
			_, err := f.service.UpdateEvent(nil, "/e", f.creator, e.ID, fields, e.UpdatedAt)
			require.NoError(t, err)
		}},
		{"admin off", "reminders_disabled", func(_ *serviceFixture, _ *SQLStore, _ *deliveryHost, d *ReminderDelivery, _ Event, _ Reminder) {
			d.enabled = func() bool { return false }
		}},
		{"permission unavailable", "permission_unavailable", func(f *serviceFixture, _ *SQLStore, _ *deliveryHost, _ *ReminderDelivery, _ Event, _ Reminder) {
			f.host.userErrors[f.member] = model.NewAppError("user", "unavailable", nil, "", 500)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, s, h, d, e, r := deliveryFixture(t)
			claims, err := s.ClaimDueReminders(f.clock.Now(), 100, d.check)
			require.NoError(t, err)
			require.Len(t, claims, 1)
			tc.change(f, s, h, d, e, r)
			require.NoError(t, d.deliver(claims[0]))
			require.Empty(t, h.posts)
			if tc.reason != "event_missing" {
				status, reason := sendStatus(t, s, r.ID)
				require.Equal(t, "skipped", status)
				require.Equal(t, tc.reason, reason)
			}
		})
	}
}

func TestReminderDeliveryClaimFailureDoesNotStarveOtherChannels(t *testing.T) {
	f, s, h, d, _, _ := deliveryFixture(t)
	f.clock.now = f.clock.Now().Add(-time.Hour)
	channel := model.NewId()
	f.host.channels[channel] = &model.Channel{Id: channel, TeamId: "team", Type: model.ChannelTypeOpen}
	f.host.grant(f.creator, channel, model.PermissionReadChannel, model.PermissionCreatePost)
	e, err := f.service.CreateEvent(nil, "/e", f.creator, channel, timed("2026-03-01T17:00:00Z", "2026-03-01T18:00:00Z"))
	require.NoError(t, err)
	addReminder(t, f, ReminderTarget{EventID: e.ID}, f.creator, reminderRequest(ReminderPersonal, 60))
	first := min(f.channel, channel)
	f.clock.now = f.clock.Now().Add(time.Hour)
	claims, err := s.ClaimDueReminders(f.clock.Now(), 100, func(event Event, r Reminder) (string, error) {
		if event.ChannelID == first {
			return "", errors.New("transient lookup")
		}
		return d.check(event, r)
	})
	require.Error(t, err)
	require.Len(t, claims, 1)
	require.NotEqual(t, first, claims[0].Event.ChannelID)
	require.NoError(t, d.deliver(claims[0]))
	require.Len(t, h.posts, 1)
}

func TestReminderDeliveryCancelledAfterClaimAndMentionMembership(t *testing.T) {
	f, s := newSeriesFixture(t, model.ChannelTypeOpen)
	f.host.channels[f.channel].TeamId = "team"
	series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("4"))
	require.NoError(t, err)
	r := addReminder(t, f, ReminderTarget{SeriesID: series.ID}, f.member, reminderRequest(ReminderPersonal, 60))
	h := &deliveryHost{fakeHost: f.host}
	d := NewReminderDelivery(h, s, model.NewId(), func() bool { return true })
	d.now = f.clock.Now
	f.clock.now = time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	claims, err := s.ClaimDueReminders(f.clock.Now(), 100, d.check)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	_, err = f.service.CancelOccurrence(nil, "/s", f.creator, series.ID, "2026-12-01", series.Revision)
	require.NoError(t, err)
	require.NoError(t, d.deliver(claims[0]))
	require.Empty(t, h.posts)
	status, reason := sendStatus(t, s, r.ID)
	require.Equal(t, "skipped", status)
	require.Equal(t, "occurrence_cancelled", reason)
	// Bot posting bypasses host mention checks: membership AND permission are
	// required even if a cached permission survives the setter leaving.
	f.host.grant(f.creator, f.channel, model.PermissionUseChannelMentions)
	message, _, reason := d.message(claims[0].Event, Reminder{Kind: ReminderChannel, SetterID: f.creator, MentionHere: true})
	require.Empty(t, reason)
	require.True(t, strings.HasPrefix(message, "@here\n"))
	h.left = true
	message, _, reason = d.message(claims[0].Event, Reminder{Kind: ReminderChannel, SetterID: f.creator, MentionHere: true})
	require.Empty(t, reason)
	require.NotContains(t, message, "@here")
}
