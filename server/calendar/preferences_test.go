package calendar

import (
	"slices"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

func TestSQLCalendarPreferences(t *testing.T) {
	f, s, id, _ := scopedFixture(t, CalendarTeam)
	ref, err := ParseCalendarID(id)
	require.NoError(t, err)
	team := ref.owner
	f.host.channels[f.channel].TeamId = team
	defaults, err := f.service.CalendarPreferences(nil, "/preferences", f.creator, team)
	require.NoError(t, err)
	require.Zero(t, defaults.Revision)
	require.Len(t, defaults.Selections, 2)
	var count int
	require.NoError(t, s.db.QueryRow("SELECT count(*) FROM dancecard_calendars").Scan(&count))
	require.Zero(t, count)
	choices := append(slices.Clone(defaults.Selections), CalendarSelection{CalendarID: "c:" + f.channel, Enabled: false, Color: "red"})
	saved, err := f.service.PutCalendarPreferences(nil, "/preferences", f.creator, team, 0, choices)
	require.NoError(t, err)
	require.EqualValues(t, 1, saved.Revision)
	require.False(t, saved.Selections[2].Enabled)
	read, err := f.service.CalendarPreferences(nil, "/preferences", f.creator, team)
	require.NoError(t, err)
	require.Equal(t, saved, read)
	_, err = f.service.PutCalendarPreferences(nil, "/preferences", f.creator, team, 0, choices)
	require.ErrorIs(t, err, ErrConflict)
	choices[0].Color = "red"
	_, err = f.service.PutCalendarPreferences(nil, "/preferences", f.creator, team, 1, choices)
	require.Error(t, err)
	choices[0].Color = "indigo"
	choices[2].Color = "not-a-color"
	_, err = f.service.PutCalendarPreferences(nil, "/preferences", f.creator, team, 1, choices)
	require.Error(t, err)
	choices[2].Color = ""
	_, err = f.service.PutCalendarPreferences(nil, "/preferences", f.creator, team, -1, choices)
	require.Error(t, err)
	_, err = f.service.PutCalendarPreferences(nil, "/preferences", f.creator, team, 1, make([]CalendarSelection, 13))
	require.Error(t, err)
	// Disabled selections count toward the 10-channel limit.
	tooMany := []CalendarSelection{}
	for range 11 {
		channel := model.NewId()
		f.host.channels[channel] = &model.Channel{Id: channel, TeamId: team}
		f.host.grant(f.creator, channel, model.PermissionReadChannel)
		tooMany = append(tooMany, CalendarSelection{CalendarID: "c:" + channel})
	}
	_, err = f.service.PutCalendarPreferences(nil, "/preferences", f.creator, team, 1, tooMany)
	require.Error(t, err)
	// Membership loss filters GET without rewriting the saved choices/revision.
	delete(f.host.granted, f.creator+"/"+f.channel+"/"+model.PermissionReadChannel.Id)
	read, err = f.service.CalendarPreferences(nil, "/preferences", f.creator, team)
	require.NoError(t, err)
	require.Len(t, read.Selections, 2)
	require.EqualValues(t, 1, read.Revision)
	rev, stored, err := s.GetCalendarPreferences(f.creator, team)
	require.NoError(t, err)
	require.EqualValues(t, 1, rev)
	require.Len(t, stored, 3)
	other, err := f.service.CalendarPreferences(nil, "/preferences", f.member, team)
	require.NoError(t, err)
	require.Zero(t, other.Revision)
	noTeam, err := f.service.CalendarPreferences(nil, "/preferences", f.creator, "")
	require.NoError(t, err)
	require.Len(t, noTeam.Selections, 1)
	_, err = f.service.PutCalendarPreferences(nil, "/preferences", f.creator, "", 0, noTeam.Selections)
	require.NoError(t, err)
	f.host.teamMembers[team+"/"+f.creator].DeleteAt = 1
	_, err = f.service.CalendarPreferences(nil, "/preferences", f.creator, team)
	require.ErrorIs(t, err, ErrNotFound)
}
