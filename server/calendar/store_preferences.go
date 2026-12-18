package calendar

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

func (s *SQLStore) GetCalendarPreferences(user, team string) (int64, []CalendarSelection, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var raw []byte
	var revision int64
	err := s.db.QueryRowContext(ctx, "SELECT revision,data FROM dancecard_calendar_preferences WHERE user_id=$1 AND team_id=$2", user, team).Scan(&revision, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	var data struct {
		Selections []CalendarSelection `json:"selections"`
	}
	if err = json.Unmarshal(raw, &data); err != nil {
		return 0, nil, err
	}
	return revision, data.Selections, nil
}

func (s *SQLStore) PutCalendarPreferences(user, team string, expected int64, selection []CalendarSelection, check func() error) (int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := s.begin(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(1128350800,hashtext($1))", user+"/"+team); err != nil {
		return 0, err
	}
	if err = check(); err != nil {
		return 0, err
	}
	var current int64
	err = tx.QueryRowContext(ctx, "SELECT revision FROM dancecard_calendar_preferences WHERE user_id=$1 AND team_id=$2 FOR UPDATE", user, team).Scan(&current)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if current != expected {
		return 0, ErrConflict
	}
	if selection == nil {
		selection = []CalendarSelection{}
	}
	raw, err := json.Marshal(struct {
		Selections []CalendarSelection `json:"selections"`
	}{selection})
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO dancecard_calendar_preferences(user_id,team_id,revision,data) VALUES($1,$2,1,$3) ON CONFLICT(user_id,team_id) DO UPDATE SET revision=dancecard_calendar_preferences.revision+1,data=EXCLUDED.data", user, team, string(raw))
	if err != nil {
		return 0, err
	}
	return current + 1, tx.Commit()
}
