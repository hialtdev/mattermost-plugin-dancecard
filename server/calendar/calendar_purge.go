package calendar

import (
	"net/http"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

type CalendarPurgeHost interface {
	PurgeHost
	GetUser(string) (*model.User, *model.AppError)
	GetTeam(string) (*model.Team, *model.AppError)
}
type CalendarPurgeStore interface {
	PurgeStore
	CalendarOwnersAfter(kind, after string, limit int) ([]string, error)
	PurgeCalendar(CalendarRef) (PurgeCounts, error)
}
type CalendarPurge struct {
	host  CalendarPurgeHost
	store CalendarPurgeStore
	now   func() time.Time
}

func NewCalendarPurge(host CalendarPurgeHost, store CalendarPurgeStore) *CalendarPurge {
	return &CalendarPurge{host: host, store: store, now: time.Now}
}

// One cluster job and one time budget cover channel, personal and team owners.
// Kind-qualified marks/cursors never reinterpret a legacy channel missing mark.
func (p *CalendarPurge) Run() error {
	deadline := p.now().Add(purgeBudget)
	channels := NewChannelPurge(p.host, p.store)
	channels.now = p.now
	channels.deadline = deadline
	if err := channels.Run(); err != nil {
		return err
	}
	for _, kind := range []string{CalendarPersonal, CalendarTeam} {
		if err := p.runKind(kind, deadline); err != nil {
			return failure("calendar cleanup failed", err)
		}
	}
	return nil
}

func (p *CalendarPurge) runKind(kind string, deadline time.Time) error {
	cursorKey := "purge_calendar_cursor_" + kind
	raw, e := p.host.KVGet(cursorKey)
	if e != nil {
		return e
	}
	cursor := ""
	if model.IsValidId(string(raw)) {
		cursor = string(raw)
	}
	save := func() error {
		if cursor == "" {
			if e := p.host.KVDelete(cursorKey); e != nil {
				return e
			}
		} else if e := p.host.KVSet(cursorKey, []byte(cursor)); e != nil {
			return e
		}
		return nil
	}
	for p.now().Before(deadline) {
		ids, err := p.store.CalendarOwnersAfter(kind, cursor, purgeBatch)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			cursor = ""
			return save()
		}
		for _, id := range ids {
			if !p.now().Before(deadline) {
				return save()
			}
			ref := CalendarRef{kind: kind, owner: id}
			if _, err = ParseCalendarID(ref.ID()); err != nil {
				return err
			}
			if err = p.check(ref); err != nil {
				_ = save()
				return err
			}
			cursor = id
		}
		if err = save(); err != nil {
			return err
		}
	}
	return save()
}

func (p *CalendarPurge) check(ref CalendarRef) error {
	key := "purge_calendar_missing_" + ref.ID()
	found := false
	var appErr *model.AppError
	switch ref.kind {
	case CalendarPersonal:
		var owner *model.User
		owner, appErr = p.host.GetUser(ref.owner)
		found = owner != nil
	case CalendarTeam:
		var owner *model.Team
		owner, appErr = p.host.GetTeam(ref.owner)
		found = owner != nil
	}
	// Both SDK lookups return soft-deleted owners on supported servers. Only
	// their permanent-missing 404 starts/advances grace; DeleteAt is never proof.
	if appErr == nil && found {
		if e := p.host.KVDelete(key); e != nil {
			return e
		}
		return nil
	}
	if found || appErr == nil || appErr.StatusCode != http.StatusNotFound {
		return nil
	}
	raw, e := p.host.KVGet(key)
	if e != nil {
		return e
	}
	now := p.now().UTC()
	first, err := time.Parse(time.RFC3339, string(raw))
	if err != nil {
		if e = p.host.KVSet(key, []byte(now.Format(time.RFC3339))); e != nil {
			return e
		}
		return nil
	}
	if now.Sub(first) < purgeGrace {
		return nil
	}
	rec := plugin.MakeAuditRecordWithContext("purgeCalendarOwner", model.AuditStatusFail, &plugin.Context{}, "", "calendar_purge")
	defer p.host.LogAuditRec(rec)
	model.AddEventParameterToAuditRec(rec, "calendar_id", ref.ID())
	counts, err := p.store.PurgeCalendar(ref)
	if err != nil {
		return err
	}
	model.AddEventParameterToAuditRec(rec, "events", counts.Events)
	model.AddEventParameterToAuditRec(rec, "series", counts.Series)
	rec.Success()
	if e = p.host.KVDelete(key); e != nil {
		return e
	}
	return nil
}
