import {act, render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {IntlProvider} from 'react-intl';

import {SlotPicker} from './slot_picker';

test('keyboard can choose the second repeated hour, then changing dates resets the selected instant', async () => {
    const create = jest.fn();
    render(
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
        >
            <SlotPicker
                start='2026-11-01'
                end='2026-11-03'
                zone='America/Los_Angeles'
                onCreate={create}
            />
        </IntlProvider>,
    );
    const time = screen.getByRole('combobox', {name: 'Time'});
    act(() => time.focus());
    await userEvent.keyboard('{Enter}');
    expect(screen.getAllByRole('option')).toHaveLength(26);
    expect(screen.getByRole('option', {name: '1:00 AM GMT-7'})).toBeVisible();
    await userEvent.keyboard('{ArrowDown}{ArrowDown}{Enter}');
    await userEvent.click(
        screen.getByRole('button', {name: 'Add at selected time'}),
    );
    expect(create).toHaveBeenLastCalledWith({
        all_day: false,
        start_date: '2026-11-01',
        start_time: '2026-11-01T09:00:00.000Z',
        end_time: '2026-11-01T10:00:00.000Z',
    });
    await userEvent.click(screen.getByRole('combobox', {name: 'Date'}));
    await userEvent.click(screen.getByRole('option', {name: 'Mon, Nov 2'}));
    await userEvent.click(
        screen.getByRole('button', {name: 'Add at selected time'}),
    );
    expect(create).toHaveBeenLastCalledWith(
        expect.objectContaining({start_time: '2026-11-02T08:00:00.000Z'}),
    );
});

test('spring-forward selector omits the missing hour; a skipped date cannot submit', async () => {
    const create = jest.fn();
    const view = (start: string, end: string, zone: string) => (
        <IntlProvider
            locale='en-US'
            defaultLocale='en-US'
        >
            <SlotPicker
                start={start}
                end={end}
                zone={zone}
                onCreate={create}
            />
        </IntlProvider>
    );
    const {rerender} = render(
        view('2026-03-08', '2026-03-09', 'America/Los_Angeles'),
    );
    await userEvent.click(screen.getByRole('combobox', {name: 'Time'}));
    expect(screen.getAllByRole('option')).toHaveLength(24);
    expect(
        screen.queryByRole('option', {name: /^2:00 AM/}),
    ).not.toBeInTheDocument();
    await userEvent.keyboard('{Escape}');
    rerender(view('2011-12-30', '2011-12-31', 'Pacific/Apia'));
    expect(
        screen.getByRole('button', {name: 'Add at selected time'}),
    ).toBeDisabled();
});
