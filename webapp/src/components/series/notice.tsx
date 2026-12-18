import {ApiError} from 'client';
import {useIntl} from 'react-intl';

import {seriesMessages as m} from './messages';

const codes = ['no_changes', 'failed', 'invalid_request', 'scope_invalid', 'revision_required', 'rrule_invalid', 'rrule_unsupported', 'recurrence_limit', 'occurrence_invalid', 'unauthorized', 'forbidden', 'not_found', 'series_conflict', 'exceptions_orphaned', 'occurrence_cancelled', 'month_full', 'request_too_large', 'internal_error'] as const;
export function failureCode(error: unknown): string {
    if (error instanceof ApiError) {
        return error.code ?? (error.status === 404 ? 'not_found' : 'failed');
    }
    return error instanceof Error && ['invalid_request', 'no_changes'].includes(error.message) ? error.message : 'failed';
}
export function BlockingCode({code}: {code: string}) {
    const intl = useIntl();
    const key = codes.includes(code as typeof codes[number]) ? code as typeof codes[number] : 'blocked';
    return <p>{intl.formatMessage(m[key])}</p>;
}
export function OrphanedKeys({keys}: {keys: string[]}) {
    const intl = useIntl();
    if (!keys.length) {
        return null;
    }
    return (
        <section>
            <h3>{intl.formatMessage(m.orphaned)}</h3>
            <ul>{keys.map((key) => <li key={key}>{key}</li>)}</ul>
        </section>
    );
}
