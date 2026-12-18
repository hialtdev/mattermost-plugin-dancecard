import {screen, waitFor, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {ApiError, getEvent, getEventV2, getSeries, listSeriesExceptions} from 'client';

import {EventDetails} from 'components/event_details/event_details';

import {event, handlers, mockSeriesClient, preview, renderSeries, series} from './test_utils';

jest.mock('client', () => ({ApiError: jest.requireActual('client').ApiError, getEvent: jest.fn(), getEventV2: jest.fn(), getSeries: jest.fn(), listSeriesExceptions: jest.fn(), previewSeries: jest.fn(), mutateSeries: jest.fn()}));
function setup(enabled = true, editable = true) {
    const onClose = jest.fn();
    const onEdit = jest.fn();
    const rendered = renderSeries(
        <EventDetails
            eventID='o'
            zone='UTC'
            canEdit={() => editable}
            onEdit={onEdit}
            onClose={onClose}
            onDeleted={jest.fn()}
            seriesHandlers={enabled ? handlers : undefined}
        />,
    );
    return {onClose, onEdit, ...rendered};
}
beforeEach(() => {
    jest.resetAllMocks();
    mockSeriesClient();
    jest.mocked(getEvent).mockResolvedValue(event);
});

test('scope and exception interactions are absent without caller-supplied series handlers', async () => {
    const {onEdit} = setup(false);
    await userEvent.click(await screen.findByRole('button', {name: 'Edit'}));
    expect(onEdit).toHaveBeenCalledWith(event);
    expect(screen.queryByRole('button', {name: 'Restore series values'})).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Review exceptions'})).not.toBeInTheDocument();
    expect(getEventV2).not.toHaveBeenCalled();
    expect(getSeries).not.toHaveBeenCalled();
});

test('keyboard scope choice opens a focused editor; Escape returns focus to Edit', async () => {
    setup();
    await userEvent.click(await screen.findByRole('button', {name: 'Edit'}));
    expect(screen.getByRole('radio', {name: 'This occurrence'})).toHaveFocus();
    await userEvent.keyboard('{ArrowDown}');
    expect(screen.getByRole('radio', {name: 'This and following occurrences'})).toBeChecked();
    await userEvent.tab();
    await userEvent.tab();
    expect(screen.getByRole('button', {name: 'Continue'})).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveFocus();
    expect(screen.getByLabelText('Start date')).toHaveValue('2026-12-08');
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.getByRole('button', {name: 'Edit'})).toHaveFocus());
});

test('read-only users can inspect exceptions but never see edit/delete/restore actions', async () => {
    jest.mocked(listSeriesExceptions).mockResolvedValue({series_revision: 3, next_cursor: null, exceptions: [{occurrence_id: 'cancel', occurrence_key: '2026-12-22', kind: 'cancelled'}]});
    setup(true, false);
    await userEvent.click(await screen.findByRole('button', {name: 'Review exceptions'}));
    expect(await screen.findByText('2026-12-22: Canceled occurrence')).toBeVisible();
    expect(screen.queryByRole('button', {name: 'Edit'})).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Delete'})).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Restore series values'})).not.toBeInTheDocument();
});

test('exception paging stops on conflicts and explicit reload permits restoring a canceled original key', async () => {
    const page = {series_revision: 3, next_cursor: 'opaque+/=', exceptions: [{occurrence_id: 'cancel', occurrence_key: '2026-12-22', kind: 'cancelled' as const}]};
    const manual = jest.fn().mockResolvedValueOnce(page).mockRejectedValueOnce(new ApiError(409, 'series_conflict', 'Conflict')).mockResolvedValueOnce({...page, series_revision: 4, next_cursor: null});
    jest.mocked(listSeriesExceptions).mockImplementation((id, limit, cursor) => (limit === 100 ? Promise.resolve({series_revision: 3, exceptions: [], next_cursor: null}) : manual(id, limit, cursor)));
    setup();
    await userEvent.click(await screen.findByRole('button', {name: 'Review exceptions'}));
    await userEvent.click(await screen.findByRole('button', {name: 'More exceptions'}));
    expect(await screen.findByRole('alert')).toHaveTextContent('series changed');
    expect(manual).toHaveBeenCalledTimes(2);
    expect(listSeriesExceptions).toHaveBeenLastCalledWith('s', 50, 'opaque+/=');
    expect(screen.getByRole('button', {name: 'More exceptions'})).toBeDisabled();
    await userEvent.click(screen.getByRole('button', {name: 'Reload exceptions'}));
    const row = (await screen.findByText('2026-12-22: Canceled occurrence')).closest('li')!;
    await userEvent.click(within(row).getByRole('button', {name: 'Restore series values'}));
    preview.mockResolvedValue({series_revision: 4, affected_occurrences: 1, affected_exceptions: 1, can_apply: true, blocking_codes: [], orphaned_exception_keys: []});
    await userEvent.click(screen.getByRole('button', {name: 'Preview changes'}));
    await screen.findByRole('button', {name: 'Restore series values'});
    expect(preview).toHaveBeenCalledWith('s', {action: 'restore', scope: 'this', occurrence_key: '2026-12-22', expected_series_revision: 4});
});

test('loading failures never fall back to v1 for an occurrence', async () => {
    jest.mocked(getSeries).mockRejectedValueOnce(new Error('private'));
    setup();
    expect(await screen.findByText('Couldn’t load the event')).toBeVisible();
    expect(getEvent).not.toHaveBeenCalled();
    jest.mocked(getSeries).mockResolvedValueOnce(series);
    await userEvent.click(screen.getByRole('button', {name: 'Try again'}));
    expect(await screen.findByRole('button', {name: 'Edit'})).toBeVisible();
});

test.each(['generated', 'override', 'cancelled'])('Restore is shown only for an exception: %s', async (kind) => {
    const record = kind === 'override' ? {occurrence_id: event.id, occurrence_key: event.occurrence_key, kind: 'override' as const, changes: {title: event.title}} : {occurrence_id: event.id, occurrence_key: event.occurrence_key, kind: 'cancelled' as const};
    jest.mocked(listSeriesExceptions).mockResolvedValue({series_revision: 4, exceptions: kind === 'generated' ? [] : [record], next_cursor: null});
    setup();
    await screen.findByRole('button', {name: 'Edit'});
    await waitFor(() => expect(listSeriesExceptions).toHaveBeenCalled());
    if (kind === 'generated') {
        expect(screen.queryByRole('button', {name: 'Restore series values'})).not.toBeInTheDocument();
    } else {
        await userEvent.click(await screen.findByRole('button', {name: 'Restore series values'}));
        preview.mockResolvedValue({series_revision: 4, affected_occurrences: 1, affected_exceptions: 1, can_apply: true, blocking_codes: [], orphaned_exception_keys: []});
        await userEvent.click(screen.getByRole('button', {name: 'Preview changes'}));
        await screen.findByRole('button', {name: 'Restore series values'});
        expect(preview).toHaveBeenCalledWith('s', expect.objectContaining({action: 'restore', occurrence_key: event.occurrence_key, expected_series_revision: 4}));
    }
});

test('unknown exception status does not expose Restore or prevent ordinary details actions', async () => {
    jest.mocked(listSeriesExceptions).mockRejectedValue(new ApiError(409, 'series_conflict', 'Conflict'));
    setup();
    expect(await screen.findByRole('button', {name: 'Edit'})).toBeVisible();
    expect(screen.queryByRole('button', {name: 'Restore series values'})).not.toBeInTheDocument();
});
