import type {SeriesException, SeriesExceptionsPage} from 'calendar/types';
import {ApiError} from 'client';
import {useEffect, useId, useLayoutEffect, useRef, useState} from 'react';
import type {RefObject} from 'react';
import {FormattedMessage, useIntl} from 'react-intl';

import {Button} from '@mattermost/compass-ui/components/button';

import type {SeriesHandlers} from './handlers';
import {seriesMessages as m} from './messages';
import {BlockingCode, failureCode} from './notice';

type Props = {id: string; handlers: SeriesHandlers; canEdit: boolean; buttonRef?: RefObject<HTMLButtonElement>; onRestore: (exception: SeriesException, revision: number) => void};
export function Exceptions({id, handlers, canEdit, onRestore, buttonRef}: Props) {
    const intl = useIntl();
    const errorID = useId();
    const reloadButton = useRef<HTMLButtonElement>(null);
    const focusReload = useRef(false);
    const errorRef = useRef<HTMLElement>(null);
    const [page, setPage] = useState<SeriesExceptionsPage>();
    const [error, setError] = useState<unknown>();
    const [pending, setPending] = useState(false);
    const active = useRef(true);
    const inFlight = useRef(false);
    useEffect(() => {
        active.current = true;
        return () => {
            active.current = false;
        };
    }, []);
    useLayoutEffect(() => {
        if (error) {
            errorRef.current?.focus();
        } else if (!pending && page && focusReload.current) {
            (buttonRef ?? reloadButton).current?.focus();
            focusReload.current = false;
        }
    }, [error, pending, page, buttonRef]);
    const load = async (more: boolean) => {
        if (inFlight.current || (more && error)) {
            return;
        }
        inFlight.current = true;
        setPending(true);
        setError(undefined);
        if (!more) {
            focusReload.current = Boolean(error);
            setPage(undefined);
        }
        try {
            const next = await handlers.exceptions(id, 50, more ? page?.next_cursor ?? undefined : undefined);
            if (more && page && next.series_revision !== page.series_revision) {
                throw new ApiError(409, 'series_conflict', 'Conflict');
            }
            if (active.current) {
                setPage({...next, exceptions: more && page ? [...page.exceptions, ...next.exceptions] : next.exceptions});
            }
        } catch (err) {
            if (active.current) {
                setError(err);
            }
        } finally {
            inFlight.current = false;
            if (active.current) {
                setPending(false);
            }
        }
    };
    return (
        <section
            aria-label={intl.formatMessage(m.exceptions)}
            aria-busy={pending}
        >
            <Button
                ref={buttonRef ?? reloadButton}
                emphasis='tertiary'
                disabled={pending}
                onClick={() => load(false)}
            >
                {intl.formatMessage(page && !error ? m.restart : m.exceptions)}
            </Button>
            {page && (
                <>
                    {!page.exceptions.length && <p>{intl.formatMessage(m.empty)}</p>}
                    <ul>
                        {page.exceptions.map((exception) => (
                            <li key={exception.occurrence_key}>
                                <p>{intl.formatMessage(m.exception, {key: exception.occurrence_key, kind: intl.formatMessage(exception.kind === 'cancelled' ? m.cancelled : m.override)})}</p>
                                {canEdit && (
                                    <Button
                                        disabled={pending || Boolean(error)}
                                        onClick={() => onRestore(exception, page.series_revision)}
                                    ><FormattedMessage {...m.restore}/></Button>
                                )}
                            </li>
                        ))}
                    </ul>
                    {page.next_cursor !== null && (
                        <Button
                            disabled={pending || Boolean(error)}
                            aria-describedby={error ? errorID : undefined}
                            onClick={() => load(true)}
                        ><FormattedMessage {...m.more}/></Button>
                    )}
                </>
            )}
            {Boolean(error) && (
                <section
                    id={errorID}
                    ref={errorRef}
                    role='alert'
                    tabIndex={-1}
                >
                    {failureCode(error) === 'series_conflict' ? <p><FormattedMessage {...m.exceptionsChanged}/></p> : <BlockingCode code={failureCode(error)}/>}
                    <Button
                        disabled={pending}
                        onClick={() => load(false)}
                    ><FormattedMessage {...m.restart}/></Button>
                </section>
            )}
        </section>
    );
}
