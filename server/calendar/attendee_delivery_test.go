package calendar

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

type attendeeDeliveryHost struct {
	*deliveryHost
	updateFailure bool
}

func (h *attendeeDeliveryHost) GetPost(id string) (*model.Post, *model.AppError) {
	h.postMu.Lock()
	defer h.postMu.Unlock()
	for _, p := range h.posts {
		if p.Id == id {
			raw, _ := json.Marshal(p)
			var copy model.Post
			_ = json.Unmarshal(raw, &copy)
			return &copy, nil
		}
	}
	return nil, model.NewAppError("post", "missing", nil, "", 404)
}

func (h *attendeeDeliveryHost) UpdatePost(post *model.Post) (*model.Post, *model.AppError) {
	h.postMu.Lock()
	defer h.postMu.Unlock()
	if h.updateFailure {
		return nil, model.NewAppError("update", "failed", nil, "PRIVATE", 500)
	}
	for i, p := range h.posts {
		if p.Id == post.Id {
			h.posts[i] = post
			return post, nil
		}
	}
	return nil, model.NewAppError("post", "missing", nil, "", 404)
}

func (h *attendeeDeliveryHost) CreatePost(post *model.Post) (*model.Post, *model.AppError) {
	post.Id = model.NewId()
	return h.deliveryHost.CreatePost(post)
}

func attendeeDeliveryFixture(t *testing.T) (*serviceFixture, *SQLStore, *attendeeDeliveryHost, *AttendeeDelivery, Event) {
	t.Helper()
	f, s := attendeeFixture(t, model.ChannelTypeOpen)
	s.now = f.clock.Now
	f.host.channels[f.channel].TeamId = model.NewId()
	event := f.createAs(t, f.creator)
	h := &attendeeDeliveryHost{deliveryHost: &deliveryHost{fakeHost: f.host}}
	d := NewAttendeeDelivery(h, s, f.service, model.NewId(), func() bool { return true })
	d.now = f.clock.Now
	return f, s, h, d, event
}

func inviteOne(t *testing.T, f *serviceFixture, event Event) {
	t.Helper()
	_, err := f.service.Invite(nil, "/invitations", f.creator, AttendeeTarget{EventID: event.ID}, InvitationRequest{UserIDs: []string{f.member}}, false)
	require.NoError(t, err)
}

func TestAttendeeInvitationDeliveryAndActions(t *testing.T) {
	f, s, h, d, event := attendeeDeliveryFixture(t)
	inviteOne(t, f, event)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Go(func() { errs <- d.Run() })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.Len(t, h.posts, 1)
	post := h.posts[0]
	require.Contains(t, post.Message, "You are invited")
	require.Contains(t, post.Message, "/mm/")
	require.Contains(t, post.Message, event.Title)
	denied := d.InvitationAction(nil, "/action", f.creator, invitationActionID(t, post, "yes"), post.Id)
	require.NotEmpty(t, denied.EphemeralText)
	for _, answer := range []string{"yes", "maybe", "no"} {
		out := d.InvitationAction(nil, "/action", f.member, invitationActionID(t, post, answer), post.Id)
		require.Empty(t, out.EphemeralText)
		require.Contains(t, h.posts[0].Message, reminderText("en", answer))
		require.Contains(t, attendeeList(t, f, AttendeeTarget{EventID: event.ID}).Responses, AttendeeResponse{UserID: f.member, Response: answer, Source: "event"})
	}
	// A copied bot attachment on an unrelated post cannot act for its target.
	forged := &model.Post{UserId: d.botID, ChannelId: f.member}
	forged.SetProps(post.GetProps())
	forged.Id = model.NewId()
	h.posts = append(h.posts, forged)
	require.NotEmpty(t, d.InvitationAction(nil, "/action", f.member, invitationActionID(t, post, "yes"), forged.Id).EphemeralText)
	h.posts = h.posts[:1]
	_, err := f.service.Invite(nil, "/invitations", f.creator, AttendeeTarget{EventID: event.ID}, InvitationRequest{UserIDs: []string{f.member}}, true)
	require.NoError(t, err)
	require.NotEmpty(t, d.InvitationAction(nil, "/action", f.member, invitationActionID(t, post, "yes"), post.Id).EphemeralText)
	require.Contains(t, attendeeList(t, f, AttendeeTarget{EventID: event.ID}).Responses, AttendeeResponse{UserID: f.member, Response: "no", Source: "event"})
	inviteOne(t, f, event)
	require.NoError(t, d.Run())
	require.Len(t, h.posts, 1)
	require.Empty(t, d.InvitationAction(nil, "/action", f.member, invitationActionID(t, post, "yes"), post.Id).EphemeralText)
	// New schema safely refuses a reader without audience support.
	require.ErrorContains(t, migrateSQL(s.db, sqlMigrations[:4]), "newer")
	require.NoError(t, MigrateSQL(s.db))
}

func TestAttendeeInvitationActionAfterTargetChanges(t *testing.T) {
	for _, kind := range []string{"event", "series"} {
		for _, change := range []string{"invite", "reminder"} {
			t.Run(kind+"/"+change, func(t *testing.T) {
				f, _, h, d, event := attendeeDeliveryFixture(t)
				target := AttendeeTarget{EventID: event.ID}
				reminderTarget := ReminderTarget{EventID: event.ID}
				if kind == "series" {
					series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("3"))
					require.NoError(t, err)
					target = AttendeeTarget{SeriesID: series.ID}
					reminderTarget = ReminderTarget{SeriesID: series.ID}
				}
				req := InvitationRequest{UserIDs: []string{f.member}}
				if kind == "series" {
					req.ExpectedSeriesRevision = new(int64(1))
				}
				_, err := f.service.Invite(nil, "/i", f.creator, target, req, false)
				require.NoError(t, err)
				require.NoError(t, d.Run())
				require.Len(t, h.posts, 1)
				post := h.posts[0]
				if change == "invite" {
					req.UserIDs = []string{f.manager}
					if kind == "series" {
						req.ExpectedSeriesRevision = new(int64(2))
					}
					_, err = f.service.Invite(nil, "/i", f.creator, target, req, false)
					require.NoError(t, err)
				} else {
					r := reminderRequest(ReminderChannel, 0)
					r.Audience = "going"
					if kind == "series" {
						r.ExpectedSeriesRevision = new(int64(2))
					}
					addReminder(t, f, reminderTarget, f.creator, r)
				}
				out := d.InvitationAction(nil, "/action", f.member, invitationActionID(t, post, "yes"), post.Id)
				require.Empty(t, out.EphemeralText)
				require.Equal(t, 2, attendeeList(t, f, target).Counts.Yes)
			})
		}
	}
}

func TestAttendeeInvitationSkipDisabledAndCrash(t *testing.T) {
	for _, mode := range []string{"disabled", "left", "archived", "deactivated", "failure", "crash", "removed", "implicit"} {
		t.Run(mode, func(t *testing.T) {
			f, s, h, d, event := attendeeDeliveryFixture(t)
			inviteOne(t, f, event)
			switch mode {
			case "disabled":
				d.enabled = func() bool { return false }
			case "left":
				h.left = true
			case "archived":
				f.host.channels[f.channel].DeleteAt = 1
			case "deactivated":
				f.host.users[f.member].DeleteAt = 1
			case "failure":
				h.failPost = true
			case "crash":
				claims, err := s.claimInvitations(f.clock.Now())
				require.NoError(t, err)
				require.Len(t, claims, 1)
			case "removed":
				_, err := f.service.Invite(nil, "/i", f.creator, AttendeeTarget{EventID: event.ID}, InvitationRequest{UserIDs: []string{f.member}}, true)
				require.NoError(t, err)
			case "implicit":
				f.host.channels[f.channel].Type = model.ChannelTypeGroup
			}
			err := d.Run()
			if mode == "failure" {
				require.Error(t, err)
				require.NotContains(t, err.Error(), "PRIVATE")
			} else {
				require.NoError(t, err)
			}
			require.Empty(t, h.posts)
			if mode == "disabled" {
				d.enabled = func() bool { return true }
				require.NoError(t, d.Run())
				require.Len(t, h.posts, 1)
			} else {
				require.NoError(t, d.Run())
				require.Empty(t, h.posts)
			}
		})
	}
}

func TestAttendeeChangeBatchAndContentOnly(t *testing.T) {
	f, s, h, d, event := attendeeDeliveryFixture(t)
	target := AttendeeTarget{EventID: event.ID}
	respond(t, f, f.member, target, "yes")
	respond(t, f, f.manager, target, "no")
	update := func(field string) {
		cur, rev, err := s.Get(event.ID)
		require.NoError(t, err)
		switch field {
		case "title":
			cur.Title = "New title"
		case "description":
			cur.Description = "New description"
		case "location":
			cur.Location = "Room 2"
		case "time":
			cur.StartTime = "2026-03-01T18:00:00Z"
			cur.EndTime = "2026-03-01T19:00:00Z"
		}
		_, err = s.Update(cur, rev, cur.CreatorID)
		require.NoError(t, err)
	}
	update("title")
	update("description")
	var n int
	require.NoError(t, s.db.QueryRow("SELECT count(*) FROM dancecard_attendee_notices").Scan(&n))
	require.Zero(t, n)
	update("location")
	update("time")
	var pending string
	require.NoError(t, s.db.QueryRow("SELECT items::text FROM dancecard_attendee_notices").Scan(&pending))
	require.NotContains(t, pending, "New description")
	require.NoError(t, d.Run())
	require.Empty(t, h.posts)
	f.clock.now = f.clock.now.Add(time.Minute)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Go(func() { errs <- d.Run() })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.Len(t, h.posts, 1)
	require.Contains(t, h.posts[0].Message, "Time changed")
	require.Contains(t, h.posts[0].Message, "Location changed")
	require.Equal(t, f.member, h.posts[0].ChannelId)
	var raw string
	require.NoError(t, s.db.QueryRow("SELECT items::text FROM dancecard_attendee_notices").Scan(&raw))
	require.Equal(t, "[]", raw)
	// Deletion captures eligibility before the target and its answers cascade.
	cur, rev, err := s.Get(event.ID)
	require.NoError(t, err)
	require.NoError(t, s.Delete(cur.ID, rev, cur.CreatorID))
	f.clock.now = f.clock.now.Add(time.Minute)
	require.NoError(t, d.Run())
	require.Len(t, h.posts, 2)
	require.Contains(t, h.posts[1].Message, "Event deleted")
}

func TestGoingReminderAudience(t *testing.T) {
	f, s, h, _, event, r := deliveryFixture(t)
	s.now = f.clock.Now
	// Replace the fixture's personal definition with a Going channel definition.
	_, err := f.service.RemoveReminder(nil, "/r", f.member, ReminderTarget{EventID: event.ID}, r.ID, nil)
	require.NoError(t, err)
	req := reminderRequest(ReminderChannel, 60)
	req.Audience = "going"
	r = addReminder(t, f, ReminderTarget{EventID: event.ID}, f.creator, req)
	respond(t, f, f.member, AttendeeTarget{EventID: event.ID}, "yes")
	respond(t, f, f.manager, AttendeeTarget{EventID: event.ID}, "maybe")
	respond(t, f, f.creator, AttendeeTarget{EventID: event.ID}, "no")
	d := NewReminderDelivery(h, s, model.NewId(), func() bool { return true })
	d.now = f.clock.Now
	claims, err := s.ClaimDueReminders(f.clock.Now(), 100, d.check)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	require.Len(t, claims[0].Recipients, 2)
	// A No after claiming is respected at the last possible check.
	respond(t, f, f.manager, AttendeeTarget{EventID: event.ID}, "no")
	require.NoError(t, d.deliver(claims[0]))
	require.Len(t, h.posts, 1)
	require.Equal(t, f.member, h.posts[0].ChannelId)
	require.NotContains(t, h.posts[0].Message, "@here")
	require.NoError(t, d.Run())
	require.Len(t, h.posts, 1)
	var sent, skipped int
	require.NoError(t, s.db.QueryRow("SELECT count(*) FILTER(WHERE status='sent'),count(*) FILTER(WHERE reason_code='response_changed') FROM dancecard_reminder_recipient_sends WHERE reminder_id=$1", r.ID).Scan(&sent, &skipped))
	require.Equal(t, 1, sent)
	require.Equal(t, 1, skipped)
	// Moving the event later after the fanout never resends (R-REM-9, D-31).
	cur, _, err := s.Get(event.ID)
	require.NoError(t, err)
	fields := cur.EventFields
	fields.StartTime, fields.EndTime = "2026-03-01T19:00:00Z", "2026-03-01T20:00:00Z"
	_, err = f.service.UpdateEvent(nil, "/e", f.creator, cur.ID, fields, cur.UpdatedAt)
	require.NoError(t, err)
	f.clock.now = time.Date(2026, 3, 1, 18, 1, 0, 0, time.UTC)
	require.NoError(t, d.Run())
	require.Len(t, h.posts, 1)
	// Replayed claimed identities cannot be consumed again.
	tx, err := s.begin(context.Background(), nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	copy := claims[0]
	copy.Recipients = nil
	require.NoError(t, claimGoingRecipients(context.Background(), tx, &copy))
	require.Empty(t, copy.Recipients)
}

func TestAttendeeAudienceSchemaMigrationFailureAndRefusal(t *testing.T) {
	_, db, _ := sqlFixture(t)
	_, err := db.Exec(dropAllTables)
	require.NoError(t, err)
	require.NoError(t, migrateSQL(db, sqlMigrations[:4]))
	channel, eventID, setter := model.NewId(), model.NewId(), model.NewId()
	_, err = db.Exec("INSERT INTO dancecard_channels VALUES($1)", channel)
	require.NoError(t, err)
	fields := sqlEvent(channel, allDay("2027-03-01", "2027-03-02"))
	fields.ID = eventID
	raw, err := json.Marshal(fields)
	require.NoError(t, err)
	_, err = db.Exec("INSERT INTO dancecard_events(id,channel_id,revision,data,all_day,start_date,end_date) VALUES($1,$2,1,$3,true,'2027-03-01','2027-03-02')", eventID, channel, string(raw))
	require.NoError(t, err)
	id := model.NewId()
	_, err = db.Exec("INSERT INTO dancecard_reminders(id,channel_id,event_id,kind,setter_id,offset_days,time_zone) VALUES($1,$2,$3,'channel',$4,0,'America/Denver')", id, channel, eventID, setter)
	require.NoError(t, err)
	broken := sqlMigrations[4]
	broken.statements = append(append([]string{}, broken.statements...), "SELECT 1/0")
	require.Error(t, migrateSQL(db, append(append([]sqlMigration{}, sqlMigrations[:4]...), broken)))
	version, readable := schemaVersion(t, db)
	require.Equal(t, 4, version)
	require.Equal(t, 1, readable)
	require.NoError(t, MigrateSQL(db))
	var audience string
	require.NoError(t, db.QueryRow("SELECT audience FROM dancecard_reminders WHERE id=$1", id).Scan(&audience))
	require.Equal(t, "channel", audience)
	require.ErrorContains(t, migrateSQL(db, sqlMigrations[:4]), "newer")
	require.NoError(t, MigrateSQL(db))
	require.NoError(t, db.QueryRow("SELECT audience FROM dancecard_reminders WHERE id=$1", id).Scan(&audience))
	require.Equal(t, "channel", audience)
}

func TestGoingEffectiveOccurrenceAndSplitHistory(t *testing.T) {
	f, s := attendeeFixture(t, model.ChannelTypeOpen)
	s.now = f.clock.Now
	series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("3"))
	require.NoError(t, err)
	rows := stored(t, s, series.ID)
	respond(t, f, f.member, AttendeeTarget{SeriesID: series.ID}, "yes")
	respond(t, f, f.member, AttendeeTarget{EventID: rows[dec15].ID}, "no")
	require.True(t, s.isGoing(AttendeeTarget{SeriesID: series.ID, OccurrenceID: rows[dec1].ID}, f.member))
	require.False(t, s.isGoing(AttendeeTarget{SeriesID: series.ID, OccurrenceID: rows[dec15].ID}, f.member))
	req := reminderRequest(ReminderChannel, 0)
	req.Audience = "going"
	req.ExpectedSeriesRevision = new(int64(1))
	reminder := addReminder(t, f, ReminderTarget{SeriesID: series.ID}, f.creator, req)
	_, err = s.db.Exec("INSERT INTO dancecard_reminder_recipient_sends(reminder_id,occurrence_key,fire_at,recipient_id,status,reason_code,calendar_id) VALUES($1,$2,'2026-12-15T16:00:00Z',$3,'sent','delivered',(SELECT calendar_id FROM dancecard_reminders WHERE id=$1::varchar))", reminder.ID, dec15, f.member)
	require.NoError(t, err)
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, dec15, 2, OccurrenceChanges{AllDay: new(false), StartTime: "2026-12-28T16:00:00Z", EndTime: "2026-12-28T17:00:00Z", TimeZone: "America/Denver"})
	require.NoError(t, err)
	_, following, err := f.service.UpdateFollowingOccurrences(nil, "/m", f.creator, series.ID, dec15, 3, OccurrenceChanges{Location: new("Split room")}, nil, nil)
	require.NoError(t, err)
	require.NotNil(t, following)
	future := stored(t, s, following.ID)
	require.False(t, s.isGoing(AttendeeTarget{SeriesID: following.ID, OccurrenceID: future[dec15].ID}, f.member))
	var n int
	require.NoError(t, s.db.QueryRow("SELECT count(*) FROM dancecard_reminder_recipient_sends x JOIN dancecard_reminders r ON r.id=x.reminder_id WHERE r.series_id=$1", following.ID).Scan(&n))
	require.Equal(t, 1, n)
	_, err = f.service.CancelOccurrence(nil, "/m", f.creator, following.ID, dec15, 1)
	require.NoError(t, err)
	_, err = f.service.RestoreOccurrence(nil, "/m", f.creator, following.ID, dec15, 2)
	require.NoError(t, err)
	require.False(t, s.isGoing(AttendeeTarget{SeriesID: following.ID, OccurrenceID: future[dec15].ID}, f.member))
}

func TestGoingAudienceValidationAndAllDayDST(t *testing.T) {
	for _, r := range []Reminder{{Kind: ReminderPersonal, Audience: "going", OffsetMinutes: new(5)}, {Kind: ReminderChannel, Audience: "other", OffsetMinutes: new(5)}, {Kind: ReminderChannel, Audience: "going", MentionHere: true, OffsetMinutes: new(5)}} {
		require.Error(t, r.validate(false))
	}
	for _, tc := range []struct{ date, want string }{{"2027-03-14", "2027-03-14T15:00:00Z"}, {"2027-11-07", "2027-11-07T16:00:00Z"}} {
		r := Reminder{Kind: ReminderChannel, Audience: "going", OffsetDays: new(0), TimeZone: "America/Denver"}
		fire, err := r.fireTime(allDay(tc.date, tc.date))
		require.NoError(t, err)
		require.Equal(t, tc.want, fire.UTC().Format(TimeLayout))
	}
}

func TestAttendeeChangeNoticeSkipsAndCrash(t *testing.T) {
	for _, mode := range []string{"disabled", "left", "archived", "failure", "crash"} {
		t.Run(mode, func(t *testing.T) {
			f, s, h, d, event := attendeeDeliveryFixture(t)
			respond(t, f, f.member, AttendeeTarget{EventID: event.ID}, "maybe")
			cur, rev, err := s.Get(event.ID)
			require.NoError(t, err)
			cur.Location = "Changed"
			_, err = s.Update(cur, rev, cur.CreatorID)
			require.NoError(t, err)
			f.clock.now = f.clock.now.Add(time.Minute)
			switch mode {
			case "disabled":
				d.enabled = func() bool { return false }
			case "left":
				h.left = true
			case "archived":
				f.host.channels[f.channel].DeleteAt = 1
			case "failure":
				h.failPost = true
			case "crash":
				claims, e := s.claimNotices(d.now())
				require.NoError(t, e)
				require.Len(t, claims, 1)
			}
			err = d.Run()
			if mode == "failure" {
				require.Error(t, err)
				require.NotContains(t, err.Error(), "PRIVATE")
			} else {
				require.NoError(t, err)
			}
			require.Empty(t, h.posts)
			if mode == "disabled" {
				d.enabled = func() bool { return true }
				require.NoError(t, d.Run())
				require.Len(t, h.posts, 1)
			} else {
				require.NoError(t, d.Run())
				require.Empty(t, h.posts)
			}
		})
	}
}

func TestAttendeeInvitationActionFailures(t *testing.T) {
	for _, mode := range []string{"left", "disabled", "nonbot", "update"} {
		t.Run(mode, func(t *testing.T) {
			f, _, h, d, event := attendeeDeliveryFixture(t)
			inviteOne(t, f, event)
			require.NoError(t, d.Run())
			post := h.posts[0]
			switch mode {
			case "left":
				h.left = true
			case "disabled":
				d.enabled = func() bool { return false }
			case "nonbot":
				h.posts[0].UserId = f.creator
			case "update":
				h.updateFailure = true
			}
			out := d.InvitationAction(nil, "/action", f.member, invitationActionID(t, post, "yes"), post.Id)
			if mode == "disabled" {
				require.Empty(t, out.EphemeralText)
			} else {
				require.NotEmpty(t, out.EphemeralText)
			}
			list := attendeeList(t, f, AttendeeTarget{EventID: event.ID})
			switch mode {
			case "disabled":
				require.Equal(t, 2, list.Counts.Yes)
			case "update":
				require.Equal(t, 2, list.Counts.Yes)
				require.Contains(t, out.EphemeralText, "saved")
			default:
				require.Equal(t, 1, list.Counts.Yes)
			}
		})
	}
}

func invitationActionID(t *testing.T, post *model.Post, answer string) string {
	t.Helper()
	var attachments []*model.MessageAttachment
	raw, err := json.Marshal(post.GetProp("attachments"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &attachments))
	for _, a := range attachments {
		for _, action := range a.Actions {
			if action.Name == reminderText("en", answer) {
				return action.Id
			}
		}
	}
	t.Fatal("invitation button not found")
	return ""
}

func TestAttendeeNoticeFullMinuteWindow(t *testing.T) {
	f, s, _, _, event := attendeeDeliveryFixture(t)
	f.clock.now = f.clock.now.Add(750 * time.Millisecond)
	respond(t, f, f.member, AttendeeTarget{EventID: event.ID}, "yes")
	cur, rev, err := s.Get(event.ID)
	require.NoError(t, err)
	cur.Location = "Changed"
	_, err = s.Update(cur, rev, cur.CreatorID)
	require.NoError(t, err)
	early, err := s.claimNotices(f.clock.now.Add(59500 * time.Millisecond))
	require.NoError(t, err)
	require.Empty(t, early)
	due, err := s.claimNotices(f.clock.now.Add(time.Minute))
	require.NoError(t, err)
	require.Len(t, due, 1)
}
