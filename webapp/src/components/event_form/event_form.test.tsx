import {render, screen, waitFor, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type {CalendarEvent} from 'calendar/types';
import {ApiError, createEvent, getEvent, updateEvent} from 'client';
import {IntlProvider} from 'react-intl';

import {EventForm} from './event_form';
import {newValues} from './model';

jest.mock('client', () => ({
    ApiError: jest.requireActual('client').ApiError,
    createEvent: jest.fn(),
    updateEvent: jest.fn(),
    getEvent: jest.fn(),
}));
const create = jest.mocked(createEvent);
const update = jest.mocked(updateEvent);
const get = jest.mocked(getEvent);

const saved: CalendarEvent = {
    id: 'e',
    channel_id: 'c',
    creator_id: 'u',
    title: 'Standup',
    description: 'Daily',
    location: 'Room 1',
    all_day: false,
    start_time: '2026-03-02T14:05:00Z',
    end_time: '2026-03-02T14:20:00Z',
    time_zone: 'America/New_York',
    created_at: 1,
    updated_at: 2,
};

function setup(props: Partial<Parameters<typeof EventForm>[0]> = {}) {
    const onClose = jest.fn();
    const onSaved = jest.fn();
    render(
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
        >
            <EventForm
                channelID='c'
                date='2026-03-01'
                zone='America/Los_Angeles'
                now={() => Date.parse('2026-02-01T00:00:00Z')}
                onClose={onClose}
                onSaved={onSaved}
                {...props}
            />
        </IntlProvider>,
    );
    return {onClose, onSaved};
}

const field = (name: string) => screen.getByLabelText(name) as HTMLInputElement;

beforeEach(() => {
    jest.resetAllMocks();
});

test('a new event form focuses the title and starts on the chosen date', () => {
    setup();
    expect(screen.getByRole('dialog', {name: 'New event'})).toBeVisible();
    expect(field('Title')).toHaveFocus();
    expect(field('Start date')).toHaveValue('2026-03-01');
    expect(field('Start time')).toHaveValue('09:00');
    expect(field('End time')).toHaveValue('10:00');
    expect(screen.getByRole('combobox', {name: 'Time zone'})).toHaveValue('America/Los_Angeles');
});

test('creates a timed event at any minute, sent as UTC', async () => {
    create.mockResolvedValue(saved);
    const {onSaved} = setup();
    await userEvent.type(field('Title'), 'Planning');
    await userEvent.clear(field('Start time'));
    await userEvent.type(field('Start time'), '09:05');
    await userEvent.type(field('Location'), 'Room 2');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(create).toHaveBeenCalledWith('c', {
        title: 'Planning',
        description: '',
        location: 'Room 2',
        all_day: false,
        start_time: '2026-03-01T17:05:00Z',
        end_time: '2026-03-01T17:35:00Z',
        time_zone: 'America/Los_Angeles',
    });
    expect(onSaved).toHaveBeenCalledWith(saved);
});

test('all-day events hide the times and zone and send an exclusive end', async () => {
    create.mockResolvedValue(saved);
    setup();
    await userEvent.type(field('Title'), 'Offsite');
    await userEvent.click(screen.getByRole('checkbox', {name: 'All day'}));
    expect(screen.queryByLabelText('Start time')).not.toBeInTheDocument();
    expect(screen.queryByRole('combobox', {name: 'Time zone'})).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(create).toHaveBeenCalledWith('c', expect.objectContaining({all_day: true, start_date: '2026-03-01', end_date: '2026-03-02'}));
});

test('a rejected submission keeps the values and explains why', async () => {
    setup();
    await userEvent.type(field('Location'), 'Room 2');
    await userEvent.type(field('Title'), ' ');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(screen.getByRole('alert')).toHaveTextContent('Enter a title.');
    expect(field('Title')).toHaveFocus();
    expect(field('Title')).toHaveAttribute('aria-describedby', screen.getByRole('alert').id);
    expect(field('Location')).toHaveValue('Room 2');
    expect(create).not.toHaveBeenCalled();

    await userEvent.type(field('Title'), 'Planning');
    await userEvent.clear(field('End time'));
    await userEvent.type(field('End time'), '08:00');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(screen.getByRole('alert')).toHaveTextContent('The end must be after the start.');
    expect(field('End date')).toHaveFocus();
});

test.each([
    [new ApiError(400, 'month_full', 'full'), 'This calendar already has 500 events in that month.'],
    [new ApiError(403, undefined, 'Forbidden'), 'You can’t change events in this calendar.'],
    [new Error('offline'), 'Couldn’t save the event. Try again.'],
])('server errors are translated: %s', async (error, message) => {
    create.mockRejectedValue(error);
    setup();
    await userEvent.type(field('Title'), 'Planning');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent(message);
    expect(alert).toHaveFocus();
    expect(screen.getByRole('button', {name: 'Save'}).parentElement?.parentElement).toContainElement(alert);
    expect(field('Title')).toHaveValue('Planning');
    expect(screen.getByRole('button', {name: 'Save'})).toBeEnabled();
});

test('cancel, close and Escape all close without saving', async () => {
    const {onClose} = setup();
    await userEvent.click(screen.getByRole('button', {name: 'Cancel'}));
    await userEvent.click(screen.getByRole('button', {name: 'Close'}));
    await userEvent.keyboard('{Escape}');
    expect(onClose).toHaveBeenCalledTimes(3);
    expect(create).not.toHaveBeenCalled();
});

test('Escape closes the form even though the host marks it handled on body', async () => {
    // Mattermost calls preventDefault on every Escape as it bubbles through
    // body, which hid it from Compass's document listener.
    const host = (event: KeyboardEvent) => event.preventDefault();
    document.body.addEventListener('keydown', host);
    try {
        const {onClose} = setup();
        await userEvent.keyboard('{Escape}');
        expect(onClose).toHaveBeenCalledTimes(1);
    } finally {
        document.body.removeEventListener('keydown', host);
    }
});

test('an Escape an inner widget handles doesn\'t close the form', async () => {
    const {onClose} = setup();
    field('Title').addEventListener('keydown', (event) => event.preventDefault());
    await userEvent.keyboard('{Escape}');
    expect(onClose).not.toHaveBeenCalled();
});

test('Escape in the open time zone list closes only the list', async () => {
    const host = (event: KeyboardEvent) => event.preventDefault();
    document.body.addEventListener('keydown', host);
    try {
        const {onClose} = setup();
        const zone = screen.getByRole('combobox', {name: 'Time zone'});
        await userEvent.click(zone);
        await userEvent.keyboard('{ArrowDown}');
        expect(zone).toHaveAttribute('aria-expanded', 'true');
        await userEvent.keyboard('{Escape}');
        expect(onClose).not.toHaveBeenCalled();
        expect(zone).not.toHaveAttribute('aria-expanded', 'true');
        await userEvent.keyboard('{Escape}');
        expect(onClose).toHaveBeenCalledTimes(1);
    } finally {
        document.body.removeEventListener('keydown', host);
    }
});

test('editing shows the saved wall-clock times in the event zone and sends updated_at', async () => {
    update.mockResolvedValue(saved);
    const {onSaved} = setup({event: saved, zone: 'Asia/Tokyo'});
    expect(screen.getByRole('dialog', {name: 'Edit event'})).toBeVisible();
    expect(field('Title')).toHaveValue('Standup');
    expect(field('Start time')).toHaveValue('09:05');
    expect(field('End time')).toHaveValue('09:20');
    expect(screen.getByRole('combobox', {name: 'Time zone'})).toHaveValue('America/New_York');

    await userEvent.type(field('Title'), '!');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(update).toHaveBeenCalledWith('e', expect.objectContaining({title: 'Standup!', start_time: '2026-03-02T14:05:00Z', time_zone: 'America/New_York'}), 2);
    expect(onSaved).toHaveBeenCalledWith(saved);
});

test('changing the event zone reinterprets the same wall-clock times', async () => {
    update.mockResolvedValue(saved);
    setup({event: saved});
    const zone = screen.getByRole('combobox', {name: 'Time zone'});
    await userEvent.clear(zone);
    await userEvent.type(zone, 'Europe/Lond');
    await userEvent.click(await screen.findByRole('option', {name: 'Europe/London'}));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(update).toHaveBeenCalledWith('e', expect.objectContaining({start_time: '2026-03-02T09:05:00Z', time_zone: 'Europe/London'}), 2);
});

test('a conflict offers to reload the latest version', async () => {
    const latest = {...saved, title: 'Standup (moved)', start_time: '2026-03-02T15:00:00Z', end_time: '2026-03-02T15:15:00Z', updated_at: 5};
    update.mockRejectedValueOnce(new ApiError(409, undefined, 'changed')).mockResolvedValueOnce(latest);
    get.mockResolvedValue(latest);
    setup({event: saved});
    await userEvent.type(field('Title'), '!');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(await screen.findByRole('alert')).toHaveTextContent('Someone changed this event');

    await userEvent.click(screen.getByRole('button', {name: 'Reload event'}));
    await waitFor(() => expect(field('Title')).toHaveValue('Standup (moved)'));
    expect(field('Start time')).toHaveValue('10:00');
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(update).toHaveBeenLastCalledWith('e', expect.anything(), 5);
});

test('reloading an event that was deleted says so', async () => {
    update.mockRejectedValue(new ApiError(409, undefined, 'changed'));
    get.mockRejectedValue(new ApiError(404, undefined, 'Not found'));
    setup({event: saved});
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await userEvent.click(await screen.findByRole('button', {name: 'Reload event'}));
    expect(await screen.findByText('This event was deleted.')).toBeVisible();
});

test('Unicode input limits count code points rather than truncating astral characters in native maxlength', async () => {
    const user = userEvent.setup();
    create.mockResolvedValue(saved);
    setup();
    const paste = async (name: string, count: number) => {
        await user.click(field(name));
        await user.paste('😀'.repeat(count));
        expect([...field(name).value]).toHaveLength(count);
    };
    await paste('Title', 200);
    await paste('Location', 200);
    await paste('Description', 4000);
    await user.click(screen.getByRole('button', {name: 'Save'}));
    expect(create).toHaveBeenCalledTimes(1);
    const submitted = create.mock.calls[0][1];
    expect([...submitted.title]).toHaveLength(200);
    expect([...submitted.location]).toHaveLength(200);
    expect([...submitted.description]).toHaveLength(4000);
});

test.each([
    ['Title', 201, 'Use 200 characters or fewer for the title.'],
    ['Location', 201, 'Use 200 characters or fewer for the location.'],
    ['Description', 4001, 'Use 4,000 characters or fewer for the description.'],
] as const)(
    'over-limit %s stays intact and is associated with its validation message',
    async (name, count, message) => {
        const user = userEvent.setup();
        setup();
        if (name !== 'Title') {
            await user.type(field('Title'), 'Planning');
        }
        await user.click(field(name));
        await user.paste('😀'.repeat(count));
        await user.click(screen.getByRole('button', {name: 'Save'}));
        expect(screen.getByRole('alert')).toHaveTextContent(message);
        expect(field(name)).toHaveFocus();
        expect(field(name)).toHaveAttribute('aria-invalid', 'true');
        expect(field(name)).toHaveAttribute(
            'aria-describedby',
            screen.getByRole('alert').id,
        );
        expect([...field(name).value]).toHaveLength(count);
        expect(create).not.toHaveBeenCalled();
    },
);

test('a time-zone rejection focuses and describes the editable combobox; empty choices use a translated message', async () => {
    create.mockRejectedValueOnce(
        new ApiError(400, 'time_zone_invalid', 'private'),
    );
    setup();
    await userEvent.type(field('Title'), 'Planning');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    const zone = screen.getByRole('combobox', {name: 'Time zone'});
    expect(await screen.findByRole('alert')).toHaveTextContent(
        'Choose a time zone from the list.',
    );
    expect(zone).toHaveFocus();
    expect(zone).toHaveAttribute(
        'aria-describedby',
        screen.getByRole('alert').id,
    );
    expect(zone).toHaveAttribute('aria-invalid', 'true');
    await userEvent.clear(zone);
    await userEvent.type(zone, 'not-a-time-zone');
    const dialog = screen.getByRole('dialog', {name: 'New event'});
    expect(await within(dialog).findByRole('option', {name: 'No matching time zones'})).toHaveAttribute('aria-disabled', 'true');
    expect(zone).toHaveAttribute('aria-controls', within(dialog).getByRole('listbox', {name: 'Time zone'}).id);
    await userEvent.clear(zone);
    await userEvent.type(zone, 'Europe/Lond');
    expect(await within(dialog).findByRole('listbox', {name: 'Time zone'})).toBeVisible();
});

test('modal content and the time-zone popup have distinct names inside the modal', async () => {
    setup();
    const dialog = screen.getByRole('dialog', {name: 'New event'});
    expect(await within(dialog).findByRole('region', {name: 'New event'})).toBeVisible();
    const zone = within(dialog).getByRole('combobox', {name: 'Time zone'});
    await userEvent.clear(zone);
    await userEvent.type(zone, 'no-such-zone');
    expect(await within(dialog).findByRole('region', {name: 'Time zone'})).toBeVisible();
    expect(within(dialog).getAllByRole('region', {name: 'New event'})).toHaveLength(1);
    await userEvent.clear(zone);
    await userEvent.type(zone, 'Europe/Lond');
    expect(await within(dialog).findByRole('region', {name: 'Time zone'})).toBeVisible();
    expect(within(dialog).queryByRole('region', {name: 'scrollable content'})).not.toBeInTheDocument();
});

test('scroll region names follow translated labels while an empty popup is open', async () => {
    const form = (messages = {}) => (
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
            messages={messages}
        >
            <EventForm
                channelID='c'
                date='2026-11-24'
                zone='America/Los_Angeles'
                onClose={jest.fn()}
                onSaved={jest.fn()}
            />
        </IntlProvider>
    );
    const {rerender} = render(form());
    const zone = screen.getByRole('combobox', {name: 'Time zone'});
    await userEvent.clear(zone);
    await userEvent.type(zone, 'no-such-zone');
    expect(await screen.findByRole('region', {name: 'Time zone'})).toBeVisible();
    rerender(form({'event_form.new': 'Nouvel événement', 'event_form.field.time_zone': 'Fuseau horaire'}));
    expect(await screen.findByRole('region', {name: 'Fuseau horaire'})).toBeVisible();
    expect(screen.getByRole('region', {name: 'Nouvel événement'})).toBeVisible();
});

test.each(['new', 'edit'].flatMap((mode) => ['X', 'Cancel', 'Escape'].map((control) => ({mode, control}))))('$mode form $control invokes its only close callback once', async ({mode, control}) => {
    const {onClose} = setup(mode === 'edit' ? {event: saved} : {});
    await userEvent.type(field('Title'), ' unsaved draft');
    if (control === 'Escape') {
        await userEvent.keyboard('{Escape}');
    } else {
        const button = screen.getByRole('button', {name: control === 'X' ? 'Close' : 'Cancel'});
        await userEvent.click(control === 'X' ? button.querySelector('path')! : button);
    }
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(create).not.toHaveBeenCalled();
    expect(update).not.toHaveBeenCalled();
});

test('a new timed event follows the start again after a manual end change', async () => {
    setup({zone: 'UTC'});
    await userEvent.clear(field('Start time'));
    expect(field('End time')).toHaveValue('10:00');
    await userEvent.type(field('Start time'), '10:10');
    expect(field('End time')).toHaveValue('10:40');
    await userEvent.clear(field('End time'));
    await userEvent.type(field('End time'), '11:20');
    expect(field('End time')).toHaveValue('11:20');
    await userEvent.clear(field('Start time'));
    await userEvent.type(field('Start time'), '23:45');
    expect(field('End time')).toHaveValue('00:15');
    expect(field('End date')).toHaveValue('2026-03-02');
});

test('changing a new start date moves the half-hour end across a month boundary', async () => {
    setup({zone: 'UTC', date: '2026-03-31', slot: {start: '2026-03-31T23:45:00Z', end: '2026-04-01T01:00:00Z'}});
    await userEvent.clear(field('Start date'));
    expect(field('End date')).toHaveValue('2026-04-01');
    expect(field('End time')).toHaveValue('01:00');
    await userEvent.type(field('Start date'), '2026-04-30');
    expect(field('End date')).toHaveValue('2026-05-01');
    expect(field('End time')).toHaveValue('00:15');
});

test.each(['event', 'series'] as const)('editing a %s keeps the current length when its start changes', async (kind) => {
    const onPreview = jest.fn().mockResolvedValue(undefined);
    if (kind === 'event') {
        update.mockResolvedValue(saved);
        setup({event: {...saved, start_time: '2026-03-02T01:00:00Z', end_time: '2026-03-02T03:00:00Z', time_zone: 'UTC'}});
    } else {
        setup({seriesEditor: {title: 'Edit series', values: {...newValues('2026-03-02', 'UTC', 0), title: 'Standup', startTime: '01:00', endTime: '03:00'}, onPreview}});
    }
    await userEvent.clear(field('Start time'));
    expect(field('End time')).toHaveValue('03:00');
    await userEvent.type(field('Start time'), '02:00');
    expect(field('End time')).toHaveValue('04:00');
    await userEvent.clear(field('End time'));
    await userEvent.type(field('End time'), '05:00');
    await userEvent.clear(field('Start time'));
    await userEvent.type(field('Start time'), '03:00');
    expect(field('End time')).toHaveValue('06:00');
    await userEvent.clear(field('Start date'));
    await userEvent.type(field('Start date'), '2026-03-03');
    expect(field('End date')).toHaveValue('2026-03-03');
    expect(field('End time')).toHaveValue('06:00');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await waitFor(() => expect(kind === 'event' ? update : onPreview).toHaveBeenCalled());
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

test.each(['new', 'edit', 'series'] as const)('an all-day %s form moves the inclusive end with the start', async (mode) => {
    if (mode === 'new') {
        setup({slot: {allDay: true}});
        await userEvent.clear(field('End date'));
        await userEvent.type(field('End date'), '2026-03-03');
    } else if (mode === 'edit') {
        setup({event: {...saved, all_day: true, start_time: undefined, end_time: undefined, start_date: '2026-03-01', end_date: '2026-03-04'}});
    } else {
        setup({seriesEditor: {title: 'Edit series', values: {...newValues('2026-03-01', 'UTC', 0), allDay: true, endDate: '2026-03-03'}, onPreview: jest.fn()}});
    }
    await userEvent.clear(field('Start date'));
    expect(field('End date')).toHaveValue('2026-03-03');
    await userEvent.type(field('Start date'), '2026-03-31');
    expect(field('End date')).toHaveValue('2026-04-02');
});

test('changing the zone of a new timed event keeps its wall-clock values', async () => {
    setup();
    const zone = screen.getByRole('combobox', {name: 'Time zone'});
    await userEvent.clear(zone);
    await userEvent.type(zone, 'Europe/Lond');
    await userEvent.click(await screen.findByRole('option', {name: 'Europe/London'}));
    expect(field('Start time')).toHaveValue('09:00');
    expect(field('End time')).toHaveValue('10:00');
    expect(field('Start date')).toHaveValue('2026-03-01');
    expect(field('End date')).toHaveValue('2026-03-01');
});
