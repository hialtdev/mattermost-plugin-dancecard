package calendar

import (
	"fmt"
	"slices"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

func attendeeFixture(t *testing.T, kind model.ChannelType) (*serviceFixture, *SQLStore) {
	f, store := newSeriesFixture(t, kind)
	for _, id := range []string{f.creator, f.member, f.manager} {
		f.host.users[id] = &model.User{Id: id}
	}
	return f, store
}

func attendeeCode(t *testing.T, err error, code string) {
	t.Helper()
	var v *ValidationError
	require.ErrorAs(t, err, &v)
	require.Equal(t, code, v.Code)
}

func attendeeList(t *testing.T, f *serviceFixture, target AttendeeTarget) AttendeeList {
	t.Helper()
	out, err := f.service.ListAttendees(nil, "/attendees", f.member, target)
	require.NoError(t, err)
	return out
}

func respond(t *testing.T, f *serviceFixture, actor string, target AttendeeTarget, answer string) {
	t.Helper()
	_, err := f.service.Respond(nil, "/response", actor, target, answer)
	require.NoError(t, err)
}

func TestAttendeeSinglePermissionsMembershipAndAudit(t *testing.T) {
	f, store := attendeeFixture(t, model.ChannelTypePrivate)
	e, err := f.service.CreateEvent(nil, "/e", f.creator, f.channel, allDay("2026-12-01", "2026-12-02"))
	require.NoError(t, err)
	target := AttendeeTarget{EventID: e.ID}
	_, err = f.service.ListAttendees(nil, "/a", f.outside, target)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = f.service.Respond(nil, "/r", f.outside, target, "yes")
	require.ErrorIs(t, err, ErrNotFound)
	_, err = f.service.Invite(nil, "/i", f.member, target, InvitationRequest{UserIDs: []string{f.creator}}, false)
	require.ErrorIs(t, err, ErrForbidden)
	_, err = f.service.Invite(nil, "/i", f.creator, target, InvitationRequest{UserIDs: []string{f.outside}}, false)
	attendeeCode(t, err, CodeInviteeInvalid)
	// Invitation is optional; no create-post permission is needed to answer.
	f.host.granted[f.member+"/"+f.channel+"/"+model.PermissionCreatePost.Id] = false
	respond(t, f, f.member, target, "yes")
	after, revision, err := store.Get(e.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, revision)
	require.Equal(t, e.UpdatedAt, after.UpdatedAt)
	list := attendeeList(t, f, target)
	require.Empty(t, list.Invited)
	require.Equal(t, 2, list.Counts.Yes)
	_, err = f.service.Invite(nil, "/i", f.manager, target, InvitationRequest{UserIDs: []string{f.member}}, false)
	require.NoError(t, err)
	list = attendeeList(t, f, target)
	require.Equal(t, []string{f.member}, list.Invited)
	respond(t, f, f.member, target, "maybe")
	require.Equal(t, 1, attendeeList(t, f, target).Counts.Maybe)
	// Both kinds of row survive a departure or deactivation and reappear.
	f.host.granted[f.member+"/"+f.channel+"/"+model.PermissionReadChannel.Id] = false
	list, err = f.service.ListAttendees(nil, "/a", f.creator, target)
	require.NoError(t, err)
	require.Empty(t, list.Invited)
	require.Equal(t, []AttendeeResponse{{UserID: f.creator, Response: "yes", Source: "event"}}, list.Responses)
	f.host.grant(f.member, f.channel, model.PermissionReadChannel)
	f.host.users[f.member].DeleteAt = 1
	list, err = f.service.ListAttendees(nil, "/a", f.creator, target)
	require.NoError(t, err)
	require.Empty(t, list.Invited)
	require.Equal(t, AttendeeCounts{Yes: 1}, list.Counts)
	f.host.users[f.member].DeleteAt = 0
	require.Equal(t, 1, attendeeList(t, f, target).Counts.Maybe)
	f.host.channels[f.channel].DeleteAt = 1
	_, err = f.service.Respond(nil, "/r", f.member, target, "")
	require.ErrorIs(t, err, ErrForbidden)
	_, err = f.service.Invite(nil, "/i", f.creator, target, InvitationRequest{UserIDs: []string{f.member}}, true)
	require.ErrorIs(t, err, ErrForbidden)
	f.host.channels[f.channel].DeleteAt = 0
	respond(t, f, f.member, target, "")
	require.Equal(t, []AttendeeResponse{{UserID: f.creator, Response: "yes", Source: "event"}}, attendeeList(t, f, target).Responses)
	// Uninviting does not erase a response (any reader may respond).
	respond(t, f, f.member, target, "no")
	_, err = f.service.Invite(nil, "/i", f.creator, target, InvitationRequest{UserIDs: []string{f.member}}, true)
	require.NoError(t, err)
	list = attendeeList(t, f, target)
	require.Empty(t, list.Invited)
	require.Equal(t, 1, list.Counts.No)
	for _, rec := range f.host.audits {
		for _, v := range rec.EventData.Parameters {
			require.True(t, model.IsValidId(v.(string)), "audit values must be IDs")
		}
	}
	for _, p := range f.host.published {
		require.NotContains(t, p.payload, "response")
		require.NotContains(t, p.payload, "user_ids")
	}
	_, r, err := store.Get(e.ID)
	require.NoError(t, err)
	require.NoError(t, store.Delete(e.ID, r, e.CreatorID))
	var n int
	require.NoError(t, store.db.QueryRow("SELECT (SELECT count(*) FROM dancecard_invitations)+(SELECT count(*) FROM dancecard_responses)").Scan(&n))
	require.Zero(t, n)
}

func TestAttendeeImplicitDMAndGM(t *testing.T) {
	for _, kind := range []model.ChannelType{model.ChannelTypeDirect, model.ChannelTypeGroup} {
		t.Run(string(kind), func(t *testing.T) {
			f, _ := attendeeFixture(t, kind)
			e, err := f.service.CreateEvent(nil, "/e", f.creator, f.channel, allDay("2026-12-01", "2026-12-02"))
			require.NoError(t, err)
			target := AttendeeTarget{EventID: e.ID}
			list := attendeeList(t, f, target)
			require.ElementsMatch(t, []string{f.creator, f.member, f.manager}, list.Invited)
			respond(t, f, f.member, target, "yes")
			require.Equal(t, 2, attendeeList(t, f, target).Counts.Yes)
			_, err = f.service.Invite(nil, "/i", f.creator, target, InvitationRequest{UserIDs: []string{f.member}}, true)
			attendeeCode(t, err, CodeInvitationsImplicit)
			_, err = f.service.Invite(nil, "/i", f.manager, target, InvitationRequest{UserIDs: []string{f.member}}, false)
			require.ErrorIs(t, err, ErrForbidden)
		})
	}
}

func TestAttendeeSeriesOverridesAndLifecycle(t *testing.T) {
	f, store := attendeeFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("4"))
	require.NoError(t, err)
	target := AttendeeTarget{SeriesID: series.ID}
	occ := stored(t, store, series.ID)
	one := AttendeeTarget{EventID: occ[dec15].ID}
	respond(t, f, f.member, target, "yes")
	respond(t, f, f.member, one, "no")
	require.Equal(t, AttendeeCounts{Yes: 1, No: 1}, attendeeList(t, f, one).Counts)
	require.Contains(t, attendeeList(t, f, one).Responses, AttendeeResponse{UserID: f.member, Response: "no", Source: "occurrence"})
	respond(t, f, f.member, one, "")
	require.Equal(t, AttendeeCounts{Yes: 2}, attendeeList(t, f, one).Counts)
	respond(t, f, f.member, one, "maybe")
	current, err := store.GetSeries(series.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, current.Revision)
	_, err = f.service.Invite(nil, "/i", f.creator, target, InvitationRequest{UserIDs: []string{f.member}, ExpectedSeriesRevision: new(int64(1))}, false)
	require.NoError(t, err)
	_, err = f.service.Invite(nil, "/i", f.creator, target, InvitationRequest{UserIDs: []string{f.creator}, ExpectedSeriesRevision: new(int64(1))}, false)
	require.ErrorIs(t, err, ErrSeriesConflict)
	_, err = f.service.Invite(nil, "/i", f.creator, one, InvitationRequest{UserIDs: []string{f.member}}, false)
	attendeeCode(t, err, CodeInvalidRequest)
	// Moving retains original ID/answer; cancel hides it; restore brings it back.
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, dec15, 2, OccurrenceChanges{AllDay: new(false), StartTime: "2026-12-28T16:00:00Z", EndTime: "2026-12-28T17:00:00Z", TimeZone: "America/Denver"})
	require.NoError(t, err)
	require.Equal(t, 1, attendeeList(t, f, one).Counts.Maybe)
	_, err = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, dec15, 3)
	require.NoError(t, err)
	_, err = f.service.ListAttendees(nil, "/a", f.member, one)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = f.service.Respond(nil, "/r", f.member, one, "yes")
	require.ErrorIs(t, err, ErrOccurrenceCancelled)
	_, err = f.service.RestoreOccurrence(nil, "/m", f.creator, series.ID, dec15, 4)
	require.NoError(t, err)
	require.Equal(t, 1, attendeeList(t, f, one).Counts.Maybe)
	// Keep a moved override while splitting: mapping uses its original key.
	_, err = f.service.UpdateOccurrence(nil, "/m", f.creator, series.ID, dec15, 5, OccurrenceChanges{AllDay: new(false), StartTime: "2026-12-28T16:00:00Z", EndTime: "2026-12-28T17:00:00Z", TimeZone: "America/Denver"})
	require.NoError(t, err)
	// A following split copies series defaults/invitations and rekeys overrides.
	_, following, err := f.service.UpdateFollowingOccurrences(nil, "/m", f.creator, series.ID, dec15, 6, OccurrenceChanges{Location: new("Split")}, nil, nil)
	require.NoError(t, err)
	require.NotNil(t, following)
	followingTarget := AttendeeTarget{SeriesID: following.ID}
	require.Equal(t, []string{f.member}, attendeeList(t, f, followingTarget).Invited)
	require.Equal(t, 2, attendeeList(t, f, followingTarget).Counts.Yes)
	future := stored(t, store, following.ID)
	require.NotEqual(t, occ[dec15].ID, future[dec15].ID)
	require.Equal(t, 1, attendeeList(t, f, AttendeeTarget{EventID: future[dec15].ID}).Counts.Maybe)
	_, err = f.service.Respond(nil, "/r", f.member, one, "yes")
	require.ErrorIs(t, err, ErrNotFound)
	require.Equal(t, 2, attendeeList(t, f, AttendeeTarget{EventID: occ[dec1].ID}).Counts.Yes)
	// Clearing the default leaves explicit overrides intact.
	respond(t, f, f.member, followingTarget, "")
	require.Equal(t, []AttendeeResponse{{UserID: f.creator, Response: "yes", Source: "series"}}, attendeeList(t, f, followingTarget).Responses)
	require.Equal(t, 1, attendeeList(t, f, AttendeeTarget{EventID: future[dec15].ID}).Counts.Maybe)
	_, err = f.service.MutateSeries(nil, "/m", f.creator, following.ID, Mutation{Action: ActionDelete, Scope: ScopeAll, OccurrenceKey: dec15, ExpectedRevision: 1})
	require.NoError(t, err)
	var n int
	require.NoError(t, store.db.QueryRow("SELECT count(*) FROM dancecard_responses WHERE series_id=$1", following.ID).Scan(&n))
	require.Zero(t, n)
}

func TestAttendeeLimitsValidationAndConcurrentInvites(t *testing.T) {
	f, store := attendeeFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("2"))
	require.NoError(t, err)
	target := AttendeeTarget{SeriesID: series.ID}
	ids := []string{}
	for range 101 {
		id := model.NewId()
		ids = append(ids, id)
		f.host.users[id] = &model.User{Id: id}
		f.host.grant(id, f.channel, model.PermissionReadChannel)
	}
	for _, batch := range [][]string{ids[:50], ids[50:99]} {
		current, e := store.GetSeries(series.ID)
		require.NoError(t, e)
		_, e = f.service.Invite(nil, "/i", f.creator, target, InvitationRequest{UserIDs: batch, ExpectedSeriesRevision: &current.Revision}, false)
		require.NoError(t, e)
	}
	// Both see revision 3: the same channel lock serializes the last slot.
	errs := reminderRace(func() error {
		_, e := f.service.Invite(nil, "/i", f.creator, target, InvitationRequest{UserIDs: ids[99:100], ExpectedSeriesRevision: new(int64(3))}, false)
		return e
	}, func() error {
		_, e := f.service.Invite(nil, "/i", f.creator, target, InvitationRequest{UserIDs: ids[100:], ExpectedSeriesRevision: new(int64(3))}, false)
		return e
	})
	require.Equal(t, 1, len(slices.DeleteFunc(slices.Clone(errs), func(e error) bool { return e != nil })))
	require.True(t, errs[0] == ErrSeriesConflict || errs[1] == ErrSeriesConflict)
	require.Len(t, attendeeList(t, f, target).Invited, 100)
	_, err = f.service.Invite(nil, "/i", f.creator, target, InvitationRequest{UserIDs: []string{f.member}, ExpectedSeriesRevision: new(int64(4))}, false)
	attendeeCode(t, err, CodeInviteeLimit)
	for _, tc := range []struct {
		req  InvitationRequest
		code string
	}{
		{InvitationRequest{}, CodeInviteeLimit},
		{InvitationRequest{UserIDs: ids[:51]}, CodeInviteeLimit},
		{InvitationRequest{UserIDs: []string{"bad"}}, CodeInviteeInvalid},
		{InvitationRequest{UserIDs: []string{f.member, f.member}}, CodeInviteeInvalid},
		{InvitationRequest{UserIDs: []string{f.member}}, CodeRevisionRequired},
	} {
		_, err = f.service.Invite(nil, "/i", f.creator, target, tc.req, false)
		attendeeCode(t, err, tc.code)
	}
	_, err = f.service.Respond(nil, "/r", f.member, target, "secret answer")
	attendeeCode(t, err, CodeResponseInvalid)
	// Removing inactive IDs is permitted and does not erase their responses.
	f.host.users[ids[0]].DeleteAt = 1
	_, err = f.service.Invite(nil, "/i", f.creator, target, InvitationRequest{UserIDs: []string{ids[0]}, ExpectedSeriesRevision: new(int64(4))}, true)
	require.NoError(t, err)
	require.Len(t, attendeeList(t, f, target).Invited, 99)
}

func TestAttendeeSchemaUpgradeRollback(t *testing.T) {
	store, db, _ := sqlFixture(t)
	_, err := db.Exec(dropAllTables)
	require.NoError(t, err)
	require.NoError(t, migrateSQL(db, sqlMigrations[:3]))
	e := sqlEvent(model.NewId(), allDay("2026-12-01", "2026-12-02"))
	broken := sqlMigrations[3]
	broken.statements = append(slices.Clone(broken.statements), "SELECT 1/0")
	require.Error(t, migrateSQL(db, append(slices.Clone(sqlMigrations[:3]), broken)))
	version, _ := schemaVersion(t, db)
	require.Equal(t, 3, version)
	require.NoError(t, MigrateSQL(db))
	version, readable := schemaVersion(t, db)
	require.Equal(t, SQLSchemaVersion, version)
	require.Equal(t, SQLSchemaVersion, readable)
	require.NoError(t, store.Create(e))
	preserved, _, readErr := store.Get(e.ID)
	require.NoError(t, readErr)
	require.Equal(t, e, preserved)
	target := AttendeeTarget{EventID: e.ID}
	_, err = store.ChangeResponse(target, e.CreatorID, "yes", func() error { return nil })
	require.NoError(t, err)
	require.ErrorContains(t, migrateSQL(db, sqlMigrations[:3]), "newer", "schema 5 refuses readers without audience support")
	// A maintenance edit preserves the acknowledged RSVP through reactivation.
	_, err = db.Exec("UPDATE dancecard_events SET data=jsonb_set(data,'{location}',to_jsonb('Rollback room'::text)) WHERE id=$1", e.ID)
	require.NoError(t, err)
	require.NoError(t, MigrateSQL(db))
	list, err := store.ListAttendees(target)
	require.NoError(t, err)
	require.Equal(t, "yes", list.Responses[0].Response)
	got, _, err := store.Get(e.ID)
	require.NoError(t, err)
	require.Equal(t, "Rollback room", got.Location)
}

func TestAttendeeTargetValidation(t *testing.T) {
	f, _ := attendeeFixture(t, model.ChannelTypeOpen)
	for _, target := range []AttendeeTarget{{}, {EventID: "bad"}, {SeriesID: "bad"}, {EventID: model.NewId(), SeriesID: model.NewId()}, {EventID: model.NewId(), OccurrenceID: model.NewId()}} {
		_, err := f.service.ListAttendees(nil, "/a", f.creator, target)
		require.Error(t, err, fmt.Sprint(target))
	}
	// Pagination and deactivation filtering use the SDK's member list.
	for i := range 205 {
		id := fmt.Sprintf("%026d", i)
		f.host.users[id] = &model.User{Id: id}
		f.host.grant(id, f.channel, model.PermissionReadChannel)
	}
	active, err := f.service.activeAttendees(f.channel)
	require.NoError(t, err)
	require.Len(t, active, 208)
}

func TestAttendeeRollbackGuard(t *testing.T) {
	f, store := attendeeFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("3"))
	require.NoError(t, err)
	rows := stored(t, store, series.ID)
	respond(t, f, f.member, AttendeeTarget{EventID: rows[dec15].ID}, "yes")
	_, err = store.db.Exec("DELETE FROM dancecard_occurrences WHERE id=$1", rows[dec15].ID)
	require.ErrorContains(t, err, "requires the attendee-aware plugin")
	// Older whole-series deletion is intentional and still cascades.
	_, err = store.db.Exec("DELETE FROM dancecard_series WHERE id=$1", series.ID)
	require.NoError(t, err)
	var n int
	require.NoError(t, store.db.QueryRow("SELECT count(*) FROM dancecard_responses").Scan(&n))
	require.Zero(t, n)
}

func TestAttendeeFailedSplitRollsBackCopies(t *testing.T) {
	f, store := attendeeFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("3"))
	require.NoError(t, err)
	target := AttendeeTarget{SeriesID: series.ID}
	rows := stored(t, store, series.ID)
	respond(t, f, f.member, target, "yes")
	respond(t, f, f.member, AttendeeTarget{EventID: rows[dec15].ID}, "no")
	_, err = f.service.Invite(nil, "/i", f.creator, target, InvitationRequest{UserIDs: []string{f.member}, ExpectedSeriesRevision: new(int64(1))}, false)
	require.NoError(t, err)
	_, err = store.db.Exec("CREATE FUNCTION fail_attendee_split() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'split rehearsal interruption'; END $$; CREATE TRIGGER fail_split BEFORE DELETE ON dancecard_occurrences FOR EACH ROW EXECUTE FUNCTION fail_attendee_split()")
	require.NoError(t, err)
	_, _, err = f.service.UpdateFollowingOccurrences(nil, "/m", f.creator, series.ID, dec15, 2, OccurrenceChanges{Title: new("New half")}, nil, nil)
	require.ErrorContains(t, err, "split rehearsal interruption")
	require.Equal(t, 1, seriesCount(t, store, f.channel))
	require.Equal(t, 2, attendeeList(t, f, target).Counts.Yes)
	require.Equal(t, 1, attendeeList(t, f, AttendeeTarget{EventID: rows[dec15].ID}).Counts.No)
	var n int
	require.NoError(t, store.db.QueryRow("SELECT count(*) FROM dancecard_invitations").Scan(&n))
	require.Equal(t, 1, n)
	require.NoError(t, store.db.QueryRow("SELECT count(*) FROM dancecard_responses").Scan(&n))
	require.Equal(t, 3, n)
	// Preview is read-only even though it computes a split.
	_, err = store.db.Exec("DROP TRIGGER fail_split ON dancecard_occurrences")
	require.NoError(t, err)
	before := stored(t, store, series.ID)
	_, err = f.service.PreviewSeries(nil, "/p", f.creator, series.ID, Mutation{Action: ActionUpdate, Scope: ScopeFollowing, OccurrenceKey: dec15, ExpectedRevision: 2, Changes: &OccurrenceChanges{Title: new("New half")}})
	require.NoError(t, err)
	require.Equal(t, before, stored(t, store, series.ID))
	require.Equal(t, 1, seriesCount(t, store, f.channel))
}

func TestAttendeeWriteRecheck(t *testing.T) {
	f, store := attendeeFixture(t, model.ChannelTypeOpen)
	e, err := f.service.CreateEvent(nil, "/e", f.creator, f.channel, allDay(dec1, dec8))
	require.NoError(t, err)
	target := AttendeeTarget{EventID: e.ID}
	respond(t, f, f.member, target, "yes")
	_, err = store.ChangeResponse(target, f.member, "no", func() error { return ErrForbidden })
	require.ErrorIs(t, err, ErrForbidden)
	require.Equal(t, 2, attendeeList(t, f, target).Counts.Yes)
	_, err = store.ChangeInvitations(target, []string{f.member}, false, 0, 1, func() (map[string]bool, error) { return nil, ErrForbidden })
	require.ErrorIs(t, err, ErrForbidden)
	require.Empty(t, attendeeList(t, f, target).Invited)
}

func TestAttendeeIdempotence(t *testing.T) {
	f, store := attendeeFixture(t, model.ChannelTypeOpen)
	series, err := f.service.CreateSeries(nil, "/s", f.creator, f.channel, weekly("2"))
	require.NoError(t, err)
	target := AttendeeTarget{SeriesID: series.ID}
	respond(t, f, f.member, target, "yes")
	published := len(f.host.published)
	respond(t, f, f.member, target, "yes")
	require.Len(t, f.host.published, published)
	request := InvitationRequest{UserIDs: []string{f.member}, ExpectedSeriesRevision: new(int64(1))}
	_, err = f.service.Invite(nil, "/i", f.creator, target, request, false)
	require.NoError(t, err)
	request.ExpectedSeriesRevision = new(int64(2))
	published = len(f.host.published)
	_, err = f.service.Invite(nil, "/i", f.creator, target, request, false)
	require.NoError(t, err)
	require.Len(t, f.host.published, published)
	current, err := store.GetSeries(series.ID)
	require.NoError(t, err)
	require.EqualValues(t, 2, current.Revision)
}
