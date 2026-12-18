package calendar

import (
	"encoding/json"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

func sendRecord(t *testing.T, store *SQLStore, id, key, fire, status, reason string) {
	t.Helper()
	_, err := store.db.Exec("INSERT INTO dancecard_reminder_sends(reminder_id,occurrence_key,fire_at,status,reason_code,calendar_id) VALUES($1,$2,$3,$4,$5,(SELECT calendar_id FROM dancecard_reminders WHERE id=$1::varchar))", id, key, fire, status, reason)
	require.NoError(t, err)
}

func findReminderStatus(t *testing.T, list ReminderList, id string) *ReminderSendStatus {
	t.Helper()
	for _, reminder := range list.Reminders {
		if reminder.ID == id {
			return reminder.LatestSend
		}
	}
	t.Fatalf("missing reminder %s", id)
	return nil
}

func TestReminderSendStatusPrivacyAndCodes(t *testing.T) {
	for _, kind := range []model.ChannelType{model.ChannelTypeOpen, model.ChannelTypePrivate, model.ChannelTypeDirect, model.ChannelTypeGroup} {
		t.Run(string(kind), func(t *testing.T) {
			f, store := newSeriesFixture(t, kind)
			event := f.createAs(t, f.creator)
			target := ReminderTarget{EventID: event.ID}
			shared := addReminder(t, f, target, f.creator, reminderRequest(ReminderChannel, 5))
			mine := addReminder(t, f, target, f.creator, reminderRequest(ReminderPersonal, 5))
			theirs := addReminder(t, f, target, f.member, reminderRequest(ReminderPersonal, 5))
			list, err := f.service.ListReminders(nil, "/r", f.creator, target)
			require.NoError(t, err)
			require.Nil(t, findReminderStatus(t, list, shared.ID))
			const fire = "2026-12-01T15:55:00Z"
			sendRecord(t, store, mine.ID, "", fire, "sent", "delivered")
			sendRecord(t, store, theirs.ID, "", fire, "skipped", "delivery_unknown")
			for _, reason := range []string{"delivered", "too_late", "outage", "reminders_disabled", "event_changed", "occurrence_cancelled", "delivery_unknown", "event_ended", "channel_archived", "private_internal_detail"} {
				t.Run(reason, func(t *testing.T) {
					_, err = store.db.Exec("DELETE FROM dancecard_reminder_sends WHERE reminder_id=$1", shared.ID)
					require.NoError(t, err)
					status := "skipped"
					switch reason {
					case "delivered":
						status = "sent"
					case "too_late", "outage":
						status = "missed"
					}
					sendRecord(t, store, shared.ID, "", "2026-11-30T15:55:00Z", "skipped", "event_changed")
					sendRecord(t, store, shared.ID, "", fire, status, reason)
					list, err = f.service.ListReminders(nil, "/r", f.creator, target)
					require.NoError(t, err)
					require.Len(t, list.Reminders, 2)
					got := findReminderStatus(t, list, shared.ID)
					require.NotNil(t, got)
					require.Equal(t, fire, got.FireAt)
					require.Equal(t, status, got.Status)
					want := reason
					if reason == "private_internal_detail" {
						want = "unknown_reason"
					}
					require.Equal(t, want, got.ReasonCode)
					require.Nil(t, got.Recipients)
					require.Equal(t, "sent", findReminderStatus(t, list, mine.ID).Status)
					encoded, e := json.Marshal(list)
					require.NoError(t, e)
					require.NotContains(t, string(encoded), theirs.ID)
					require.NotContains(t, string(encoded), "private_internal_detail")
				})
			}
			list, err = f.service.ListReminders(nil, "/r", f.member, target)
			require.NoError(t, err)
			require.Len(t, list.Reminders, 1)
			require.Equal(t, theirs.ID, list.Reminders[0].ID)
			require.Equal(t, "delivery_unknown", list.Reminders[0].LatestSend.ReasonCode)
			_, err = f.service.ListReminders(nil, "/r", f.outside, target)
			require.ErrorIs(t, err, ErrNotFound)
			f.host.channels[f.channel].DeleteAt = 1
			list, err = f.service.ListReminders(nil, "/r", f.creator, target)
			require.NoError(t, err)
			require.Len(t, list.Reminders, 1, "archived channels keep personal history private and hide channel reminders as before")
			require.Equal(t, mine.ID, list.Reminders[0].ID)
		})
	}
}

func TestReminderSendStatusGoingCountsUseOnlyLatestSend(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	event := f.createAs(t, f.creator)
	target := ReminderTarget{EventID: event.ID}
	req := reminderRequest(ReminderChannel, 5)
	req.Audience = "going"
	r := addReminder(t, f, target, f.creator, req)
	const fire = "2026-12-01T15:55:00Z"
	sendRecord(t, store, r.ID, "", fire, "skipped", "going_fanout")
	for _, stage := range []string{"none", "mixed"} {
		if stage == "mixed" {
			for _, reason := range []string{"delivered", "delivered", "delivered", "recipient_forbidden", "recipient_not_member", "response_changed", "delivery_unknown"} {
				status := "skipped"
				if reason == "delivered" {
					status = "sent"
				}
				_, err := store.db.Exec("INSERT INTO dancecard_reminder_recipient_sends(reminder_id,occurrence_key,fire_at,recipient_id,status,reason_code,calendar_id) VALUES($1,'',$2,$3,$4,$5,(SELECT calendar_id FROM dancecard_reminders WHERE id=$1::varchar))", r.ID, fire, model.NewId(), status, reason)
				require.NoError(t, err)
			}
			// A different send identity must never inflate the displayed counts.
			sendRecord(t, store, r.ID, "", "2026-11-30T15:55:00Z", "skipped", "going_fanout")
			_, err := store.db.Exec("INSERT INTO dancecard_reminder_recipient_sends(reminder_id,occurrence_key,fire_at,recipient_id,status,reason_code,calendar_id) VALUES($1,'','2026-11-30T15:55:00Z',$2,'sent','delivered',(SELECT calendar_id FROM dancecard_reminders WHERE id=$1::varchar))", r.ID, model.NewId())
			require.NoError(t, err)
		}
		list, err := f.service.ListReminders(nil, "/r", f.creator, target)
		require.NoError(t, err)
		got := findReminderStatus(t, list, r.ID)
		require.NotNil(t, got.Recipients)
		want := ReminderRecipientCounts{}
		if stage == "mixed" {
			want = ReminderRecipientCounts{Sent: 3, Skipped: 3, Unknown: 1}
		}
		require.Equal(t, want, *got.Recipients)
		body, err := json.Marshal(got)
		require.NoError(t, err)
		require.NotContains(t, string(body), "recipient_id")
		list, err = f.service.ListReminders(nil, "/r", f.member, target)
		require.NoError(t, err)
		require.Empty(t, list.Reminders)
	}
}

func TestReminderSendStatusStableOccurrenceContext(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("3"))
	require.NoError(t, err)
	target := ReminderTarget{SeriesID: series.ID}
	req := reminderRequest(ReminderChannel, 5)
	req.ExpectedSeriesRevision = new(int64(1))
	r := addReminder(t, f, target, f.creator, req)
	occurrences := f.byKey(t, mustRange(t, "2026-12-01", "2026-12-20", "America/Denver"))
	first, second, third := occurrences["2026-12-01"], occurrences["2026-12-08"], occurrences["2026-12-15"]
	sendRecord(t, store, r.ID, first.OccurrenceKey, "2026-12-01T15:55:00Z", "sent", "delivered")
	sendRecord(t, store, r.ID, second.OccurrenceKey, "2026-12-08T15:55:00Z", "skipped", "occurrence_cancelled")
	_, err = f.service.UpdateOccurrence(nil, "/s", f.creator, series.ID, first.OccurrenceKey, 2, OccurrenceChanges{AllDay: new(false), StartTime: "2026-12-02T16:00:00Z", EndTime: "2026-12-02T17:00:00Z", TimeZone: "America/Denver"})
	require.NoError(t, err)
	_, err = f.service.CancelOccurrence(nil, "/s", f.creator, series.ID, second.OccurrenceKey, 3)
	require.NoError(t, err)
	for _, tc := range []struct{ id, reason string }{{first.ID, "delivered"}, {second.ID, "occurrence_cancelled"}, {third.ID, ""}} {
		list, e := f.service.ListReminders(nil, "/r", f.creator, ReminderTarget{EventID: tc.id})
		require.NoError(t, e)
		got := findReminderStatus(t, list, r.ID)
		if tc.reason == "" {
			require.Nil(t, got)
		} else {
			require.Equal(t, tc.reason, got.ReasonCode)
		}
		_, e = f.service.ListReminders(nil, "/r", f.outside, ReminderTarget{EventID: tc.id})
		require.ErrorIs(t, e, ErrNotFound)
	}
	list, err := f.service.ListReminders(nil, "/r", f.creator, target)
	require.NoError(t, err)
	require.Nil(t, findReminderStatus(t, list, r.ID), "series definition reads never pick an arbitrary occurrence's history")
	_, err = f.service.AddReminder(nil, "/r", f.creator, ReminderTarget{EventID: first.ID}, reminderRequest(ReminderPersonal, 0))
	require.ErrorIs(t, err, ErrNotFound, "occurrence reads must not enable per-occurrence writes")
	for _, invalid := range []ReminderTarget{{EventID: first.ID, SeriesID: series.ID}, {EventID: first.ID, OccurrenceID: first.ID}} {
		_, err = f.service.ListReminders(nil, "/r", f.creator, invalid)
		require.ErrorIs(t, err, ErrNotFound)
	}
	_, err = store.ListReminders(ReminderTarget{SeriesID: series.ID, OccurrenceID: model.NewId()}, f.creator, true)
	require.ErrorIs(t, err, ErrNotFound)
}
