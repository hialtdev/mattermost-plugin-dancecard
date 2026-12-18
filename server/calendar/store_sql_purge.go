package calendar

import (
	"context"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// PurgeCounts reports what PurgeChannel removed, for the audit record.
type PurgeCounts struct {
	Events int
	Series int
}

// ChannelIDsAfter lists channels that hold calendar data, in ID order after
// the cursor, so the cleanup job can work through them in batches.
func (s *SQLStore) ChannelIDsAfter(after string, limit int) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM (SELECT id FROM dancecard_channels UNION SELECT substr(choice->>'calendar_id',3) FROM dancecard_calendar_preferences p CROSS JOIN LATERAL jsonb_array_elements(p.data->'selections') choice WHERE left(choice->>'calendar_id',2)='c:') refs WHERE id>$1 ORDER BY id LIMIT $2", after, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// PurgeChannel removes everything Dancecard stored for a permanently deleted
// channel in one transaction (R-PURGE-4). It locks the channel row first, so
// it serializes with calendar writers and with another node purging the same
// channel; the second purge finds no row and removes nothing.
func (s *SQLStore) PurgeChannel(channelID string) (PurgeCounts, error) {
	if !model.IsValidId(channelID) {
		return PurgeCounts{}, ErrInvalidID
	}
	ref, err := ParseCalendarID("c:" + channelID)
	if err != nil {
		return PurgeCounts{}, err
	}
	return s.PurgeCalendar(ref)
}
