import {render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type {CalendarEvent} from 'calendar/types';
import {ApiError, deleteEvent, getEvent} from 'client';
import {IntlProvider} from 'react-intl';

import {renderAgenda} from 'components/agenda/test_utils';

import {EventDetails} from './event_details';

jest.mock('client', () => ({
    ApiError: jest.requireActual('client').ApiError,
    getEvent: jest.fn(),
    deleteEvent: jest.fn(),
    listReminders: async () => ({reminders: []}),
    listAttendees: async () => ({invited: [], responses: [], counts: {yes: 0, maybe: 0, no: 0, invited: 0}}),
    attendeeProfiles: async () => [],
    searchInvitees: async () => [],
}));
const get = jest.mocked(getEvent);
const remove = jest.mocked(deleteEvent);

const event: CalendarEvent = {
    id: 'e',
    channel_id: 'c',
    creator_id: 'u',
    title: 'Standup',
    description: 'Bring **notes**',
    location: 'Room 1',
    all_day: false,
    start_time: '2026-03-02T14:05:00Z',
    end_time: '2026-03-02T14:20:00Z',
    time_zone: 'America/New_York',
    created_at: 1,
    updated_at: 2,
};

function setup(canEdit = true) {
    const props = {onEdit: jest.fn(), onDeleted: jest.fn(), onClose: jest.fn()};
    render(
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
        >
            <EventDetails
                eventID='e'
                zone='America/Los_Angeles'
                canEdit={() => canEdit}
                {...props}
            />
        </IntlProvider>,
    );
    return props;
}

beforeEach(() => {
    jest.resetAllMocks();
    delete window.PostUtils;
});

test('shows the event in the viewer zone, with its own zone when different', async () => {
    get.mockResolvedValue(event);
    setup();
    expect(screen.getByRole('status')).toHaveTextContent('Loading event…');
    expect(await screen.findByRole('dialog', {name: 'Standup'})).toBeVisible();
    expect(screen.getByText(/Mon, Mar 2, 2026 · 6:05.*6:20.*AM/)).toBeVisible();
    expect(screen.getByText(/Mon, Mar 2, 2026 · 9:05.*9:20.*AM in America\/New_York/)).toBeVisible();
    expect(screen.getByText('Room 1')).toBeVisible();
    expect(screen.getByText('Bring **notes**')).toBeVisible();
});

test('all-day events show their inclusive dates', async () => {
    get.mockResolvedValue({...event, all_day: true, start_time: undefined, end_time: undefined, start_date: '2026-03-01', end_date: '2026-03-03', time_zone: ''});
    setup();
    expect(await screen.findByText('Sunday, March 1, 2026 – Monday, March 2, 2026')).toBeVisible();
    expect(screen.getByText('All day')).toBeVisible();
    expect(screen.queryByText(/ in /)).not.toBeInTheDocument();
});

test('descriptions render through the host Markdown sanitizer', async () => {
    get.mockResolvedValue(event);
    window.PostUtils = {
        formatText: jest.fn((text: string) => `<p>${text.replace('**notes**', '<strong>notes</strong>')}</p>`),
        messageHtmlToComponent: jest.fn(() => <strong>{'notes'}</strong>),
    };
    setup();
    expect(await screen.findByText('notes')).toBeVisible();
    expect(window.PostUtils.formatText).toHaveBeenCalledWith('Bring **notes**', expect.anything());
});

test('people who can\'t edit see no edit or delete controls', async () => {
    get.mockResolvedValue(event);
    const {onClose} = setup(false);
    await screen.findByRole('dialog', {name: 'Standup'});
    expect(screen.queryByRole('button', {name: 'Edit'})).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Delete'})).not.toBeInTheDocument();
    await userEvent.click(screen.getAllByRole('button', {name: 'Close'})[1]);
    expect(onClose).toHaveBeenCalled();
});

test('edit hands the event to the form', async () => {
    get.mockResolvedValue(event);
    const {onEdit} = setup();
    await userEvent.click(await screen.findByRole('button', {name: 'Edit'}));
    expect(onEdit).toHaveBeenCalledWith(event);
});

test('delete asks for confirmation naming the event; cancel keeps it', async () => {
    get.mockResolvedValue(event);
    remove.mockResolvedValue();
    const {onDeleted} = setup();
    await userEvent.click(await screen.findByRole('button', {name: 'Delete'}));
    expect(screen.getByRole('dialog', {name: 'Delete event?'})).toBeVisible();
    expect(screen.getByText(/“Standup” will be removed from this calendar/)).toBeVisible();

    await userEvent.click(screen.getByRole('button', {name: 'Cancel'}));
    expect(screen.getByRole('dialog', {name: 'Standup'})).toBeVisible();
    expect(remove).not.toHaveBeenCalled();

    await userEvent.click(screen.getByRole('button', {name: 'Delete'}));
    await userEvent.click(screen.getByRole('button', {name: 'Delete'}));
    expect(remove).toHaveBeenCalledWith('e');
    expect(onDeleted).toHaveBeenCalled();
});

test.each([
    ['already deleted', new ApiError(404, undefined, 'Not found'), undefined],
    ['forbidden', new ApiError(403, undefined, 'Forbidden'), 'You can’t change events in this calendar.'],
    ['failed', new Error('offline'), 'Couldn’t delete the event. Try again.'],
])('delete errors: %s', async (_, error, message) => {
    get.mockResolvedValue(event);
    remove.mockRejectedValue(error);
    const {onDeleted} = setup();
    await userEvent.click(await screen.findByRole('button', {name: 'Delete'}));
    await userEvent.click(screen.getByRole('button', {name: 'Delete'}));
    if (message) {
        expect(await screen.findByRole('alert')).toHaveTextContent(message);
        expect(onDeleted).not.toHaveBeenCalled();
    } else {
        expect(onDeleted).toHaveBeenCalled();
    }
});

test('a missing event says so', async () => {
    get.mockRejectedValueOnce(new ApiError(404, undefined, 'Not found'));
    setup();
    expect(await screen.findByText('This event was deleted.')).toBeVisible();
});

test('a failed load can be retried', async () => {
    get.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(event);
    setup();
    await userEvent.click(await screen.findByRole('button', {name: 'Try again'}));
    expect(await screen.findByRole('dialog', {name: 'Standup'})).toBeVisible();
});

test.each(['X', 'footer Close', 'Escape'])('event details %s closes once without deleting', async (control) => {
    get.mockResolvedValue(event);
    const {onClose} = setup(false);
    await screen.findByRole('dialog', {name: 'Standup'});
    if (control === 'Escape') {
        await userEvent.keyboard('{Escape}');
    } else {
        const buttons = screen.getAllByRole('button', {name: 'Close'});
        await userEvent.click(control === 'X' ? buttons[0].querySelector('path')! : buttons[1]);
    }
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(remove).not.toHaveBeenCalled();
});

test.each(['X', 'Cancel', 'Escape'])('event delete confirmation %s never deletes', async (control) => {
    get.mockResolvedValue(event);
    const {onClose} = setup();
    await userEvent.click(await screen.findByRole('button', {name: 'Delete'}));
    if (control === 'Escape') {
        await userEvent.keyboard('{Escape}');
    } else {
        const button = screen.getByRole('button', {name: control === 'X' ? 'Close' : 'Cancel'});
        await userEvent.click(control === 'X' ? button.querySelector('path')! : button);
    }
    expect(onClose).toHaveBeenCalledTimes(control === 'Cancel' ? 0 : 1);
    if (control === 'Cancel') {
        expect(screen.getByRole('dialog', {name: 'Standup'})).toBeVisible();
    }
    expect(remove).not.toHaveBeenCalled();
});

test('details expose one Reminders section and keep the organizer invite picker collapsed', async () => {
    get.mockResolvedValue({...event, creator_id: 'u'});
    renderAgenda(
        <EventDetails
            eventID='e'
            zone='America/Denver'
            reminders={true}
            canEdit={() => true}
            onEdit={jest.fn()}
            onDeleted={jest.fn()}
            onClose={jest.fn()}
        />,
    );
    expect(await screen.findByRole('heading', {name: 'Reminders'})).toBeVisible();
    expect(screen.queryByRole('heading', {name: 'Channel reminders'})).not.toBeInTheDocument();
    expect(screen.queryByRole('combobox', {name: 'Choose members'})).not.toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Invite people…'})).toHaveAttribute('aria-expanded', 'false');
});

test('editable details include a footer Close using the shared dismissal callback', async () => {
    const onClose = jest.fn();
    get.mockResolvedValue(event);
    renderAgenda(
        <EventDetails
            eventID='e'
            zone='America/Denver'
            canEdit={() => true}
            onEdit={jest.fn()}
            onDeleted={jest.fn()}
            onClose={onClose}
        />,
    );
    await screen.findByRole('button', {name: 'Edit'});
    const buttons = screen.getAllByRole('button', {name: 'Close'});
    expect(buttons).toHaveLength(2);
    await userEvent.click(buttons[1]);
    expect(onClose).toHaveBeenCalledTimes(1);
});
