import type {SeriesExceptionsPage} from 'calendar/types';
import {ApiError, createEvent, createSeries, deleteEvent, doFetch, getChannelContext, getEvent, getEventV2, getSeries, listEvents, listEventsV2, listSeriesExceptions, mutateSeries, previewSeries, setSiteURL, updateEvent} from 'client';
import manifest from 'manifest';

import {Client4} from 'mattermost-redux/client';

const fetchMock = jest.fn();
const originalFetch = global.fetch;

beforeEach(() => {
    global.fetch = fetchMock;
    fetchMock.mockReset();
    setSiteURL(undefined);
});

afterEach(() => {
    global.fetch = originalFetch;
    jest.restoreAllMocks();
});

test('requests the plugin API on the same origin', async () => {
    setSiteURL('https://different-host.example/mattermost/');
    fetchMock.mockResolvedValue({ok: true, json: async () => ({value: 1})});
    await expect(doFetch('/things')).resolves.toEqual({value: 1});
    expect(fetchMock).toHaveBeenCalledWith(`/mattermost/plugins/${manifest.id}/api/v1/things`, expect.any(Object));
});

test('sends requests through the host CSRF options', async () => {
    const options = jest.spyOn(Client4, 'getOptions');
    fetchMock.mockResolvedValue({ok: true, json: async () => ({})});
    await doFetch('/things', {method: 'put', body: '{}'});
    expect(options).toHaveBeenCalledWith({method: 'put', body: '{}'});
    expect(fetchMock).toHaveBeenLastCalledWith(`/plugins/${manifest.id}/api/v1/things`, expect.any(Object));
});

test('reports server errors and handles non-JSON error bodies', async () => {
    fetchMock.mockResolvedValueOnce({ok: false, status: 403, json: async () => ({error: 'Forbidden'})});
    await expect(doFetch('/things')).rejects.toThrow('Forbidden');
    fetchMock.mockResolvedValueOnce({ok: false,
        status: 502,
        json: async () => {
            throw new Error('invalid JSON');
        }});
    await expect(doFetch('/things')).rejects.toThrow('Request failed with status 502');
    fetchMock.mockRejectedValueOnce(new Error('Network unavailable'));
    await expect(doFetch('/things')).rejects.toThrow('Network unavailable');
});

test('calendar client implements agreed routes, encoded IDs, range and concurrency body', async () => {
    const fields = {title: 'Event', description: '', location: '', all_day: true, start_date: '2026-03-01', end_date: '2026-03-02', time_zone: ''};
    fetchMock.mockResolvedValue({ok: true, json: async () => ({id: 'e', ...fields})});
    await listEvents('channel/id', {start_date: '2026-03-01', end_date: '2026-03-02', time_zone: 'Asia/Tokyo'});
    expect(fetchMock.mock.calls[0][0]).toContain('/channels/channel%2Fid/events?start_date=2026-03-01&end_date=2026-03-02&time_zone=Asia%2FTokyo');
    await getEvent('event/id');
    expect(fetchMock.mock.calls[1][0]).toContain('/events/event%2Fid');
    await createEvent('c', fields);
    expect(fetchMock.mock.calls[2][1]).toMatchObject({method: 'post', body: JSON.stringify(fields)});
    await updateEvent('e', fields, 42);
    expect(fetchMock.mock.calls[3][1]).toMatchObject({method: 'put', body: JSON.stringify({...fields, updated_at: 42})});
    fetchMock.mockResolvedValue({ok: true,
        json: async () => {
            throw new Error('no body');
        }});
    await expect(deleteEvent('e')).resolves.toBeUndefined();
    expect(fetchMock.mock.calls[4][1]).toMatchObject({method: 'delete'});
});

test('status and validation code remain available to translated form errors', async () => {
    fetchMock.mockResolvedValue({ok: false, status: 400, json: async () => ({code: 'title_required', error: 'Title required'})});
    await expect(doFetch('/events/e')).rejects.toMatchObject({status: 400, code: 'title_required'});
    fetchMock.mockResolvedValue({ok: false, status: 409, json: async () => ({error: 'Conflict'})});
    await expect(doFetch('/events/e')).rejects.toBeInstanceOf(ApiError);
    await expect(doFetch('/events/e')).rejects.toMatchObject({status: 409});
});

test('shared calendar links load host channel metadata and membership together', async () => {
    const channel = {id: 'c'} as Awaited<ReturnType<typeof Client4.getChannel>>;
    const member = {channel_id: 'c', roles: 'channel_user'} as Awaited<ReturnType<typeof Client4.getMyChannelMember>>;
    const getChannel = jest.spyOn(Client4, 'getChannel').mockResolvedValueOnce(channel);
    const getMember = jest.spyOn(Client4, 'getMyChannelMember').mockResolvedValueOnce(member);
    await expect(getChannelContext('c')).resolves.toEqual({channel, member});
    expect(getChannel).toHaveBeenCalledWith('c');
    expect(getMember).toHaveBeenCalledWith('c');
});

test('v2 reads use the installation subpath and preserve singles/occurrence wire values', async () => {
    setSiteURL('https://host.example/mm/');
    const single = {id: 'single', all_day: true, start_date: '2026-03-08', end_date: '2026-03-09', time_zone: ''};
    const occurrence = {...single, id: 'occurrence', series_id: 'series', occurrence_key: '2026-03-01', series_revision: 7};
    fetchMock.mockResolvedValueOnce({ok: true, json: async () => [single, occurrence]});
    await expect(listEventsV2('channel/id', {start_date: '2026-03-08', end_date: '2026-03-09', time_zone: 'America/Los_Angeles'})).resolves.toEqual([single, occurrence]);
    expect(fetchMock.mock.calls[0][0]).toBe(`/mm/plugins/${manifest.id}/api/v2/channels/channel%2Fid/events?start_date=2026-03-08&end_date=2026-03-09&time_zone=America%2FLos_Angeles`);
    fetchMock.mockResolvedValueOnce({ok: true, json: async () => occurrence});
    await expect(getEventV2('event/id')).resolves.toEqual(occurrence);
    expect(fetchMock.mock.calls[1][0]).toBe(`/mm/plugins/${manifest.id}/api/v2/events/event%2Fid`);
    const series = {id: 'series', revision: 7, schedule: {all_day: false, start_local: '2026-03-08T02:30:00', time_zone: 'America/Los_Angeles', duration_seconds: 3600}, rrule: 'FREQ=WEEKLY;COUNT=12'};
    fetchMock.mockResolvedValueOnce({ok: true, json: async () => series});
    await expect(getSeries('series/id')).resolves.toEqual(series);
    expect(fetchMock.mock.calls[2][0]).toBe(`/mm/plugins/${manifest.id}/api/v2/series/series%2Fid`);
});

test('v2 range validation rejects invalid ranges before making a request', async () => {
    await expect(listEventsV2('c', {start_date: '2026-01-01', end_date: '2026-04-01', time_zone: 'UTC'})).rejects.toThrow(RangeError);
    expect(fetchMock).not.toHaveBeenCalled();
});

test('exception pages keep original keys, opaque cursors and revision conflicts', async () => {
    const page = {series_revision: 8, exceptions: [{occurrence_id: 'o', occurrence_key: '2026-03-08', kind: 'cancelled'}], next_cursor: 'opaque+/='};
    fetchMock.mockResolvedValueOnce({ok: true, json: async () => page});
    await expect(listSeriesExceptions('s/id')).resolves.toEqual(page);
    expect(fetchMock.mock.calls[0][0]).toBe(`/plugins/${manifest.id}/api/v2/series/s%2Fid/exceptions?limit=50`);
    const terminal = {...page, exceptions: [], next_cursor: null};
    fetchMock.mockResolvedValueOnce({ok: true, json: async () => terminal});
    await expect(listSeriesExceptions('s/id', 100, page.next_cursor)).resolves.toEqual(terminal);
    expect(fetchMock.mock.calls[1][0]).toContain('limit=100&cursor=opaque%2B%2F%3D');
    fetchMock.mockResolvedValueOnce({ok: false, status: 409, json: async () => ({code: 'series_conflict', error: 'Conflict'})});
    await expect(listSeriesExceptions('s/id', 50, page.next_cursor)).rejects.toMatchObject({status: 409, code: 'series_conflict'});
    expect(fetchMock).toHaveBeenCalledTimes(3);
    await Promise.all([0, 101, 1.5].map((limit) => expect(listSeriesExceptions('s', limit)).rejects.toThrow(RangeError)));
    expect(fetchMock).toHaveBeenCalledTimes(3);
});

test('scoped writes and preview use CSRF options and original keys in JSON, with conflict metadata', async () => {
    const request = {action: 'restore' as const, scope: 'this' as const, occurrence_key: '2026-03-08', expected_series_revision: 4};
    fetchMock.mockResolvedValue({ok: true, json: async () => ({series_id: 's', series_revision: 5})});
    await previewSeries('s/id', request);
    await mutateSeries('s/id', request);
    expect(fetchMock.mock.calls[0][0]).toBe(`/plugins/${manifest.id}/api/v2/series/s%2Fid/preview`);
    expect(fetchMock.mock.calls[1][0]).toBe(`/plugins/${manifest.id}/api/v2/series/s%2Fid/mutations`);
    expect(fetchMock.mock.calls[1][1]).toMatchObject({method: 'post', body: JSON.stringify(request)});
    fetchMock.mockResolvedValue({ok: false, status: 409, json: async () => ({code: 'exceptions_orphaned', error: 'Conflict', orphaned_exception_keys: ['2026-03-08']})});
    await expect(mutateSeries('s', request)).rejects.toMatchObject({status: 409, code: 'exceptions_orphaned', orphaned_exception_keys: ['2026-03-08']});
    expect(fetchMock).toHaveBeenCalledTimes(3);
});

test('series creation uses the v2 channel route with subpath, encoded ID and host CSRF options', async () => {
    setSiteURL('https://host.example/mm/');
    const options = jest.spyOn(Client4, 'getOptions');
    const request = {title: 'Repeat', description: '', location: '', schedule: {all_day: true as const, start_date: '2026-12-08', duration_days: 1}, rrule: 'FREQ=DAILY;COUNT=3'};
    const response = {...request, id: 'ssssssssssssssssssssssssss', channel_id: 'cccccccccccccccccccccccccc', creator_id: 'uuuuuuuuuuuuuuuuuuuuuuuuuu', created_at: 1796749200000, updated_at: 1796749200000, revision: 1};
    fetchMock.mockResolvedValue({ok: true, status: 201, headers: {get: (name: string) => (name === 'Location' ? `../../series/${response.id}` : null)}, json: async () => response});
    await expect(createSeries('c/id', request)).resolves.toEqual(response);
    expect(fetchMock).toHaveBeenCalledTimes(1); // Consume JSON, never follow the relative Location as another request.
    expect(options).toHaveBeenCalledWith({method: 'post', body: JSON.stringify(request)});
    expect(fetchMock).toHaveBeenCalledWith(`/mm/plugins/${manifest.id}/api/v2/channels/c%2Fid/series`, expect.objectContaining({method: 'post', body: JSON.stringify(request)}));
});

test.each([
    [401, 'unauthorized'], [404, 'not_found'], [405, 'invalid_request'],
    [400, 'scope_invalid'], [400, 'occurrence_invalid'], [400, 'revision_required'],
    [409, 'series_conflict'], [413, 'request_too_large'], [500, 'internal_error'],
])('v2 route errors preserve the implemented status and stable code: %s %s', async (status, code) => {
    fetchMock.mockResolvedValue({ok: false, status, json: async () => ({error: 'Safe server fallback', code})});
    await expect(getEventV2('eeeeeeeeeeeeeeeeeeeeeeeeee')).rejects.toMatchObject({status, code});
    expect(fetchMock).toHaveBeenCalledTimes(1);
});

test('W4.8 preview JSON keeps server scope counts, date keys and 200-response blockers unchanged', async () => {
    const body = {series_revision: 3, affected_occurrences: 6, affected_exceptions: 2, orphaned_exception_keys: ['2026-12-29'], can_apply: false, blocking_codes: ['exceptions_orphaned']};
    fetchMock.mockResolvedValue({ok: true, status: 200, json: async () => body});
    const request = {action: 'update' as const, scope: 'all' as const, occurrence_key: '2026-12-01', expected_series_revision: 3, rrule: 'FREQ=WEEKLY;BYDAY=TU;COUNT=2'};
    await expect(previewSeries('ssssssssssssssssssssssssss', request)).resolves.toEqual(body);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock.mock.calls[0][1]).toMatchObject({method: 'post', body: JSON.stringify(request)});
});

test('all-day exception JSON accepts the server omission of an empty time_zone', async () => {
    const page: SeriesExceptionsPage = {series_revision: 4, exceptions: [{occurrence_id: 'oooooooooooooooooooooooooo', occurrence_key: '2026-12-01', kind: 'override', changes: {all_day: true, start_date: '2026-12-02', end_date: '2026-12-03'}}], next_cursor: null};
    fetchMock.mockResolvedValue({ok: true, status: 200, json: async () => page});
    await expect(listSeriesExceptions('ssssssssssssssssssssssssss')).resolves.toEqual(page);
});

test('reminder routes preserve subpaths, IDs, revisions and strict bodies', async () => {
    const {listReminders, addReminder, removeReminder} = await import('client');
    setSiteURL('https://host.example/mm/');
    fetchMock.mockResolvedValue({ok: true, json: async () => ({reminders: [], series_revision: 4})});
    await listReminders({event_id: 'event/id'});
    expect(fetchMock.mock.calls[0][0]).toBe(`/mm/plugins/${manifest.id}/api/v2/events/event%2Fid/reminders`);
    await listReminders({series_id: 'series/id'});
    expect(fetchMock.mock.calls[1][0]).toContain('/api/v2/series/series%2Fid/reminders');
    await addReminder({series_id: 's'}, {kind: 'channel', offset_days: 1, mention_here: true, expected_series_revision: 4});
    expect(fetchMock.mock.calls[2][1]).toMatchObject({method: 'post', body: JSON.stringify({kind: 'channel', offset_days: 1, mention_here: true, expected_series_revision: 4, audience: 'channel'})});
    await removeReminder({series_id: 's'}, 'r/id', 4);
    expect(fetchMock.mock.calls[3][0]).toContain('/series/s/reminders/r%2Fid');
    expect(fetchMock.mock.calls[3][1]).toMatchObject({method: 'delete', body: '{"expected_series_revision":4}'});
    await removeReminder({event_id: 'e'}, 'r');
    expect(fetchMock.mock.calls[4][1]).toMatchObject({method: 'delete', body: '{}'});
    fetchMock.mockResolvedValue({ok: false, status: 409, json: async () => ({code: 'series_conflict', error: 'Conflict'})});
    await expect(addReminder({series_id: 's'}, {kind: 'channel', offset_minutes: 0, mention_here: false, expected_series_revision: 3})).rejects.toMatchObject({status: 409, code: 'series_conflict'});
});

test('attendee writes encode IDs, omit response revisions, and include series invitation revisions only', async () => {
    const {listAttendees, respond, invite, searchInvitees, attendeeProfiles} = await import('client');
    fetchMock.mockResolvedValue({ok: true, json: async () => ({})});
    await listAttendees({event_id: 'e/id'});
    expect(fetchMock.mock.calls[0][0]).toContain('/api/v2/events/e%2Fid/attendees');
    await listAttendees({series_id: 's/id'});
    expect(fetchMock.mock.calls[1][0]).toContain('/api/v2/series/s%2Fid/attendees');
    await respond({event_id: 'e'}, 'yes');
    expect(fetchMock.mock.calls[2][1]).toMatchObject({method: 'post', body: '{"response":"yes"}'});
    await respond({series_id: 's'});
    expect(fetchMock.mock.calls[3][0]).toContain('/series/s/response');
    expect(fetchMock.mock.calls[3][1]).toMatchObject({method: 'delete', body: '{}'});
    await invite({series_id: 's'}, ['u'], false, 4);
    expect(fetchMock.mock.calls[4][1]).toMatchObject({method: 'post', body: '{"user_ids":["u"],"expected_series_revision":4}'});
    await invite({event_id: 'e'}, ['u'], true, 8);
    expect(fetchMock.mock.calls[5][1]).toMatchObject({method: 'delete', body: '{"user_ids":["u"]}'});
    const search = jest.spyOn(Client4, 'searchUsers').mockResolvedValue([]);
    await searchInvitees('c', 'member');
    expect(search).toHaveBeenCalledWith('member', {in_channel: 'c', allow_inactive: false, limit: 50});
    const members = jest.spyOn(Client4, 'getProfilesInChannel').mockResolvedValue([]);
    await searchInvitees('c', '  ');
    expect(members).toHaveBeenCalledWith('c', 0, 50, '', {active: true});
    expect(search).toHaveBeenCalledTimes(1);
    const profiles = jest.spyOn(Client4, 'getProfilesByIds').mockResolvedValue([]);
    await attendeeProfiles(Array.from({length: 201}, (_, i) => String(i)));
    expect(profiles.mock.calls.map(([ids]) => ids.length)).toEqual([200, 1]);
});

test.each([
    {kind: 'channel' as const, audience: 'channel' as const, offset_minutes: 5, mention_here: false, expected_series_revision: 3},
    {kind: 'channel' as const, audience: 'going' as const, offset_minutes: 5, mention_here: false, expected_series_revision: 3},
    {kind: 'personal' as const, offset_days: 1, mention_here: false},
])('reminder creation preserves the audience contract: %j', async (request) => {
    const {addReminder} = await import('client');
    fetchMock.mockResolvedValue({ok: true, json: async () => ({series_revision: 4})});
    await addReminder({series_id: 's'}, request);
    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toEqual(request);
});

test('scoped operations keep calendar ownership and scoped DELETE revision', async () => {
    const {scopedCalendarClient, getCalendarPreferences, saveCalendarPreferences, queryCalendarEvents} = await import('client');
    fetchMock.mockResolvedValue({ok: true, json: async () => ({})});
    const client = scopedCalendarClient('p:user');
    const fields = {title: 'Personal', description: '', location: '', all_day: true, start_date: '2026-12-01', end_date: '2026-12-02', time_zone: ''};
    await client.createEvent('', fields);
    expect(fetchMock).toHaveBeenLastCalledWith(expect.stringContaining('/v2/calendars/p%3Auser/events'), expect.objectContaining({method: 'post'}));
    await client.updateEvent('event', fields, 42);
    expect(JSON.parse(fetchMock.mock.lastCall[1].body).updated_at).toBe(42);
    await client.deleteEvent('event', 43);
    expect(fetchMock).toHaveBeenLastCalledWith(expect.stringContaining('/calendars/p%3Auser/events/event'), expect.objectContaining({method: 'delete', body: '{"updated_at":43}'}));
    await client.getEvent('event');
    await client.getEventV2('event');
    await client.createSeries('', {title: 'Repeating', schedule: {all_day: true, start_date: '2026-12-01', duration_days: 1}, rrule: 'FREQ=DAILY;COUNT=2'});
    await client.getSeries('series');
    await client.listSeriesExceptions('series', 50, 'next');
    expect(fetchMock.mock.lastCall[0]).toContain('/calendars/p%3Auser/series/series/exceptions?limit=50&cursor=next');
    await client.previewSeries('series', {action: 'delete', scope: 'all', occurrence_key: '2026-12-01', expected_series_revision: 2});
    await client.mutateSeries('series', {action: 'delete', scope: 'this', occurrence_key: '2026-12-01', expected_series_revision: 2});
    await client.listReminders({event_id: 'event'});
    expect(fetchMock.mock.lastCall[0]).toContain('/calendars/p%3Auser/events/event/reminders');
    await client.addReminder({series_id: 'series'}, {kind: 'personal', offset_minutes: 15, mention_here: false});
    expect(fetchMock.mock.lastCall[0]).toContain('/calendars/p%3Auser/series/series/reminders');
    await client.removeReminder({series_id: 'series'}, 'reminder');
    await client.removeReminder({event_id: 'event'}, 'reminder', 4);
    await client.listAttendees({event_id: 'event'});
    await client.respond({event_id: 'event'}, 'yes');
    await client.respond({series_id: 'series'});
    await client.invite({series_id: 'series'}, ['u'], false, 5);
    expect(JSON.parse(fetchMock.mock.lastCall[1].body)).toEqual({user_ids: ['u'], expected_series_revision: 5});
    await client.invite({event_id: 'event'}, ['u'], true);
    await getCalendarPreferences('team');
    expect(fetchMock.mock.lastCall[0]).toContain('/teams/team/calendar-preferences');
    await getCalendarPreferences('');
    expect(fetchMock.mock.lastCall[0]).toMatch(/v2\/calendar-preferences$/);
    const preferences = {revision: 7, selections: [], calendars: []};
    await saveCalendarPreferences('', preferences);
    expect(fetchMock.mock.lastCall[1].body).toBe('{"expected_revision":7,"selections":[]}');
    await saveCalendarPreferences('team', preferences);
    await queryCalendarEvents('team', ['p:user'], {start_date: '2026-12-01', end_date: '2026-12-02', time_zone: 'UTC'});
    expect(JSON.parse(fetchMock.mock.lastCall[1].body)).toMatchObject({team_id: 'team', calendar_ids: ['p:user']});
});

test('calendar picker gives direct messages readable names and preserves group/channel names', async () => {
    const {calendarChannelChoices} = await import('client');
    jest.spyOn(Client4, 'getMyChannels').mockResolvedValue([
        {id: 'dm', name: 'alice-id__bob-id', display_name: '', type: 'D'},
        {id: 'gm', name: 'group-id', display_name: 'alice, bob, carol', type: 'G'},
    ] as never);
    jest.spyOn(Client4, 'getProfilesByIds').mockResolvedValue([{id: 'alice-id', username: 'alice'}, {id: 'bob-id', username: 'bob'}] as never);
    expect((await calendarChannelChoices('team')).map((c) => c.display_name)).toEqual(['alice, bob', 'alice, bob, carol']);
    await expect(calendarChannelChoices('')).resolves.toEqual([]);
});
