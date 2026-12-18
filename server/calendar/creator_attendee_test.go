package calendar

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

func TestCreatorStartsYesAndCanChangeOrClear(t *testing.T) {
	for _, series := range []bool{false, true} {
		t.Run(map[bool]string{false: "event", true: "series"}[series], func(t *testing.T) {
			f, store := attendeeFixture(t, model.ChannelTypeOpen)
			var target AttendeeTarget
			if series {
				s, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("4"))
				require.NoError(t, err)
				target.SeriesID = s.ID
			} else {
				e, err := f.service.CreateEvent(nil, "/e", f.creator, f.channel, allDay("2026-12-01", "2026-12-02"))
				require.NoError(t, err)
				target.EventID = e.ID
			}
			list := attendeeList(t, f, target)
			require.Empty(t, list.Invited, "a default response is not an invitation")
			require.Equal(t, AttendeeCounts{Yes: 1}, list.Counts)
			source := "event"
			if series {
				source = "series"
			}
			require.Equal(t, []AttendeeResponse{{UserID: f.creator, Response: "yes", Source: source}}, list.Responses)
			require.True(t, store.isGoing(target, f.creator))
			respond(t, f, f.creator, target, "no")
			require.Equal(t, AttendeeCounts{No: 1}, attendeeList(t, f, target).Counts)
			require.False(t, store.isGoing(target, f.creator))
			respond(t, f, f.creator, target, "")
			require.Empty(t, attendeeList(t, f, target).Responses)
			if series {
				current, err := store.GetSeries(target.SeriesID)
				require.NoError(t, err)
				require.EqualValues(t, 1, current.Revision)
				_, err = f.service.UpdateAllOccurrences(nil, "/m", f.creator, current.ID, dec15, 1, OccurrenceChanges{Location: new("Room")}, nil, nil)
				require.NoError(t, err)
			} else {
				current, rev, err := store.Get(target.EventID)
				require.NoError(t, err)
				require.EqualValues(t, 1, rev)
				fields := current.EventFields
				fields.Location = "Room"
				_, err = f.service.UpdateEvent(nil, "/m", f.creator, current.ID, fields, current.UpdatedAt)
				require.NoError(t, err)
			}
			require.Empty(t, attendeeList(t, f, target).Responses, "editing never reseeds a cleared answer")
		})
	}
}

func TestCreatorResponseRollsBackWithCreate(t *testing.T) {
	f, store := attendeeFixture(t, model.ChannelTypeOpen)
	_, err := store.db.Exec(`CREATE FUNCTION reject_creator_response() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test response insert failure'; END $$; CREATE TRIGGER reject_creator_response BEFORE INSERT ON dancecard_responses FOR EACH ROW EXECUTE FUNCTION reject_creator_response()`)
	require.NoError(t, err)
	_, err = f.service.CreateEvent(nil, "/e", f.creator, f.channel, allDay("2026-12-01", "2026-12-02"))
	require.Error(t, err)
	_, err = f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("4"))
	require.Error(t, err)
	var n int
	require.NoError(t, store.db.QueryRow("SELECT (SELECT count(*) FROM dancecard_events)+(SELECT count(*) FROM dancecard_series)+(SELECT count(*) FROM dancecard_occurrences)+(SELECT count(*) FROM dancecard_event_months)+(SELECT count(*) FROM dancecard_occurrence_months)").Scan(&n))
	require.Zero(t, n, "failed response insert rolls back the entire create")
	require.Empty(t, f.host.published, "uncommitted creates are never broadcast")
}

func TestExistingEventDoesNotGainCreatorResponse(t *testing.T) {
	f, store := attendeeFixture(t, model.ChannelTypeOpen)
	// Insert a pre-feature event without using today's Create implementation.
	e := sqlEvent(f.channel, allDay("2026-12-01", "2026-12-02"))
	e.CreatorID = f.creator
	raw, err := json.Marshal(e)
	require.NoError(t, err)
	_, err = store.db.Exec("INSERT INTO dancecard_channels(id) VALUES($1)", e.ChannelID)
	require.NoError(t, err)
	_, err = store.db.Exec("INSERT INTO dancecard_calendars(id,kind,owner_id) VALUES('c:'||$1::varchar,'channel',$1)", e.ChannelID)
	require.NoError(t, err)
	_, err = store.db.Exec("INSERT INTO dancecard_events(id,channel_id,revision,data,all_day,start_date,end_date,calendar_id) VALUES($1,$2,1,$3,true,$4,$5,'c:'||$2::varchar)", e.ID, e.ChannelID, string(raw), e.StartDate, e.EndDate)
	require.NoError(t, err)
	_, err = store.db.Exec("INSERT INTO dancecard_event_months(event_id,channel_id,month,calendar_id) VALUES($1,$2,'202612','c:'||$2::varchar)", e.ID, e.ChannelID)
	require.NoError(t, err)
	require.NoError(t, MigrateSQL(store.db))
	require.Empty(t, attendeeList(t, f, AttendeeTarget{EventID: e.ID}).Responses)
	fields := e.EventFields
	fields.Location = "Changed room"
	_, err = f.service.UpdateEvent(nil, "/m", f.creator, e.ID, fields, e.UpdatedAt)
	require.NoError(t, err)
	require.Empty(t, attendeeList(t, f, AttendeeTarget{EventID: e.ID}).Responses, "no backfill on activation or update")
}

func TestNoticeExcludesActingUserAcrossWritePaths(t *testing.T) {
	for _, actorName := range []string{"creator", "admin"} {
		for _, action := range []string{"event edit", "event delete", "occurrence edit", "occurrence cancel", "series edit", "series delete", "following edit", "following delete"} {
			t.Run(actorName+"/"+action, func(t *testing.T) {
				f, store := attendeeFixture(t, model.ChannelTypeOpen)
				actor := f.creator
				if actorName == "admin" {
					actor = f.manager
				}
				var target AttendeeTarget
				if action == "event edit" || action == "event delete" {
					e, err := f.service.CreateEvent(nil, "/e", f.creator, f.channel, allDay("2026-12-01", "2026-12-02"))
					require.NoError(t, err)
					target.EventID = e.ID
				} else {
					s, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("4"))
					require.NoError(t, err)
					target.SeriesID = s.ID
				}
				respond(t, f, f.member, target, "maybe")
				respond(t, f, f.manager, target, "yes")
				var err error
				location := OccurrenceChanges{Location: new("New room")}
				switch action {
				case "event edit":
					e, _, getErr := store.Get(target.EventID)
					require.NoError(t, getErr)
					fields := e.EventFields
					fields.Location = "New room"
					_, err = f.service.UpdateEvent(nil, "/m", actor, e.ID, fields, e.UpdatedAt)
				case "event delete":
					err = f.service.DeleteEvent(nil, "/m", actor, target.EventID)
				case "occurrence edit":
					_, err = f.service.UpdateOccurrence(nil, "/m", actor, target.SeriesID, dec15, 1, location)
				case "occurrence cancel":
					_, err = f.service.CancelOccurrence(nil, "/m", actor, target.SeriesID, dec15, 1)
				case "series edit":
					_, err = f.service.UpdateAllOccurrences(nil, "/m", actor, target.SeriesID, dec15, 1, location, nil, nil)
				case "series delete":
					_, err = f.service.DeleteAllOccurrences(nil, "/m", actor, target.SeriesID, dec15, 1)
				case "following edit":
					_, _, err = f.service.UpdateFollowingOccurrences(nil, "/m", actor, target.SeriesID, dec15, 1, location, nil, nil)
				case "following delete":
					_, err = f.service.DeleteFollowingOccurrences(nil, "/m", actor, target.SeriesID, dec15, 1)
				}
				require.NoError(t, err)
				rows, err := store.db.QueryContext(context.Background(), "SELECT recipient_id FROM dancecard_attendee_notices ORDER BY recipient_id")
				require.NoError(t, err)
				defer func() { require.NoError(t, rows.Close()) }()
				var recipients []string
				for rows.Next() {
					var id string
					require.NoError(t, rows.Scan(&id))
					recipients = append(recipients, id)
				}
				require.NoError(t, rows.Err())
				expected := []string{f.member}
				if actorName == "admin" {
					expected = append(expected, f.creator)
				} else {
					expected = append(expected, f.manager)
				}
				require.ElementsMatch(t, expected, recipients, "other Yes/Maybe people still get the change")
				require.NotContains(t, recipients, actor)
			})
		}
	}
}

func TestGoingReminderIncludesCreatorWithoutInvitation(t *testing.T) {
	f, store, h, _, event, personal := deliveryFixture(t)
	store.now = f.clock.Now
	_, err := f.service.RemoveReminder(nil, "/r", f.member, ReminderTarget{EventID: event.ID}, personal.ID, nil)
	require.NoError(t, err)
	request := reminderRequest(ReminderChannel, 60)
	request.Audience = "going"
	addReminder(t, f, ReminderTarget{EventID: event.ID}, f.creator, request)
	delivery := NewReminderDelivery(h, store, model.NewId(), func() bool { return true })
	delivery.now = f.clock.Now
	claims, err := store.ClaimDueReminders(f.clock.Now(), 100, delivery.check)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	require.Len(t, claims[0].Recipients, 1)
	require.Equal(t, event.CreatorID, claims[0].Recipients[0])
	require.NoError(t, delivery.deliver(claims[0]))
	require.Len(t, h.posts, 1)
	require.Equal(t, event.CreatorID, h.posts[0].ChannelId)
}
