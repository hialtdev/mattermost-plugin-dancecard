import {render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {ApiError, createEvent, updateEvent} from 'client';
import {IntlProvider} from 'react-intl';

import {EventForm} from 'components/event_form/event_form';

jest.mock('client', () => ({ApiError: jest.requireActual('client').ApiError, createEvent: jest.fn(), updateEvent: jest.fn(), getEvent: jest.fn()}));
const field = (name: string) => screen.getByLabelText(name) as HTMLInputElement;
const choose = async (name: string, option: string) => {
    await userEvent.click(screen.getByRole('combobox', {name}));
    await userEvent.click(await screen.findByRole('option', {name: option}));
};
async function enter(name: string, value: string) {
    await userEvent.clear(field(name));
    await userEvent.type(field(name), value);
}
function setup(props: Partial<Parameters<typeof EventForm>[0]> = {}, messages = {}) {
    const onClose = jest.fn();
    const onSaveSeries = jest.fn().mockResolvedValue(undefined);
    render(
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
            messages={messages}
        >
            <EventForm
                channelID='c'
                date='2026-12-08'
                zone='America/Los_Angeles'
                now={() => 0}
                onSaved={jest.fn()}
                onClose={onClose}
                onSaveSeries={onSaveSeries}
                {...props}
            />
        </IntlProvider>,
    );
    return {onClose, onSaveSeries};
}
beforeEach(() => jest.clearAllMocks());

test('production v1 form has no repeat controls and saves a single event', async () => {
    setup({onSaveSeries: undefined});
    expect(screen.queryByRole('combobox', {name: 'Repeat'})).not.toBeInTheDocument();
    await userEvent.type(field('Title'), 'Single');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(createEvent).toHaveBeenCalledWith('c', expect.objectContaining({title: 'Single'}));
    expect(updateEvent).not.toHaveBeenCalled();
});

test('weekly controls preserve title, weekdays, interval and count after a server validation error', async () => {
    const {onClose, onSaveSeries} = setup();
    onSaveSeries.mockRejectedValueOnce(new ApiError(400, 'recurrence_limit', 'private detail'));
    expect(field('Title')).toHaveFocus();
    await userEvent.type(field('Title'), 'Planning');
    await choose('Repeat', 'Weekly');
    expect(field('Tuesday')).toBeChecked();
    await userEvent.click(field('Friday'));
    await enter('Repeat every', '2');
    await choose('Repeat ends', 'After a number of occurrences');
    await enter('Occurrences, including the first', '8');
    expect(screen.getByText(/Every 2 weeks on Tuesday and Friday/)).toBeVisible();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(await screen.findByRole('alert')).toHaveTextContent('Use at most 1,000 occurrences within five years.');
    expect(onSaveSeries).toHaveBeenCalledWith(expect.objectContaining({title: 'Planning', rrule: 'FREQ=WEEKLY;INTERVAL=2;BYDAY=TU,FR;WKST=MO;COUNT=8'}));
    expect(field('Title')).toHaveValue('Planning');
    expect(field('Friday')).toBeChecked();
    expect(field('Repeat every')).toHaveValue(2);
    expect(field('Occurrences, including the first')).toHaveValue(8);
    expect(onClose).not.toHaveBeenCalled();
    expect(createEvent).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(onClose).toHaveBeenCalledTimes(1);
});

test('invalid count is described and focused without losing inputs; no forever option exists', async () => {
    const {onSaveSeries} = setup();
    await userEvent.type(field('Title'), 'Keep me');
    await choose('Repeat', 'Daily');
    await choose('Repeat ends', 'After a number of occurrences');
    await enter('Occurrences, including the first', '1001');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    const input = field('Occurrences, including the first');
    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent('Enter 1 to 1,000 occurrences');
    await waitFor(() => expect(input).toHaveFocus());
    expect(input).toHaveValue(1001);
    expect(input).toHaveAttribute('aria-describedby', alert.id);
    expect(input).toHaveAttribute('aria-invalid', 'true');
    expect(field('Title')).toHaveValue('Keep me');
    expect(onSaveSeries).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('combobox', {name: 'Repeat ends'}));
    expect(screen.getAllByRole('option')).toHaveLength(2);
    expect(screen.queryByRole('option', {name: /never|forever/i})).not.toBeInTheDocument();
});

test.each([
    ['2026-12-08', 'Second', 'Tuesday', '2TU', 'second Tuesday'],
    ['2026-11-27', 'Last', 'Friday', '-1FR', 'last Friday'],
])('monthly weekday positions are offered without a raw rule editor: %s', async (date, position, weekday, byDay, text) => {
    const {onSaveSeries} = setup({date});
    await userEvent.type(field('Title'), 'Monthly');
    await choose('Repeat', 'Monthly');
    expect(field('Day of month')).toHaveValue(Number(date.slice(8)));
    await choose('Monthly pattern', 'Weekday position');
    await choose('Position', position);
    await choose('Weekday', weekday);
    expect(screen.getByText(new RegExp(text))).toBeVisible();
    expect(screen.queryByRole('textbox', {name: /rrule/i})).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(onSaveSeries).toHaveBeenCalledWith(expect.objectContaining({rrule: expect.stringContaining(`BYDAY=${byDay}`)}));
});

test('all-day end defaults to one year, follows a changed seed until customized, and sends exclusive duration', async () => {
    const {onSaveSeries} = setup({date: '2024-02-29'});
    await userEvent.type(field('Title'), 'All day');
    await userEvent.click(field('All day'));
    await choose('Repeat', 'Daily');
    expect(field('Last repeat date')).toHaveValue('2025-02-28');
    await enter('Start date', '2024-03-01');
    await enter('End date', '2024-03-02');
    expect(field('Last repeat date')).toHaveValue('2025-03-01');
    await enter('Last repeat date', '2024-12-31');
    await enter('Start date', '2024-03-02');
    expect(field('End date')).toHaveValue('2024-03-03');
    expect(field('Last repeat date')).toHaveValue('2024-12-31');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(onSaveSeries).toHaveBeenCalledWith(expect.objectContaining({schedule: {all_day: true, start_date: '2024-03-02', duration_days: 2}, rrule: 'FREQ=DAILY;INTERVAL=1;UNTIL=20241231'}));
});

test.each([
    ['2026-03-08', '02:30', '04:30', 3600],
    ['2026-11-01', '01:30', '02:30', 7200],
])('timed DST form %s keeps the nominal seed and elapsed duration', async (date, start, end, duration) => {
    const {onSaveSeries} = setup({date});
    await userEvent.type(field('Title'), 'DST');
    await enter('Start time', start);
    await enter('End time', end);
    await choose('Repeat', 'Daily');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(onSaveSeries).toHaveBeenCalledWith(expect.objectContaining({schedule: {all_day: false, start_local: `${date}T${start}:00`, time_zone: 'America/Los_Angeles', duration_seconds: duration}}));
    expect(createEvent).not.toHaveBeenCalled();
});

test('repeat select supports keyboard selection and Escape closes its menu before the dialog', async () => {
    const {onClose} = setup();
    const repeat = screen.getByRole('combobox', {name: 'Repeat'});
    await userEvent.click(repeat);
    expect(screen.getAllByRole('option')).toHaveLength(4);
    await userEvent.keyboard('{ArrowDown}{Enter}');
    expect(field('Last repeat date')).toHaveValue('2027-12-08');
    await userEvent.click(repeat);
    await userEvent.keyboard('{Escape}');
    expect(onClose).not.toHaveBeenCalled();
    expect(repeat).toHaveFocus();
    await userEvent.keyboard('{Escape}');
    expect(onClose).toHaveBeenCalledTimes(1);
});

test('repeat control labels and summary use translations', async () => {
    setup({}, {'repeat.frequency': 'Répéter', 'repeat.daily': 'Quotidien', 'repeat.daily_pattern': 'Chaque {interval} jour', 'repeat.timed_summary': '{pattern}; {ending}; fuseau {zone}'});
    await choose('Répéter', 'Quotidien');
    expect(screen.getByText(/Chaque 1 jour/)).toBeVisible();
});

test('weekly validation retains selections and focuses the first weekday checkbox', async () => {
    const {onSaveSeries} = setup();
    await userEvent.type(field('Title'), 'Weekdays');
    await choose('Repeat', 'Weekly');
    await userEvent.click(field('Tuesday'));
    await userEvent.click(field('Friday'));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(screen.getByRole('alert')).toHaveTextContent('including the first event’s weekday');
    await waitFor(() => expect(field('Monday')).toHaveFocus());
    expect(field('Friday')).toBeChecked();
    expect(onSaveSeries).not.toHaveBeenCalled();
});

test('monthly date mismatch and missing end are explained without resetting the rule', async () => {
    const {onSaveSeries} = setup();
    await userEvent.type(field('Title'), 'Monthly');
    await choose('Repeat', 'Monthly');
    await enter('Day of month', '9');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(screen.getByRole('alert')).toHaveTextContent('matches the first event’s date');
    expect(field('Day of month')).toHaveValue(9);
    expect(field('Day of month')).toHaveAttribute('aria-describedby', screen.getByRole('alert').id);
    await enter('Day of month', '8');
    await userEvent.clear(field('Last repeat date'));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(screen.getByRole('alert')).toHaveTextContent('Choose a last repeat date');
    await waitFor(() => expect(field('Last repeat date')).toHaveFocus());
    expect(field('Last repeat date')).toHaveValue('');
    expect(field('Day of month')).toHaveValue(8);
    expect(onSaveSeries).not.toHaveBeenCalled();
});

test('first repeat selection uses the current seed; switching patterns preserves configured values', async () => {
    setup();
    await enter('Start date', '2026-12-09');
    await choose('Repeat', 'Weekly');
    expect(field('Wednesday')).toBeChecked();
    expect(field('Tuesday')).not.toBeChecked();
    await enter('Repeat every', '3');
    await choose('Repeat', 'Does not repeat');
    expect(screen.queryByLabelText('Last repeat date')).not.toBeInTheDocument();
    await choose('Repeat', 'Weekly');
    expect(field('Repeat every')).toHaveValue(3);
    expect(field('Wednesday')).toBeChecked();
});
