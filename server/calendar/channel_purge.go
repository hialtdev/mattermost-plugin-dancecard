package calendar

import (
	"net/http"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

const (
	purgeMissingPrefix = "purge_missing_"
	purgeCursorKey     = "purge_cursor"
	purgeBatch         = 200
	// purgeGrace is how long a channel must stay missing before its data is
	// removed (D-36): a single wrong "not found" can't purge anything.
	purgeGrace = 24 * time.Hour
	// purgeBudget bounds one daily run; a larger backlog continues from the
	// saved cursor the next day (R-PURGE-5).
	purgeBudget = 5 * time.Minute
)

// PurgeHost is the part of the plugin API the cleanup job uses. Missing marks
// and the cursor live in the plugin KV store, so no schema change is needed.
type PurgeHost interface {
	GetChannel(channelID string) (*model.Channel, *model.AppError)
	LogAuditRec(rec *model.AuditRecord)
	KVGet(key string) ([]byte, *model.AppError)
	KVSet(key string, value []byte) *model.AppError
	KVDelete(key string) *model.AppError
}

// PurgeStore is the part of the store the cleanup job uses.
type PurgeStore interface {
	ChannelIDsAfter(after string, limit int) ([]string, error)
	PurgeChannel(channelID string) (PurgeCounts, error)
}

// ChannelPurge removes calendar data for permanently deleted channels
// (R-PURGE-1–5). Mattermost has no plugin hook for permanent deletion, so it
// runs once a day from a cluster job and asks the server about each channel.
type ChannelPurge struct {
	deadline time.Time
	host     PurgeHost
	store    PurgeStore
	now      func() time.Time
}

func NewChannelPurge(host PurgeHost, store PurgeStore) *ChannelPurge {
	return &ChannelPurge{host: host, store: store, now: time.Now}
}

// Run checks channels in batches from the saved cursor until it has checked
// them all or spent its time budget.
func (p *ChannelPurge) Run() error {
	if err := p.run(); err != nil {
		return failure("channel cleanup failed", err)
	}
	return nil
}

func (p *ChannelPurge) run() error {
	deadline := p.deadline
	if deadline.IsZero() {
		deadline = p.now().Add(purgeBudget)
	}
	cursor := ""
	if raw, appErr := p.host.KVGet(purgeCursorKey); appErr != nil {
		return appErr
	} else if model.IsValidId(string(raw)) {
		cursor = string(raw)
	}
	for {
		ids, err := p.store.ChannelIDsAfter(cursor, purgeBatch)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			// A full pass is done; the next run starts over.
			return p.saveCursor("")
		}
		for _, id := range ids {
			if !p.now().Before(deadline) {
				return p.saveCursor(cursor)
			}
			if err = p.check(id); err != nil {
				_ = p.saveCursor(cursor)
				return err
			}
			cursor = id
		}
		if err = p.saveCursor(cursor); err != nil {
			return err
		}
	}
}

func (p *ChannelPurge) saveCursor(cursor string) error {
	if cursor == "" {
		if appErr := p.host.KVDelete(purgeCursorKey); appErr != nil {
			return appErr
		}
		return nil
	}
	if appErr := p.host.KVSet(purgeCursorKey, []byte(cursor)); appErr != nil {
		return appErr
	}
	return nil
}

// check purges a channel on the first check at least purgeGrace after the
// server first answered "not found" for it (R-PURGE-2/3). Archived channels
// are found, so they keep their data; any other error leaves the mark alone.
func (p *ChannelPurge) check(channelID string) error {
	key := purgeMissingPrefix + channelID
	channel, appErr := p.host.GetChannel(channelID)
	if appErr == nil && channel != nil {
		if appErr = p.host.KVDelete(key); appErr != nil {
			return appErr
		}
		return nil
	}
	if appErr == nil || appErr.StatusCode != http.StatusNotFound {
		return nil
	}
	raw, appErr := p.host.KVGet(key)
	if appErr != nil {
		return appErr
	}
	now := p.now().UTC()
	missingSince, parseErr := time.Parse(time.RFC3339, string(raw))
	if raw == nil || parseErr != nil {
		if appErr = p.host.KVSet(key, []byte(now.Format(time.RFC3339))); appErr != nil {
			return appErr
		}
		return nil
	}
	if now.Sub(missingSince) < purgeGrace {
		return nil
	}
	rec := plugin.MakeAuditRecordWithContext("purgeCalendarChannel", model.AuditStatusFail, &plugin.Context{}, "", "channel_purge")
	defer p.host.LogAuditRec(rec)
	model.AddEventParameterToAuditRec(rec, "channel_id", channelID)
	counts, err := p.store.PurgeChannel(channelID)
	if err != nil {
		return err
	}
	model.AddEventParameterToAuditRec(rec, "events", counts.Events)
	model.AddEventParameterToAuditRec(rec, "series", counts.Series)
	rec.Success()
	if appErr = p.host.KVDelete(key); appErr != nil {
		return appErr
	}
	return nil
}
