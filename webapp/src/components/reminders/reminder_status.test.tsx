import {act, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type {Reminder, ReminderSendStatus} from 'calendar/reminders';
import type {CalendarEvent} from 'calendar/types';
import {listReminders, removeReminder} from 'client';
import {useState} from 'react';

import {renderAgenda} from 'components/agenda/test_utils';

import {EventReminders, ReminderPanel} from './reminder_panel';

jest.mock('client', () => ({...jest.requireActual('client'), listReminders: jest.fn(), removeReminder: jest.fn(), addReminder: jest.fn()}));
const list = jest.mocked(listReminders);
const event: CalendarEvent = {id: 'e', channel_id: 'c', creator_id: 'u', title: 'Planning', description: '', location: '', all_day: false, start_time: '2026-12-01T16:00:00Z', end_time: '2026-12-01T17:00:00Z', time_zone: 'America/Denver', created_at: 1, updated_at: 1};
const reminder: Reminder = {id: 'r', event_id: 'e', channel_id: 'c', kind: 'channel', audience: 'channel', setter_id: 'u', offset_minutes: 15, mention_here: false, paused: false, next_fire_at: null};
const send = (reason: ReminderSendStatus['reason_code'], status: ReminderSendStatus['status'] = 'skipped'): ReminderSendStatus => ({fire_at: '2026-12-01T15:45:00Z', status, reason_code: reason});
async function ready() {
    await waitFor(() => expect(screen.queryAllByText('Loading reminders…')).toHaveLength(0));
}
function details(data: Reminder = reminder, permissions?: string[]) {
    list.mockResolvedValue({reminders: [data]});
    return renderAgenda(
        <EventReminders
            event={event}
            zone='America/Denver'
        />,
        permissions,
    );
}

test.each([
    ['too_late', 'Skipped: too late (server was unavailable)'],
    ['outage', 'Skipped: too late (server was unavailable)'],
    ['reminders_disabled', 'Skipped: reminders were turned off'],
    ['event_changed', 'Skipped: the event changed'],
    ['event_invalid', 'Skipped: the event changed'],
    ['event_missing', 'Skipped: the event changed'],
    ['occurrence_cancelled', 'Skipped: occurrence cancelled'],
    ['event_ended', 'Skipped: the event ended'],
    ['delivery_unknown', 'May not have been sent'],
    ['unknown_reason', 'Skipped'],
] as const)('details translate recorded %s without showing error text', async (reason, text) => {
    details({...reminder, latest_send: send(reason)});
    await ready();
    expect(screen.getByRole('listitem')).toHaveTextContent(text);
});

test.each(['channel', 'personal'] as const)('%s details show the recorded scheduled time in the viewer zone and favor history over the next series time', async (kind) => {
    details({...reminder, kind, audience: kind === 'channel' ? 'channel' : undefined, recipient_id: kind === 'personal' ? 'u' : undefined, next_fire_at: '2026-12-08T15:45:00Z', latest_send: send('delivered', 'sent')});
    await ready();
    expect(screen.getByRole('listitem')).toHaveTextContent(`${kind === 'channel' ? 'Posted' : 'Sent'} at 8:45 AM`);
    expect(screen.getByRole('listitem')).not.toHaveTextContent('Dec 8');
});

test.each([
    [{sent: 3, skipped: 1, unknown: 0}, 'Sent to 3 people at 8:45 AM · 1 not sent'],
    [{sent: 1, skipped: 0, unknown: 1}, 'Sent to 1 person at 8:45 AM · May not have been sent to 1 person'],
    [{sent: 0, skipped: 0, unknown: 0}, 'Nobody was attending'],
    [{sent: 0, skipped: 2, unknown: 0}, 'Sent to 0 people at 8:45 AM · 2 not sent'],
] as const)('Attending renders counts only: %j', async (counts, text) => {
    details({...reminder, audience: 'going', latest_send: {...send('going_fanout'), recipients: counts}});
    await ready();
    expect(screen.getByRole('listitem')).toHaveTextContent(text);
});

test('nothing recorded with no next time is Passed; paused definitions retain their explanation beside history', async () => {
    const view = details();
    await ready();
    expect(screen.getByRole('listitem')).toHaveTextContent('Passed');
    view.unmount();
    details({...reminder, paused: true, latest_send: send('delivered', 'sent')});
    await ready();
    expect(screen.getByRole('listitem')).toHaveTextContent('Posted at 8:45 AM · Paused — remove and re-add');
});

test('readers do not see channel send status but do see their own personal send status', async () => {
    list.mockResolvedValue({reminders: [{...reminder, kind: 'personal', audience: undefined, recipient_id: 'u', latest_send: send('delivered', 'sent')}]});
    renderAgenda(
        <EventReminders
            event={event}
            zone='America/Denver'
        />,
        ['read_channel'],
    );
    await ready();
    expect(screen.queryByRole('group', {name: 'Channel reminders'})).not.toBeInTheDocument();
    expect(screen.getByRole('listitem')).toHaveTextContent('You · 15 min before · Sent at 8:45 AM');
});

test('forms keep showing the next time and use the series definition read rather than any occurrence history', async () => {
    list.mockResolvedValue({reminders: [{...reminder, series_id: 's', next_fire_at: '2026-12-08T15:45:00Z', latest_send: send('delivered', 'sent')}]});
    renderAgenda(
        <ReminderPanel
            event={{...event, series_id: 's', occurrence_key: '2026-12-01', series_revision: 3}}
            kind='channel'
            zone='America/Denver'
        />,
    );
    await ready();
    expect(list).toHaveBeenCalledWith({series_id: 's'});
    expect(screen.getByRole('listitem')).toHaveTextContent('Dec 8, 2026');
    expect(screen.getByRole('listitem')).not.toHaveTextContent('Posted at');
});

test('details read the stable occurrence ID and stale reads cannot cross occurrences in the same series', async () => {
    const old: Array<(value: Awaited<ReturnType<typeof listReminders>>) => void> = [];
    list.mockImplementation(() => new Promise((resolve) => {
        old.push(resolve);
    }));
    function Switcher() {
        const [id, setID] = useState('first');
        return (
            <>
                <button onClick={() => setID('second')}>{'Next'}</button>
                <EventReminders
                    event={{...event, id, series_id: 's', occurrence_key: '2026-12-01', series_revision: 3}}
                    zone='America/Denver'
                />
            </>
        );
    }
    renderAgenda(<Switcher/>);
    await waitFor(() => expect(list).toHaveBeenCalledWith({event_id: 'first'}));
    const resolveOld = [...old];
    list.mockResolvedValue({reminders: [{...reminder, latest_send: send('reminders_disabled')}]});
    await userEvent.click(screen.getByRole('button', {name: 'Next'}));
    await ready();
    await act(async () => resolveOld.forEach((resolve) => resolve({reminders: [{...reminder, latest_send: send('delivered', 'sent')}]})));
    expect(list).toHaveBeenCalledWith({event_id: 'second'});
    expect(screen.getByRole('listitem')).toHaveTextContent('Skipped: reminders were turned off');
    expect(screen.getByRole('listitem')).not.toHaveTextContent('Posted at');
});

test('personal occurrence details still remove the series definition rather than writing to the occurrence', async () => {
    list.mockResolvedValue({reminders: [{...reminder, kind: 'personal', audience: undefined, recipient_id: 'u', latest_send: send('delivered', 'sent')}], series_revision: 3});
    jest.mocked(removeReminder).mockResolvedValue({});
    renderAgenda(
        <EventReminders
            event={{...event, id: 'occ', series_id: 's', occurrence_key: '2026-12-01', series_revision: 3}}
            zone='America/Denver'
        />,
    );
    await ready();
    expect(list).toHaveBeenCalledWith({event_id: 'occ'});
    await userEvent.click(screen.getByRole('button', {name: 'Remove reminder: 15 min before'}));
    expect(removeReminder).toHaveBeenCalledWith({series_id: 's'}, 'r', undefined);
});

test('partially classified Attending delivery preserves acknowledged sent counts without claiming unknown recipients succeeded', async () => {
    details({...reminder, audience: 'going', latest_send: {...send('delivery_unknown'), recipients: {sent: 2, skipped: 0, unknown: 1}}});
    await ready();
    expect(screen.getByRole('listitem')).toHaveTextContent('Sent to 2 people at 8:45 AM · May not have been sent to 1 person');
});
