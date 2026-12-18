import {screen, waitFor, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {ApiError, listSeriesExceptions} from 'client';

import {Exceptions} from './exceptions';
import {findException} from './find_exception';
import {event, handlers, mockSeriesClient, renderSeries} from './test_utils';

jest.mock('client', () => ({ApiError: jest.requireActual('client').ApiError, getEventV2: jest.fn(), getSeries: jest.fn(), listSeriesExceptions: jest.fn(), previewSeries: jest.fn(), mutateSeries: jest.fn()}));
const exception = {occurrence_id: event.id, occurrence_key: event.occurrence_key, kind: 'cancelled' as const};
beforeEach(() => {
    jest.resetAllMocks();
    mockSeriesClient();
});

test.each(['409', 'mixed revision'])('paging %s moves keyboard focus to list-specific recovery and disables More until reload', async (failure) => {
    const page = {series_revision: 3, exceptions: [exception], next_cursor: 'opaque-next'};
    const list = jest.mocked(listSeriesExceptions);
    list.mockResolvedValueOnce(page);
    if (failure === '409') {
        list.mockRejectedValueOnce(new ApiError(409, 'series_conflict', 'Conflict'));
    } else {
        list.mockResolvedValueOnce({...page, series_revision: 4, exceptions: [{...exception, occurrence_key: '2026-12-22'}]});
    }
    list.mockResolvedValueOnce({...page, series_revision: 4, next_cursor: null});
    renderSeries(
        <Exceptions
            id='s'
            handlers={handlers}
            canEdit={false}
            onRestore={jest.fn()}
        />,
    );
    await userEvent.click(screen.getByRole('button', {name: 'Review exceptions'}));
    await screen.findByRole('button', {name: 'More exceptions'});
    await userEvent.tab();
    expect(screen.getByRole('button', {name: 'More exceptions'})).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('The series changed. Reload the exceptions before continuing.');
    expect(alert).not.toHaveTextContent('Your edits are kept');
    expect(alert).toHaveFocus();
    expect(screen.getByRole('button', {name: 'More exceptions'})).toBeDisabled();
    expect(screen.getByRole('button', {name: 'More exceptions'})).toHaveAttribute('aria-describedby', alert.id);
    expect(screen.queryByText('2026-12-22: Canceled occurrence')).not.toBeInTheDocument();
    await userEvent.tab();
    expect(within(alert).getByRole('button', {name: 'Reload exceptions'})).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument());
    expect(screen.getByRole('button', {name: 'Reload exceptions'})).toHaveFocus();
    expect(list).toHaveBeenCalledTimes(3);
    expect(list).toHaveBeenLastCalledWith('s', 50, undefined);
});

test('exception lookup follows opaque cursors to the selected occurrence', async () => {
    const list = jest.mocked(listSeriesExceptions);
    list.mockResolvedValueOnce({series_revision: 4, exceptions: [], next_cursor: 'opaque+/='}).mockResolvedValueOnce({series_revision: 4, exceptions: [exception], next_cursor: null});
    await expect(findException(handlers, 's', event.occurrence_key)).resolves.toEqual({revision: 4, exception});
    expect(list).toHaveBeenLastCalledWith('s', 100, 'opaque+/=');
});

test.each(['revision', 'cursor'])('exception lookup fails closed on inconsistent %s', async (failure) => {
    jest.mocked(listSeriesExceptions).mockResolvedValueOnce({series_revision: 3, exceptions: [], next_cursor: 'next'}).mockResolvedValue({series_revision: failure === 'revision' ? 4 : 3, exceptions: [], next_cursor: 'next'});
    await expect(findException(handlers, 's', event.occurrence_key)).rejects.toMatchObject({code: 'series_conflict'});
    expect(listSeriesExceptions).toHaveBeenCalledTimes(2);
});
