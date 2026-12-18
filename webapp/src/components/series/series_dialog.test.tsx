import {act, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {ApiError, getEventV2, getSeries} from 'client';

import type {SeriesScope} from './model';
import {SeriesDialog} from './series_dialog';
import {event, handlers, mockSeriesClient, mutate, preview, renderSeries, series} from './test_utils';

jest.mock('client', () => ({ApiError: jest.requireActual('client').ApiError, getEventV2: jest.fn(), getSeries: jest.fn(), listSeriesExceptions: jest.fn(), previewSeries: jest.fn(), mutateSeries: jest.fn()}));
const scopeNames = {this: 'This occurrence', following: 'This and following occurrences', all: 'All occurrences in this series'};
function setup(action: 'update' | 'delete' | 'restore' = 'update') {
    const onClose = jest.fn();
    const onApplied = jest.fn();
    const onUnavailable = jest.fn();
    const rendered = renderSeries(
        <SeriesDialog
            action={action}
            event={event}
            series={series}
            handlers={handlers}
            zone='UTC'
            onClose={onClose}
            onApplied={onApplied}
            onUnavailable={onUnavailable}
        />,
    );
    return {onClose, onApplied, onUnavailable, ...rendered};
}
async function edit(scope: SeriesScope = 'this') {
    await userEvent.click(screen.getByRole('radio', {name: scopeNames[scope]}));
    await userEvent.click(screen.getByRole('button', {name: 'Continue'}));
    await userEvent.clear(screen.getByRole('textbox', {name: 'Title'}));
    await userEvent.type(screen.getByRole('textbox', {name: 'Title'}), 'Kept draft');
}
beforeEach(() => {
    jest.resetAllMocks();
    mockSeriesClient();
});

test.each(['this', 'following', 'all'] as SeriesScope[])('Save previews content-only %s edits before applying; only a split requires confirmation', async (scope) => {
    const {onApplied} = setup();
    expect(screen.getByRole('button', {name: 'Continue'})).toBeDisabled();
    await edit(scope);
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(preview).toHaveBeenCalledWith('s', {action: 'update', scope, occurrence_key: event.occurrence_key, expected_series_revision: 3, changes: {title: 'Kept draft'}});
    if (scope !== 'following') {
        await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(1));
        expect(mutate).toHaveBeenCalledWith('s', preview.mock.calls[0][1]);
        expect(screen.queryByRole('button', {name: 'Apply changes'})).not.toBeInTheDocument();
        return;
    }
    expect(await screen.findByText('Affected occurrences: 5. Affected exceptions: 2.')).toBeVisible();
    expect(mutate).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', {name: 'Back to editing'}));
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Kept draft');
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveFocus();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await userEvent.click(await screen.findByRole('button', {name: 'Apply changes'}));
    expect(mutate).toHaveBeenCalledWith('s', preview.mock.calls[1][1]);
});

test.each(['schedule', 'rrule'] as const)('all-scope %s edits show exception counts and require Apply before writing', async (field) => {
    const {onApplied} = setup();
    await edit('all');
    if (field === 'schedule') {
        const start = screen.getByLabelText('Start time');
        await userEvent.clear(start);
        await userEvent.type(start, '09:30');
    } else {
        await userEvent.click(screen.getByRole('checkbox', {name: 'Change repeat rule'}));
        const count = screen.getByLabelText('Occurrences, including the first');
        await userEvent.clear(count);
        await userEvent.type(count, '6');
    }
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(await screen.findByText('Affected occurrences: 5. Affected exceptions: 2.')).toBeVisible();
    expect(preview).toHaveBeenCalledWith('s', expect.objectContaining({scope: 'all', [field]: expect.anything()}));
    expect(mutate).not.toHaveBeenCalled();
    expect(onApplied).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', {name: 'Apply changes'}));
    await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(1));
    expect(mutate).toHaveBeenCalledWith('s', preview.mock.calls[0][1]);
});

test.each(['this', 'following', 'all'] as SeriesScope[])('delete %s requires a scope-named destructive confirmation after preview', async (scope) => {
    setup('delete');
    await userEvent.click(screen.getByRole('radio', {name: scopeNames[scope]}));
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    const confirm = await screen.findByRole('button', {name: `Delete ${scopeNames[scope]}`});
    expect(screen.getByText(new RegExp(`Delete “Override title” for ${scopeNames[scope].toLowerCase()}`))).toBeVisible();
    expect(mutate).not.toHaveBeenCalled();
    await userEvent.click(confirm);
    expect(mutate).toHaveBeenCalledWith('s', {action: 'delete', scope, occurrence_key: event.occurrence_key, expected_series_revision: 3});
});

test('restore explains removing explicit changes and exposes only this occurrence', async () => {
    setup('restore');
    expect(screen.getAllByRole('radio')).toHaveLength(1);
    expect(screen.getByText(/removes explicit changes or a cancellation/)).toBeVisible();
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    await userEvent.click(await screen.findByRole('button', {name: 'Restore series values'}));
    expect(mutate).toHaveBeenCalledWith('s', {action: 'restore', scope: 'this', occurrence_key: event.occurrence_key, expected_series_revision: 3});
});

test('a blocked preview shows translated codes and orphaned keys and cannot save', async () => {
    preview.mockResolvedValue({series_revision: 3, affected_occurrences: 5, affected_exceptions: 2, can_apply: false, blocking_codes: ['exceptions_orphaned'], orphaned_exception_keys: ['2026-12-22']});
    preview.mockClear();
    setup();
    await edit('all');
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    expect(await screen.findByRole('alert')).toHaveTextContent('would orphan exceptions');
    expect(screen.getByText('2026-12-22')).toBeVisible();
    expect(screen.getByRole('button', {name: 'Apply changes'})).toBeDisabled();
    expect(mutate).not.toHaveBeenCalled();
});

test.each(['series_conflict', 'exceptions_orphaned', 'occurrence_cancelled'])('409 %s preserves form values and never retries with a new revision', async (code) => {
    mutate.mockRejectedValueOnce(new ApiError(409, code, 'private cause', ['2026-12-22']));
    setup();
    await edit();
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    await waitFor(() => expect(screen.getByRole('alert')).toBeVisible());
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Kept draft');
    expect(screen.getByRole('alert')).not.toHaveTextContent('private cause');
    expect(screen.getByText('2026-12-22')).toBeVisible();
    expect(mutate).toHaveBeenCalledTimes(1);
    expect(getSeries).not.toHaveBeenCalled();
    jest.mocked(getSeries).mockResolvedValue({...series, revision: 4, location: 'New room'});
    jest.mocked(getEventV2).mockResolvedValue({...event, series_revision: 4, location: 'New room'});
    await userEvent.click(screen.getByRole('button', {name: 'Review latest values'}));
    expect(await screen.findByText('Latest series revision: 4. Your draft is unchanged.')).toBeVisible();
    expect(screen.getByText(/Location:.*New room/)).toBeVisible();
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Kept draft');
    expect(mutate).toHaveBeenCalledTimes(1);
    await userEvent.click(screen.getByRole('button', {name: 'Keep my edits and use revision 4'}));
    expect(preview).toHaveBeenCalledTimes(1);
    preview.mockResolvedValue({series_revision: 4, affected_occurrences: 1, affected_exceptions: 0, can_apply: true, orphaned_exception_keys: [], blocking_codes: []});
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    expect(preview).toHaveBeenLastCalledWith('s', expect.objectContaining({expected_series_revision: 4, changes: {title: 'Kept draft'}}));
    expect(mutate).toHaveBeenCalledTimes(2);
});

test.each(['invalid_request', 'scope_invalid', 'revision_required', 'rrule_invalid', 'rrule_unsupported', 'recurrence_limit', 'occurrence_invalid', 'unauthorized', 'forbidden', 'not_found', 'series_conflict', 'exceptions_orphaned', 'occurrence_cancelled', 'month_full', 'request_too_large', 'internal_error'])('preview errors retain drafts too: %s', async (code) => {
    preview.mockRejectedValueOnce(new ApiError(409, code, 'private'));
    setup();
    await edit();
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    const feedback = await screen.findByRole('alert');
    if (code === 'occurrence_cancelled') {
        await waitFor(() => expect(screen.getByRole('button', {name: 'Restore series values'})).toHaveFocus());
        expect(feedback).toContainElement(document.activeElement as HTMLElement);
    } else {
        expect(feedback).toHaveFocus();
    }
    expect(screen.getByRole('button', {name: 'Save'}).parentElement?.parentElement).toContainElement(feedback);
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Kept draft');
    expect(preview).toHaveBeenCalledTimes(1);
    expect(mutate).not.toHaveBeenCalled();
});

test('a split/deleted latest lookup keeps the draft until explicit calendar recovery', async () => {
    const {onUnavailable} = setup();
    preview.mockRejectedValueOnce(new ApiError(409, 'series_conflict', 'Conflict'));
    await edit();
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    jest.mocked(getEventV2).mockRejectedValue(new ApiError(404, 'not_found', 'Not found'));
    await userEvent.click(await screen.findByRole('button', {name: 'Review latest values'}));
    await userEvent.click(await screen.findByRole('button', {name: 'Refresh calendar'}));
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Kept draft');
    expect(onUnavailable).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('button', {name: /Keep my edits and use revision/})).not.toBeInTheDocument();
});

test.each([3, 4])('explicit exception restoration at revision %s keeps the draft and requires a fresh preview', async (restoreRevision) => {
    const exception = {occurrence_id: 'exception', occurrence_key: '2026-12-22', kind: 'override' as const, changes: {location: 'Override'}};
    jest.mocked(handlers.exceptions).mockResolvedValue({series_revision: restoreRevision, exceptions: [exception], next_cursor: null});
    preview.mockResolvedValue({series_revision: restoreRevision, affected_occurrences: 1, affected_exceptions: 1, can_apply: true, blocking_codes: [], orphaned_exception_keys: []});
    mutate.mockResolvedValue({series_id: 's', series_revision: restoreRevision + 1});
    setup();
    await edit('all');
    await userEvent.click(screen.getByRole('button', {name: 'Review exceptions'}));
    await userEvent.click(await screen.findByRole('button', {name: 'Restore series values'}));
    expect(await screen.findByText(/removes explicit changes or a cancellation/)).toBeVisible();
    await userEvent.click(screen.getByRole('button', {name: 'Restore series values'}));
    await waitFor(() => expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Kept draft'));
    expect(screen.getByRole('status')).toHaveTextContent('Your edit draft is kept');
    expect(mutate).toHaveBeenCalledTimes(1);
    expect(mutate).toHaveBeenCalledWith('s', {action: 'restore', scope: 'this', occurrence_key: exception.occurrence_key, expected_series_revision: restoreRevision});
    expect(getSeries).not.toHaveBeenCalled();
    expect(preview).toHaveBeenCalledTimes(1);
    if (restoreRevision !== 3) {
        expect(screen.getByRole('alert')).toHaveTextContent('changed');
        expect(screen.getByRole('button', {name: 'Review latest values'})).toBeVisible();
    }
    const draftRevision = restoreRevision === 3 ? 4 : 3;
    if (restoreRevision === 3) {
        preview.mockResolvedValue({series_revision: draftRevision, affected_occurrences: 5, affected_exceptions: 1, can_apply: true, blocking_codes: [], orphaned_exception_keys: []});
    } else {
        preview.mockRejectedValueOnce(new ApiError(409, 'series_conflict', 'Conflict'));
    }
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    expect(preview).toHaveBeenLastCalledWith('s', expect.objectContaining({action: 'update', expected_series_revision: draftRevision, changes: {title: 'Kept draft'}}));
    if (restoreRevision !== 3) {
        expect(screen.getByRole('alert')).toHaveTextContent('changed');
        expect(screen.queryByRole('button', {name: 'Apply changes'})).not.toBeInTheDocument();
    }
});

test('explicit bulk rule edits preview without sending occurrence timing patches', async () => {
    setup();
    await edit('following');
    await userEvent.click(screen.getByRole('checkbox', {name: 'Change repeat rule'}));
    const count = screen.getByLabelText('Occurrences, including the first');
    await userEvent.clear(count);
    await userEvent.type(count, '6');
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    await screen.findByRole('button', {name: 'Apply changes'});
    expect(preview).toHaveBeenCalledWith('s', expect.objectContaining({scope: 'following', rrule: expect.stringContaining('COUNT=6'), changes: {title: 'Kept draft'}}));
    expect(preview.mock.calls[0][1]).not.toHaveProperty('schedule');
});

test('a mismatched preview revision cannot silently authorize a newer write', async () => {
    preview.mockResolvedValue({series_revision: 4, affected_occurrences: 1, affected_exceptions: 0, can_apply: true, blocking_codes: [], orphaned_exception_keys: []});
    setup();
    await edit();
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    expect(await screen.findByRole('alert')).toHaveTextContent('changed');
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Kept draft');
    expect(screen.queryByRole('button', {name: 'Apply changes'})).not.toBeInTheDocument();
    expect(mutate).not.toHaveBeenCalled();
});

test('unknown preview blockers fail closed without displaying a private code', async () => {
    preview.mockResolvedValue({series_revision: 3, affected_occurrences: 1, affected_exceptions: 0, can_apply: false, blocking_codes: ['private_reason'], orphaned_exception_keys: []});
    setup();
    await edit();
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    expect(await screen.findByRole('alert')).not.toHaveTextContent('private_reason');
    expect(screen.getByRole('button', {name: 'Apply changes'})).toBeDisabled();
    expect(mutate).not.toHaveBeenCalled();
});

test.each([
    ['spring-forward', '2026-03-08', '2026-03-08T02:30:00', '2026-03-08T10:30:00Z', '2026-03-08T11:30:00Z'],
    ['fall-back', '2026-11-01', '2026-11-01T01:30:00', '2026-11-01T08:30:00Z', '2026-11-01T09:30:00Z'],
])('bulk content edits preserve %s nominal identity and elapsed duration', async (_name, key, local, start, end) => {
    const dstSeries = {...series, schedule: {all_day: false as const, start_local: local, time_zone: 'America/Los_Angeles', duration_seconds: 3600}, rrule: 'FREQ=DAILY;COUNT=12'};
    renderSeries(
        <SeriesDialog
            action='update'
            event={{...event, occurrence_key: key, start_time: start, end_time: end}}
            series={dstSeries}
            handlers={handlers}
            zone='UTC'
            onClose={jest.fn()}
            onApplied={jest.fn()}
            onUnavailable={jest.fn()}
        />,
    );
    await edit('following');
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    await screen.findByRole('button', {name: 'Apply changes'});
    expect(preview).toHaveBeenCalledWith('s', {action: 'update', scope: 'following', occurrence_key: key, expected_series_revision: 3, changes: {title: 'Kept draft'}});
});

test.each([
    ['this', 1, 1, 'occurrence_cancelled', 'This occurrence was canceled'],
    ['all', 6, 4, 'month_full', 'exceed 500 occurrences'],
    ['all', 6, 4, 'exceptions_orphaned', 'would orphan exceptions'],
    ['following', 3, 2, undefined, undefined],
] as const)('W4.8 preview scope counts and blocking codes are authoritative: %s %s/%s %s', async (scope, affected, exceptions, blocking, message) => {
    preview.mockResolvedValue({series_revision: 3, affected_occurrences: affected, affected_exceptions: exceptions, can_apply: !blocking, blocking_codes: blocking ? [blocking] : [], orphaned_exception_keys: blocking === 'exceptions_orphaned' ? ['2026-12-29', '2027-01-05'] : []});
    setup();
    await edit(scope);
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    expect(await screen.findByText(`Affected occurrences: ${affected}. Affected exceptions: ${exceptions}.`)).toBeVisible();
    const apply = screen.getByRole('button', {name: 'Apply changes'});
    if (blocking) {
        expect(screen.getByRole('alert')).toHaveTextContent(message!);
        expect(apply).toBeDisabled();
    } else {
        expect(apply).toBeEnabled();
    }
    expect(mutate).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', {name: 'Back to editing'}));
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Kept draft');
});

test.each(['409', 'refetch 404', 'racing refetch 404'])('cancellation recovery from %s keeps the draft, restores by keyboard and requires a new preview', async (source) => {
    const {onApplied, onUnavailable} = setup();
    preview.mockRejectedValueOnce(new ApiError(409, source === '409' ? 'occurrence_cancelled' : 'series_conflict', 'Conflict'));
    jest.mocked(handlers.exceptions).mockResolvedValue({series_revision: 4, exceptions: [{occurrence_id: event.id, occurrence_key: event.occurrence_key, kind: 'cancelled'}], next_cursor: null});
    jest.mocked(getSeries).mockResolvedValue({...series, revision: source === 'racing refetch 404' ? 3 : 4});
    jest.mocked(getEventV2).mockRejectedValue(new ApiError(404, 'not_found', 'Not found'));
    await edit();
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    if (source !== '409') {
        await userEvent.click(await screen.findByRole('button', {name: 'Review latest values'}));
    }
    const restore = await screen.findByRole('button', {name: 'Restore series values'});
    await waitFor(() => expect(restore).toHaveFocus());
    expect(screen.getByRole('alert')).toHaveTextContent('This occurrence was canceled');
    expect(screen.queryByRole('button', {name: 'Refresh calendar'})).not.toBeInTheDocument();
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Kept draft');
    preview.mockResolvedValue({series_revision: 4, affected_occurrences: 1, affected_exceptions: 1, can_apply: true, blocking_codes: [], orphaned_exception_keys: []});
    await userEvent.keyboard('{Enter}');
    await waitFor(() => expect(screen.getByRole('button', {name: 'Back to editing'})).toHaveFocus());
    expect(preview).toHaveBeenLastCalledWith('s', {action: 'restore', scope: 'this', occurrence_key: event.occurrence_key, expected_series_revision: 4});
    mutate.mockResolvedValue({series_id: 's', series_revision: 5});
    await userEvent.tab();
    expect(screen.getByRole('button', {name: 'Restore series values'})).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    await waitFor(() => expect(screen.getByRole('alert')).toHaveFocus());
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Kept draft');
    expect(screen.getByRole('status')).toHaveTextContent('Save checks it again');
    expect(screen.getByRole('alert')).toHaveTextContent('changed');
    expect(preview).toHaveBeenCalledTimes(2);
    expect(mutate).toHaveBeenCalledTimes(1);
    expect(onApplied).not.toHaveBeenCalled();
    expect(onUnavailable).not.toHaveBeenCalled();
    preview.mockRejectedValueOnce(new ApiError(409, 'series_conflict', 'Conflict'));
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    expect(preview).toHaveBeenLastCalledWith('s', expect.objectContaining({action: 'update', expected_series_revision: 3}));
    expect(screen.getByRole('alert')).toHaveTextContent('changed');
    expect(screen.queryByRole('button', {name: 'Apply changes'})).not.toBeInTheDocument();
    jest.mocked(getSeries).mockResolvedValue({...series, revision: 5});
    jest.mocked(getEventV2).mockResolvedValue({...event, series_revision: 5});
    await userEvent.click(screen.getByRole('button', {name: 'Review latest values'}));
    await userEvent.click(await screen.findByRole('button', {name: 'Keep my edits and use revision 5'}));
    preview.mockResolvedValue({series_revision: 5, affected_occurrences: 1, affected_exceptions: 0, can_apply: true, blocking_codes: [], orphaned_exception_keys: []});
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    await waitFor(() => expect(onApplied).toHaveBeenCalled());
    expect(preview).toHaveBeenLastCalledWith('s', {action: 'update', scope: 'this', occurrence_key: event.occurrence_key, expected_series_revision: 5, changes: {title: 'Kept draft'}});
    expect(mutate).toHaveBeenCalledTimes(2);
});

test('backing out of a cancellation restore preview keeps its explanation and draft', async () => {
    setup();
    preview.mockRejectedValueOnce(new ApiError(409, 'occurrence_cancelled', 'Canceled'));
    jest.mocked(handlers.exceptions).mockResolvedValue({series_revision: 3, exceptions: [{occurrence_id: event.id, occurrence_key: event.occurrence_key, kind: 'cancelled'}], next_cursor: null});
    await edit();
    await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
    await userEvent.click(await screen.findByRole('button', {name: 'Restore series values'}));
    await userEvent.click(await screen.findByRole('button', {name: 'Back to editing'}));
    expect(screen.getByText(/This occurrence was canceled/)).toBeVisible();
    expect(screen.getByRole('button', {name: 'Restore series values'})).toBeVisible();
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Kept draft');
    expect(mutate).not.toHaveBeenCalled();
});

test.each(['chooser', 'editor', 'review', 'delete', 'restore'].flatMap((stage) => ['X', 'Escape', ...(stage === 'review' ? [] : ['Cancel'])].map((control) => ({stage, control}))))('series $stage $control invokes the shared close callback without mutation', async ({stage, control}) => {
    const {onClose} = setup(stage === 'delete' || stage === 'restore' ? stage : 'update');
    if (stage === 'editor' || stage === 'review') {
        await edit(stage === 'review' ? 'following' : 'all');
    }
    if (stage === 'review') {
        await userEvent.click(screen.getByRole('button', {name: /^(Save|Preview changes)$/}));
        await screen.findByText('Affected occurrences: 5. Affected exceptions: 2.');
    }
    if (control === 'Escape') {
        await userEvent.keyboard('{Escape}');
    } else {
        const button = screen.getByRole('button', {name: control === 'X' ? 'Close' : 'Cancel'});
        await userEvent.click(control === 'X' ? button.querySelector('path')! : button);
    }
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(mutate).not.toHaveBeenCalled();
});

test('scope help is an explicit keyboard/touch disclosure and is not repeated in the editor', async () => {
    setup();
    const help = screen.getByRole('button', {name: 'How scopes work'});
    expect(help).toHaveAttribute('aria-expanded', 'false');
    expect(screen.queryByText(/“All” includes past occurrences/)).not.toBeInTheDocument();
    help.focus();
    await userEvent.keyboard('{Enter}');
    expect(help).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getByText(/“All” includes past occurrences/)).toBeVisible();
    expect(document.getElementById(help.getAttribute('aria-controls')!)).toBeVisible();
    await userEvent.click(help);
    expect(help).toHaveAttribute('aria-expanded', 'false');
    await userEvent.click(help);
    expect(screen.getByText(/“All” includes past occurrences/)).toBeVisible();
    await edit();
    expect(screen.queryByRole('button', {name: 'How scopes work'})).not.toBeInTheDocument();
    expect(screen.queryByText(/“All” includes past occurrences/)).not.toBeInTheDocument();
    expect(screen.getByText(/Original occurrence date: 2026-12-15/)).toBeVisible();
});

test.each(['this', 'following', 'all'] as SeriesScope[])('unchanged %s draft reports a focused no-change result beside Save without requests', async (scope) => {
    setup();
    await userEvent.click(screen.getByRole('radio', {name: scopeNames[scope]}));
    await userEvent.click(screen.getByRole('button', {name: 'Continue'}));
    const save = screen.getByRole('button', {name: 'Save'});
    await userEvent.click(save);
    const feedback = await screen.findByRole('status');
    expect(feedback).toHaveTextContent('No changes to save');
    expect(feedback).toHaveFocus();
    expect(save.parentElement?.parentElement).toContainElement(feedback);
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue(scope === 'this' ? event.title : series.title);
    expect(preview).not.toHaveBeenCalled();
    expect(mutate).not.toHaveBeenCalled();
});

test('client validation is visible and focused beside Save, including a repeated rejection', async () => {
    setup();
    await edit();
    await userEvent.clear(screen.getByRole('textbox', {name: 'Title'}));
    const reject = async () => {
        await userEvent.click(screen.getByRole('button', {name: 'Save'}));
        const error = screen.getByRole('alert');
        expect(error).toHaveTextContent('Enter a title');
        expect(error).toHaveFocus();
        expect(screen.getByRole('button', {name: 'Save'}).parentElement?.parentElement).toContainElement(error);
        expect(preview).not.toHaveBeenCalled();
    };
    await reject();
    await reject();
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('');
    expect(mutate).not.toHaveBeenCalled();
});

test('repeat validation uses the same focused footer summary without losing the draft', async () => {
    setup();
    await edit('following');
    await userEvent.click(screen.getByRole('checkbox', {name: 'Change repeat rule'}));
    const count = screen.getByLabelText('Occurrences, including the first');
    await userEvent.clear(count);
    await userEvent.type(count, '0');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    const error = screen.getByRole('alert');
    expect(error).toHaveTextContent('Enter 1 to 1,000 occurrences');
    expect(error).toHaveFocus();
    expect(count).toHaveAttribute('aria-describedby', error.id);
    expect(count).toHaveValue(0);
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Kept draft');
    expect(preview).not.toHaveBeenCalled();
});

test('preview and immediate-save progress are focused next to Save; repeated clicks never duplicate writes', async () => {
    let finishPreview!: (value: Awaited<ReturnType<typeof handlers.preview>>) => void;
    let finishSave!: (value: Awaited<ReturnType<typeof handlers.mutate>>) => void;
    preview.mockImplementationOnce(() => new Promise((resolve) => {
        finishPreview = resolve;
    }));
    mutate.mockImplementationOnce(() => new Promise((resolve) => {
        finishSave = resolve;
    }));
    const {onApplied} = setup();
    await edit();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    expect(screen.getByRole('status')).toHaveTextContent('Checking changes');
    expect(screen.getByRole('status')).toHaveFocus();
    expect(screen.getByRole('button', {name: 'Save'})).toBeDisabled();
    expect(mutate).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await act(async () => finishPreview({series_revision: 3, affected_occurrences: 1, affected_exceptions: 0, can_apply: true, blocking_codes: [], orphaned_exception_keys: []}));
    expect(screen.getByRole('status')).toHaveTextContent('Saving changes');
    expect(screen.getByRole('status')).toHaveFocus();
    expect(screen.queryByRole('button', {name: 'Apply changes'})).not.toBeInTheDocument();
    expect(mutate).toHaveBeenCalledWith('s', preview.mock.calls[0][1]);
    expect(onApplied).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await act(async () => finishSave({series_id: 's', series_revision: 4}));
    expect(onApplied).toHaveBeenCalledTimes(1);
    expect(preview).toHaveBeenCalledTimes(1);
    expect(mutate).toHaveBeenCalledTimes(1);
});

test('leaving the editor while previewing never auto-applies a late response', async () => {
    let finish!: (value: Awaited<ReturnType<typeof handlers.preview>>) => void;
    preview.mockImplementationOnce(() => new Promise((resolve) => {
        finish = resolve;
    }));
    const {unmount} = setup();
    await edit();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    unmount();
    await act(async () => finish({series_revision: 3, affected_occurrences: 1, affected_exceptions: 0, can_apply: true, blocking_codes: [], orphaned_exception_keys: []}));
    expect(mutate).not.toHaveBeenCalled();
});

test('a capacity rejection after Apply keeps the draft and focuses the feedback', async () => {
    mutate.mockRejectedValueOnce(new ApiError(400, 'month_full', 'Capacity'));
    setup();
    await edit('following');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));
    await userEvent.click(await screen.findByRole('button', {name: 'Apply changes'}));
    const feedback = await screen.findByRole('alert');
    expect(feedback).toHaveFocus();
    expect(feedback).toHaveTextContent('500');
    expect(screen.getByRole('textbox', {name: 'Title'})).toHaveValue('Kept draft');
    expect(mutate).toHaveBeenCalledTimes(1);
});
