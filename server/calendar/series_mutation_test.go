package calendar

import (
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/require"
)

func TestMutationValidate(t *testing.T) {
	changes := &OccurrenceChanges{Title: new("x")}
	schedule := &Schedule{}
	rule := new("FREQ=DAILY;COUNT=2")
	for name, tc := range map[string]struct {
		m    Mutation
		code string
	}{
		"unknown action":       {Mutation{Action: "move", Scope: ScopeThis}, CodeInvalidRequest},
		"unknown scope":        {Mutation{Action: ActionDelete, Scope: "some"}, CodeScopeInvalid},
		"restore following":    {Mutation{Action: ActionRestore, Scope: ScopeFollowing}, CodeScopeInvalid},
		"restore all":          {Mutation{Action: ActionRestore, Scope: ScopeAll}, CodeScopeInvalid},
		"delete with changes":  {Mutation{Action: ActionDelete, Scope: ScopeAll, Changes: changes}, CodeInvalidRequest},
		"restore with rrule":   {Mutation{Action: ActionRestore, Scope: ScopeThis, RRule: rule}, CodeInvalidRequest},
		"this with schedule":   {Mutation{Action: ActionUpdate, Scope: ScopeThis, Changes: changes, Schedule: schedule}, CodeScopeInvalid},
		"this without changes": {Mutation{Action: ActionUpdate, Scope: ScopeThis}, CodeInvalidRequest},
	} {
		var v *ValidationError
		require.ErrorAs(t, tc.m.validate(), &v, name)
		require.Equal(t, tc.code, v.Code, name)
	}
	for _, m := range []Mutation{
		{Action: ActionUpdate, Scope: ScopeThis, Changes: changes},
		{Action: ActionUpdate, Scope: ScopeAll, RRule: rule},
		{Action: ActionUpdate, Scope: ScopeFollowing, Schedule: schedule},
		{Action: ActionDelete, Scope: ScopeThis},
		{Action: ActionDelete, Scope: ScopeFollowing},
		{Action: ActionRestore, Scope: ScopeThis},
	} {
		require.NoError(t, m.validate())
	}
}

// TestMutateSeriesDispatch runs every allowed action and scope through the
// mutation entry point and checks each acknowledgement.
func TestMutateSeriesDispatch(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series := splitFixture(t, f, "FREQ=WEEKLY;BYDAY=TU;COUNT=6")
	mutate := func(m Mutation) MutationResult {
		t.Helper()
		result, err := f.service.MutateSeries(nil, "/m", f.creator, series.ID, m)
		require.NoError(t, err)
		require.Equal(t, series.ID, result.SeriesID)
		return result
	}
	r := mutate(Mutation{Action: ActionUpdate, Scope: ScopeThis, OccurrenceKey: dec15, ExpectedRevision: 5, Changes: &OccurrenceChanges{Location: new("Room 3")}})
	require.EqualValues(t, 6, r.SeriesRevision)
	require.Empty(t, r.FollowingSeriesID)
	r = mutate(Mutation{Action: ActionDelete, Scope: ScopeThis, OccurrenceKey: dec15, ExpectedRevision: 6})
	require.EqualValues(t, 7, r.SeriesRevision)
	r = mutate(Mutation{Action: ActionRestore, Scope: ScopeThis, OccurrenceKey: dec15, ExpectedRevision: 7})
	require.EqualValues(t, 8, r.SeriesRevision)
	r = mutate(Mutation{Action: ActionUpdate, Scope: ScopeAll, OccurrenceKey: dec1, ExpectedRevision: 8, Changes: &OccurrenceChanges{Title: new("Sync")}})
	require.EqualValues(t, 9, r.SeriesRevision)
	r = mutate(Mutation{Action: ActionUpdate, Scope: ScopeFollowing, OccurrenceKey: dec29, ExpectedRevision: 9, Changes: &OccurrenceChanges{Title: new("Later")}})
	require.EqualValues(t, 10, r.SeriesRevision)
	require.True(t, model.IsValidId(r.FollowingSeriesID))
	require.EqualValues(t, 1, r.FollowingSeriesRevision)
	r = mutate(Mutation{Action: ActionDelete, Scope: ScopeFollowing, OccurrenceKey: dec22, ExpectedRevision: 10})
	require.EqualValues(t, 11, r.SeriesRevision)
	require.Len(t, stored(t, store, series.ID), 3)
	r = mutate(Mutation{Action: ActionDelete, Scope: ScopeAll, OccurrenceKey: dec1, ExpectedRevision: 11})
	require.EqualValues(t, 12, r.SeriesRevision, "the final revision")
	_, err := f.service.GetSeries(nil, "/series", f.creator, series.ID)
	require.ErrorIs(t, err, ErrNotFound)

	_, err = f.service.MutateSeries(nil, "/m", f.creator, series.ID, Mutation{Action: "move", Scope: ScopeThis})
	var v *ValidationError
	require.ErrorAs(t, err, &v)
	require.Equal(t, CodeInvalidRequest, v.Code)
}

func TestPreviewSeries(t *testing.T) {
	f, store := newSeriesFixture(t, model.ChannelTypeOpen)
	series := splitFixture(t, f, "FREQ=WEEKLY;BYDAY=TU;COUNT=6")
	before := stored(t, store, series.ID)
	audits, published := len(f.host.audits), len(f.host.published)
	preview := func(actor string, m Mutation) (SeriesPreview, error) {
		return f.service.PreviewSeries(nil, "/p", actor, series.ID, m)
	}
	check := func(m Mutation, affected, exceptions int, canApply bool, blocking ...string) SeriesPreview {
		t.Helper()
		p, err := preview(f.creator, m)
		require.NoError(t, err)
		require.EqualValues(t, 5, p.SeriesRevision)
		require.Equal(t, affected, p.AffectedOccurrences)
		require.Equal(t, exceptions, p.AffectedExceptions)
		require.Equal(t, canApply, p.CanApply)
		if blocking == nil {
			blocking = []string{}
		}
		require.Equal(t, blocking, p.BlockingCodes)
		return p
	}
	check(Mutation{Action: ActionUpdate, Scope: ScopeThis, OccurrenceKey: dec22, ExpectedRevision: 5, Changes: &OccurrenceChanges{Title: new("x")}}, 1, 0, true)
	check(Mutation{Action: ActionUpdate, Scope: ScopeThis, OccurrenceKey: dec8, ExpectedRevision: 5, Changes: &OccurrenceChanges{Title: new("x")}}, 1, 1, false, CodeOccurrenceCancelled)
	check(Mutation{Action: ActionRestore, Scope: ScopeThis, OccurrenceKey: dec1, ExpectedRevision: 5}, 1, 1, true)
	check(Mutation{Action: ActionDelete, Scope: ScopeThis, OccurrenceKey: dec22, ExpectedRevision: 5}, 1, 0, true)
	check(Mutation{Action: ActionUpdate, Scope: ScopeAll, OccurrenceKey: dec22, ExpectedRevision: 5, Changes: &OccurrenceChanges{Title: new("x")}}, 6, 4, true)
	check(Mutation{Action: ActionUpdate, Scope: ScopeFollowing, OccurrenceKey: dec22, ExpectedRevision: 5, Changes: &OccurrenceChanges{Title: new("x")}}, 3, 2, true)
	check(Mutation{Action: ActionDelete, Scope: ScopeFollowing, OccurrenceKey: dec22, ExpectedRevision: 5}, 3, 2, true)
	check(Mutation{Action: ActionDelete, Scope: ScopeFollowing, OccurrenceKey: dec1, ExpectedRevision: 5}, 6, 4, true)
	check(Mutation{Action: ActionDelete, Scope: ScopeAll, OccurrenceKey: dec22, ExpectedRevision: 5}, 6, 4, true)
	p := check(Mutation{Action: ActionUpdate, Scope: ScopeAll, OccurrenceKey: dec1, ExpectedRevision: 5, RRule: new("FREQ=WEEKLY;BYDAY=TU;COUNT=2")}, 6, 4, false, CodeExceptionsOrphaned)
	require.Equal(t, []string{dec29, jan5}, p.OrphanedExceptionKeys)

	// Nothing was written, audited or announced.
	require.Equal(t, before, stored(t, store, series.ID))
	require.Equal(t, 1, seriesCount(t, store, f.channel))
	require.Len(t, f.host.audits, audits)
	require.Len(t, f.host.published, published)

	// Capacity blocks, but the revision and access checks still fail.
	for range MaxEventsPerMonth - 4 {
		require.NoError(t, store.Create(sqlEvent(f.channel, allDay("2026-12-02", "2026-12-03"))))
	}
	check(Mutation{Action: ActionUpdate, Scope: ScopeAll, OccurrenceKey: dec1, ExpectedRevision: 5, RRule: new("FREQ=DAILY;COUNT=36")}, 6, 4, false, CodeMonthFull)
	check(Mutation{Action: ActionRestore, Scope: ScopeThis, OccurrenceKey: dec8, ExpectedRevision: 5}, 1, 1, false, CodeMonthFull)
	_, err := preview(f.creator, Mutation{Action: ActionDelete, Scope: ScopeThis, OccurrenceKey: dec22, ExpectedRevision: 4})
	require.ErrorIs(t, err, ErrSeriesConflict)
	_, err = preview(f.member, Mutation{Action: ActionDelete, Scope: ScopeThis, OccurrenceKey: dec22, ExpectedRevision: 5})
	require.ErrorIs(t, err, ErrForbidden)
	_, err = preview(f.outside, Mutation{Action: ActionDelete, Scope: ScopeThis, OccurrenceKey: dec22, ExpectedRevision: 5})
	require.ErrorIs(t, err, ErrNotFound)
	_, err = preview(f.creator, Mutation{Action: ActionUpdate, Scope: ScopeAll, OccurrenceKey: dec1, ExpectedRevision: 5, RRule: new("FREQ=YEARLY;COUNT=2")})
	var v *ValidationError
	require.ErrorAs(t, err, &v, "malformed input is still an error, not a blocking code")
	require.Equal(t, before, stored(t, store, series.ID))
}

func TestListExceptions(t *testing.T) {
	f, _ := newSeriesFixture(t, model.ChannelTypeOpen)
	series := splitFixture(t, f, "FREQ=WEEKLY;BYDAY=TU;COUNT=6")
	list := func(actor, limit, cursor string) (ExceptionsPage, error) {
		return f.service.ListExceptions(nil, "/e", actor, series.ID, limit, cursor)
	}
	page, err := list(f.member, "", "")
	require.NoError(t, err)
	require.EqualValues(t, 5, page.SeriesRevision)
	require.Nil(t, page.NextCursor)
	require.Len(t, page.Exceptions, 4)
	require.Equal(t, dec1, page.Exceptions[0].OccurrenceKey)
	require.Equal(t, KindOverride, page.Exceptions[0].Kind)
	require.Equal(t, "Room 2", *page.Exceptions[0].Changes.Location)
	require.Equal(t, KindCancelled, page.Exceptions[1].Kind)
	require.Nil(t, page.Exceptions[1].Changes)

	// Paging in key order, two at a time.
	first, err := list(f.member, "2", "")
	require.NoError(t, err)
	require.Len(t, first.Exceptions, 2)
	require.NotNil(t, first.NextCursor)
	second, err := list(f.member, "2", *first.NextCursor)
	require.NoError(t, err)
	require.Equal(t, page.Exceptions[2:], second.Exceptions)
	require.Nil(t, second.NextCursor)

	// A change between pages is a conflict, not a silently skipped page.
	_, err = f.service.CancelOccurrence(nil, "/m", f.creator, series.ID, dec15, 5)
	require.NoError(t, err)
	_, err = list(f.member, "2", *first.NextCursor)
	require.ErrorIs(t, err, ErrSeriesConflict)

	code := func(err error) string {
		var v *ValidationError
		require.ErrorAs(t, err, &v)
		return v.Code
	}
	for _, limit := range []string{"0", "101", "x", "-1"} {
		_, err = list(f.member, limit, "")
		require.Equal(t, CodeInvalidRequest, code(err), limit)
	}
	other, _ := json.Marshal(exceptionsCursor{SeriesID: model.NewId(), Revision: 6, AfterKey: dec1})
	for _, cursor := range []string{"!!", base64.RawURLEncoding.EncodeToString([]byte("{")), base64.RawURLEncoding.EncodeToString(other)} {
		_, err = list(f.member, "", cursor)
		require.Equal(t, CodeInvalidRequest, code(err), cursor)
	}
	_, err = list(f.outside, "", "")
	require.ErrorIs(t, err, ErrNotFound)
	_, err = f.service.ListExceptions(nil, "/e", f.member, model.NewId(), "", "")
	require.ErrorIs(t, err, ErrNotFound)
}
