package calendar

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

type purgeHost struct {
	channels map[string]*model.Channel
	errors   map[string]*model.AppError
	kv       map[string][]byte
	kvErr    *model.AppError
	audits   []*model.AuditRecord
}

func newPurgeHost() *purgeHost {
	return &purgeHost{channels: map[string]*model.Channel{}, errors: map[string]*model.AppError{}, kv: map[string][]byte{}}
}

func (h *purgeHost) GetChannel(id string) (*model.Channel, *model.AppError) {
	if err := h.errors[id]; err != nil {
		return nil, err
	}
	if c, ok := h.channels[id]; ok {
		return c, nil
	}
	return nil, model.NewAppError("GetChannel", "app.channel.get.existing.app_error", nil, "", http.StatusNotFound)
}
func (h *purgeHost) LogAuditRec(rec *model.AuditRecord) { h.audits = append(h.audits, rec) }
func (h *purgeHost) KVGet(key string) ([]byte, *model.AppError) {
	if h.kvErr != nil {
		return nil, h.kvErr
	}
	return h.kv[key], nil
}

func (h *purgeHost) KVSet(key string, value []byte) *model.AppError {
	if h.kvErr != nil {
		return h.kvErr
	}
	h.kv[key] = value
	return nil
}

func (h *purgeHost) KVDelete(key string) *model.AppError {
	if h.kvErr != nil {
		return h.kvErr
	}
	delete(h.kv, key)
	return nil
}

type purgeStore struct {
	ids     []string
	purged  []string
	listErr error
	err     error
}

func (s *purgeStore) ChannelIDsAfter(after string, limit int) ([]string, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	out := []string{}
	for _, id := range s.ids {
		if id > after && len(out) < limit {
			out = append(out, id)
		}
	}
	return out, nil
}

func (s *purgeStore) PurgeChannel(id string) (PurgeCounts, error) {
	if s.err != nil {
		return PurgeCounts{}, s.err
	}
	s.purged = append(s.purged, id)
	return PurgeCounts{Events: 2, Series: 1}, nil
}

func purgeFixture(ids ...string) (*ChannelPurge, *purgeHost, *purgeStore, *testClock) {
	h := newPurgeHost()
	ids = slices.Clone(ids)
	slices.Sort(ids)
	s := &purgeStore{ids: ids}
	clock := &testClock{now: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)}
	p := NewChannelPurge(h, s)
	p.now = clock.Now
	return p, h, s, clock
}

func TestChannelPurgeWaitsForSecondSighting(t *testing.T) {
	gone, archived, flaky, back := "a"+model.NewId()[1:], "b"+model.NewId()[1:], "c"+model.NewId()[1:], "d"+model.NewId()[1:]
	p, h, s, clock := purgeFixture(gone, archived, flaky, back)
	h.channels[archived] = &model.Channel{Id: archived, DeleteAt: 1}
	h.errors[flaky] = model.NewAppError("GetChannel", "app.channel.get.find.app_error", nil, "", http.StatusInternalServerError)

	require.NoError(t, p.Run())
	require.Empty(t, s.purged)
	require.Contains(t, h.kv, purgeMissingPrefix+gone)
	require.Contains(t, h.kv, purgeMissingPrefix+back)
	require.NotContains(t, h.kv, purgeMissingPrefix+archived, "an archived channel is found, not missing")
	require.NotContains(t, h.kv, purgeMissingPrefix+flaky, "only not-found counts as deleted")
	require.NotContains(t, h.kv, purgeCursorKey, "a full pass resets the cursor")

	// The channel comes back: the mark is cleared and the clock restarts.
	h.channels[back] = &model.Channel{Id: back}
	clock.Advance(purgeGrace - time.Second)
	require.NoError(t, p.Run())
	require.Empty(t, s.purged)
	require.NotContains(t, h.kv, purgeMissingPrefix+back)

	clock.Advance(time.Second)
	require.NoError(t, p.Run())
	require.Equal(t, []string{gone}, s.purged)
	require.NotContains(t, h.kv, purgeMissingPrefix+gone)
	require.Len(t, h.audits, 1)
	rec := h.audits[0]
	require.Equal(t, "purgeCalendarChannel", rec.EventName)
	require.Equal(t, model.AuditStatusSuccess, rec.Status)
	params := rec.EventData.Parameters
	require.Equal(t, gone, params["channel_id"])
	require.Equal(t, 2, params["events"])
	require.Equal(t, 1, params["series"])
	raw, err := json.Marshal(rec)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "title")

	// A temporary error never starts or advances a mark.
	h.errors[flaky] = nil
	require.NoError(t, p.Run())
	require.Contains(t, h.kv, purgeMissingPrefix+flaky)
}

func TestChannelPurgeBudgetResumesFromCursor(t *testing.T) {
	ids := []string{}
	for range purgeBatch + 5 {
		ids = append(ids, model.NewId())
	}
	p, h, _, clock := purgeFixture(ids...)
	for _, id := range ids {
		h.channels[id] = &model.Channel{Id: id}
	}
	// Each channel check spends a minute of the five-minute budget.
	checks := 0
	p.host = &countingHost{purgeHost: h, onGet: func() { checks++; clock.Advance(time.Minute) }}
	require.NoError(t, p.Run())
	require.Equal(t, 5, checks)
	cursor := string(h.kv[purgeCursorKey])
	require.True(t, model.IsValidId(cursor))
	clock.Advance(24 * time.Hour)
	checks = 0
	p.host = &countingHost{purgeHost: h, onGet: func() { checks++ }}
	require.NoError(t, p.Run())
	require.Equal(t, len(ids)-5, checks, "the next run continues after the cursor and finishes the pass")
	require.NotContains(t, h.kv, purgeCursorKey)
}

type countingHost struct {
	*purgeHost
	onGet func()
}

func (h *countingHost) GetChannel(id string) (*model.Channel, *model.AppError) {
	h.onGet()
	return h.purgeHost.GetChannel(id)
}

func TestChannelPurgeErrors(t *testing.T) {
	id := model.NewId()
	p, h, s, clock := purgeFixture(id)
	s.listErr = errors.New("list")
	require.Error(t, p.Run())
	s.listErr = nil

	h.kvErr = model.NewAppError("KVGet", "kv", nil, "", http.StatusInternalServerError)
	require.Error(t, p.Run())
	h.kvErr = nil

	require.NoError(t, p.Run())
	clock.Advance(purgeGrace)
	s.err = errors.New("purge")
	require.Error(t, p.Run())
	require.Contains(t, h.kv, purgeMissingPrefix+id, "a failed purge keeps the mark for the next run")
	require.Len(t, h.audits, 1)
	require.Equal(t, model.AuditStatusFail, h.audits[0].Status)
	s.err = nil
	require.NoError(t, p.Run())
	require.Equal(t, []string{id}, s.purged)

	// A corrupt mark restarts the wait instead of purging.
	other := model.NewId()
	s.ids = []string{other}
	h.kv[purgeMissingPrefix+other] = []byte("garbage")
	require.NoError(t, p.Run())
	require.Len(t, s.purged, 1)
	require.NotEqual(t, "garbage", string(h.kv[purgeMissingPrefix+other]))
}

func TestSQLPurgeChannel(t *testing.T) {
	f, store := attendeeFixture(t, model.ChannelTypeOpen)
	other := model.NewId()
	f.host.channels[other] = &model.Channel{Id: other, Type: model.ChannelTypeOpen}
	f.host.grant(f.creator, other, member...)
	f.host.grant(f.member, other, member...)

	fill := func(channel string) (Event, Series) {
		event, err := f.service.CreateEvent(nil, "/e", f.creator, channel, timed("2026-03-01T17:00:00Z", "2026-03-01T18:00:00Z"))
		require.NoError(t, err)
		series, err := f.service.CreateSeries(nil, "/s", f.creator, channel, weekly("3"))
		require.NoError(t, err)
		addReminder(t, f, ReminderTarget{EventID: event.ID}, f.creator, reminderRequest(ReminderChannel, 5))
		addReminder(t, f, ReminderTarget{SeriesID: series.ID}, f.member, reminderRequest(ReminderPersonal, 10))
		_, err = f.service.Invite(nil, "/i", f.creator, AttendeeTarget{EventID: event.ID}, InvitationRequest{UserIDs: []string{f.member}}, false)
		require.NoError(t, err)
		respond(t, f, f.member, AttendeeTarget{EventID: event.ID}, "yes")
		respond(t, f, f.member, AttendeeTarget{SeriesID: series.ID}, "maybe")
		return event, series
	}
	gone, _ := fill(f.channel)
	kept, _ := fill(other)
	// Calendar-scoped rows share the recipient's delivery batch.
	for _, event := range []Event{gone, kept} {
		items, err := json.Marshal([]attendeeNotice{{Event: event, Changes: []string{"time"}}})
		require.NoError(t, err)
		_, err = store.db.Exec("INSERT INTO dancecard_attendee_notices(id,recipient_id,due_at,items,calendar_id) VALUES($1,$2,now(),$3,'c:'||$4::varchar)", model.NewId(), f.member, string(items), event.ChannelID)
		require.NoError(t, err)
	}

	count := func(channel string) map[string]int {
		out := map[string]int{}
		for table, q := range map[string]string{
			"channels":       "SELECT count(*) FROM dancecard_channels WHERE id=$1",
			"events":         "SELECT count(*) FROM dancecard_events WHERE channel_id=$1",
			"event_months":   "SELECT count(*) FROM dancecard_event_months WHERE channel_id=$1",
			"series":         "SELECT count(*) FROM dancecard_series WHERE channel_id=$1",
			"occurrences":    "SELECT count(*) FROM dancecard_occurrences WHERE channel_id=$1",
			"occ_months":     "SELECT count(*) FROM dancecard_occurrence_months WHERE channel_id=$1",
			"reminders":      "SELECT count(*) FROM dancecard_reminders WHERE channel_id=$1",
			"invitations":    "SELECT count(*) FROM dancecard_invitations i LEFT JOIN dancecard_events e ON e.id=i.event_id LEFT JOIN dancecard_series s ON s.id=i.series_id WHERE COALESCE(e.channel_id,s.channel_id)=$1",
			"responses":      "SELECT count(*) FROM dancecard_responses r LEFT JOIN dancecard_events e ON e.id=r.event_id LEFT JOIN dancecard_series s ON s.id=r.series_id WHERE COALESCE(e.channel_id,s.channel_id)=$1",
			"invitation_dms": "SELECT count(*) FROM dancecard_attendee_invitations_sent WHERE channel_id=$1",
			"notice_items":   "SELECT count(*) FROM dancecard_attendee_notices n, jsonb_array_elements(n.items) i WHERE i->'event'->>'channel_id'=$1",
		} {
			var n int
			require.NoError(t, store.db.QueryRow(q, channel).Scan(&n), table)
			out[table] = n
		}
		return out
	}
	before := count(other)
	full := count(f.channel)
	for table, n := range full {
		require.Positive(t, n, "fixture should fill %s", table)
	}

	// Two nodes purging at once: one removes everything, the other nothing.
	var wg sync.WaitGroup
	results := make(chan PurgeCounts, 2)
	for range 2 {
		wg.Go(func() {
			c, e := store.PurgeChannel(f.channel)
			require.NoError(t, e)
			results <- c
		})
	}
	wg.Wait()
	close(results)
	total := PurgeCounts{}
	for c := range results {
		total.Events += c.Events
		total.Series += c.Series
	}
	require.Equal(t, PurgeCounts{Events: 1, Series: 1}, total)
	for table, n := range count(f.channel) {
		require.Zero(t, n, "purge should empty %s", table)
	}
	require.Equal(t, before, count(other))

	ids, err := store.ChannelIDsAfter("", 10)
	require.NoError(t, err)
	require.Equal(t, []string{other}, ids)
	_, err = store.PurgeChannel("bad")
	require.ErrorIs(t, err, ErrInvalidID)
}
