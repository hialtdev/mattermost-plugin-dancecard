package calendar

// A service-level fake, independent of storage protocols. Actual store behavior
// (transactions, locking and overlap queries) is tested against PostgreSQL.
import (
	"sync"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

type memoryRecord struct {
	event    Event
	revision int64
}
type memoryStore struct {
	AttendeeStore // attendees are exercised against PostgreSQL
	ReminderStore // reminders are tested against PostgreSQL
	SeriesStore   // series are tested against PostgreSQL
	sync.Mutex
	records   map[string]memoryRecord
	createErr error
}

func (s *memoryStore) Get(id string) (Event, int64, error) {
	s.Lock()
	defer s.Unlock()
	r, ok := s.records[id]
	if !ok {
		return Event{}, 0, ErrNotFound
	}
	return r.event, r.revision, nil
}

func (s *memoryStore) Create(e Event) error {
	s.Lock()
	defer s.Unlock()
	if s.createErr != nil {
		return s.createErr
	}
	s.records[e.ID] = memoryRecord{e, 1}
	return nil
}

func (s *memoryStore) Update(e Event, r int64, actorID string) (int64, error) {
	s.Lock()
	defer s.Unlock()
	old, ok := s.records[e.ID]
	if !ok {
		return 0, ErrNotFound
	}
	if r != old.revision {
		return 0, ErrConflict
	}
	s.records[e.ID] = memoryRecord{e, r + 1}
	return r + 1, nil
}

func (s *memoryStore) Delete(id string, r int64, actorID string) error {
	s.Lock()
	defer s.Unlock()
	old, ok := s.records[id]
	if !ok {
		return ErrNotFound
	}
	if r != old.revision {
		return ErrConflict
	}
	delete(s.records, id)
	return nil
}

func (s *memoryStore) List(channel string, r Range) ([]Event, error) {
	s.Lock()
	defer s.Unlock()
	out := []Event{}
	for _, record := range s.records {
		if record.event.ChannelID == channel && r.Overlaps(record.event.EventFields) {
			out = append(out, record.event)
		}
	}
	return out, nil
}

type testClock struct{ now time.Time }

func (c *testClock) Now() time.Time          { return c.now }
func (c *testClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

type storeFixture struct {
	store   *memoryStore
	clock   *testClock
	channel string
}

func newStoreFixture() *storeFixture {
	return &storeFixture{store: &memoryStore{records: map[string]memoryRecord{}}, clock: &testClock{now: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)}, channel: model.NewId()}
}

type updateHookStore struct {
	Store
	before func()
}

func (s *updateHookStore) Update(e Event, r int64, actorID string) (int64, error) {
	s.before()
	return s.Store.Update(e, r, actorID)
}
