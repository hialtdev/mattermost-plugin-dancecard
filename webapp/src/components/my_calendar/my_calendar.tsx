import {addCalendar, channelLimit, displayCalendars, eligibleChannels, enabledCalendars, palette} from 'calendar/calendars';
import type {CalendarPreferences} from 'calendar/calendars';
import {calendarClass, CalendarSources} from 'calendar/scope';
import {pageVisibility, selectCalendar} from 'calendar/state';
import {calendarChannelChoices, getCalendar, getCalendarPreferences, saveCalendarPreferences} from 'client';
import {useEffect, useLayoutEffect, useMemo, useState} from 'react';
import {FormattedMessage, useIntl} from 'react-intl';
import {useSelector, useStore} from 'react-redux';

import {Button} from '@mattermost/compass-ui/components/button';
import {Checkbox} from '@mattermost/compass-ui/components/checkbox';
import {Select} from '@mattermost/compass-ui/components/select';
import type {Channel} from '@mattermost/types/channels';
import type {GlobalState} from '@mattermost/types/store';

import {getCurrentTeamId} from 'mattermost-redux/selectors/entities/teams';

import {CalendarContent} from 'components/calendar_page/calendar_page';
import {expandRHS, rhsExpanded} from 'components/calendar_sidebar/host_rhs';

import './my_calendar.css';

export default function MyCalendar() {
    const teamID = useSelector(getCurrentTeamId) ?? '';
    return (
        <TeamCalendar
            key={teamID}
            teamID={teamID}
        />
    );
}
function TeamCalendar({teamID}: {teamID: string}) {
    const store = useStore<GlobalState>();
    const expanded = useSelector(rhsExpanded);
    const intl = useIntl();
    const [preferences, setPreferences] = useState<CalendarPreferences>();
    const [channels, setChannels] = useState<Channel[]>([]);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState(false);
    const [attempt, retry] = useState(0);
    const [candidate, setCandidate] = useState('');
    const invalidation = useSelector((state: GlobalState) => selectCalendar(state).accessRevision);
    useLayoutEffect(() => {
        store.dispatch(pageVisibility(true));
        return () => {
            store.dispatch(pageVisibility(false));
        };
    }, [store]);
    useEffect(() => {
        let active = true;
        setError(false);
        Promise.all([getCalendarPreferences(teamID), calendarChannelChoices(teamID)]).then(([saved, choices]) => {
            if (active) {
                setPreferences(saved);
                setChannels(eligibleChannels(choices, teamID));
            }
        }, () => active && setError(true));
        return () => {
            active = false;
        };
    }, [teamID, attempt, invalidation]);
    const calendars = useMemo(() => (preferences ? displayCalendars(preferences).map((calendar) => ({...calendar, name: channels.find((c) => c.id === calendar.channel_id)?.display_name || calendar.name})) : []), [preferences, channels]);
    const aggregate = useMemo(() => ({teamID, calendars, enabledIDs: preferences ? enabledCalendars(preferences).map((c) => c.id) : []}), [teamID, calendars, preferences]);
    const save = async (next: CalendarPreferences) => {
        setBusy(true);
        setError(false);
        try {
            setPreferences(await saveCalendarPreferences(teamID, next));
        } catch {
            // Retain the last acknowledged choices. Reload resolves stale revisions.
            setError(true);
        } finally {
            setBusy(false);
        }
    };
    const add = async () => {
        if (!preferences || !candidate || busy) {
            return;
        }
        setBusy(true);
        try {
            await save(addCalendar(preferences, await getCalendar(`c:${candidate}`)));
            setCandidate('');
        } catch {
            setError(true);
            setBusy(false);
        }
    };
    const choices = channels.filter((c) => !calendars.some((calendar) => calendar.channel_id === c.id));
    return (
        <CalendarSources.Provider value={calendars}>
            <section className='Dancecard-MyCalendar'>
                {error && (
                    <p role='alert'>
                        <FormattedMessage
                            id='my_calendar.error'
                            defaultMessage='Couldn’t load or save calendars. Try again.'
                        />
                        <Button onClick={() => retry((n) => n + 1)}>
                            <FormattedMessage
                                id='agenda.retry'
                                defaultMessage='Try again'
                            />
                        </Button>
                    </p>
                )}
                {!preferences && !error && (
                    <p role='status'>
                        <FormattedMessage
                            id='agenda.loading'
                            defaultMessage='Loading events…'
                        />
                    </p>
                )}
                {preferences && (
                    <>
                        <CalendarContent
                            myCalendar={aggregate}
                            compact={expanded === false}
                            onExpand={() => expandRHS(store)}
                            canCreate={calendars.some((c) => c.capabilities.create)}
                            readOnly={false}
                        />
                        <fieldset
                            className='Dancecard-MyCalendar__picker'
                            disabled={busy}
                        >
                            <legend>
                                <FormattedMessage
                                    id='my_calendar.calendars'
                                    defaultMessage='Calendars'
                                />
                            </legend>
                            {calendars.map((calendar) => (
                                <div
                                    className={`Dancecard-MyCalendar__row ${calendarClass(calendar.color)}`}
                                    key={calendar.id}
                                >
                                    <Checkbox
                                        checked={aggregate.enabledIDs.includes(calendar.id)}
                                        onChange={(e) => save({...preferences, selections: [...preferences.selections.filter((s) => s.calendar_id !== calendar.id), {calendar_id: calendar.id, enabled: e.target.checked, color: calendar.color}]})}
                                    >{calendar.name}</Checkbox>
                                    {calendar.kind !== 'personal' && (
                                        <Select
                                            label={intl.formatMessage({id: 'my_calendar.color', defaultMessage: 'Color for {name}'}, {name: calendar.name})}
                                            value={calendar.color}
                                            options={palette.map((color) => ({value: color, label: intl.formatMessage({id: `my_calendar.color.${color}`, defaultMessage: color})}))}
                                            onChange={(color) => save({...preferences, selections: [...preferences.selections.filter((s) => s.calendar_id !== calendar.id), {calendar_id: calendar.id, enabled: aggregate.enabledIDs.includes(calendar.id), color: color as typeof calendar.color}]})}
                                        />
                                    )}
                                    {calendar.kind === 'channel' && (
                                        <Button
                                            emphasis='tertiary'
                                            onClick={() => save({...preferences, selections: preferences.selections.filter((s) => s.calendar_id !== calendar.id)})}
                                        >
                                            <FormattedMessage
                                                id='my_calendar.remove'
                                                defaultMessage='Remove {name}'
                                                values={{name: calendar.name}}
                                            />
                                        </Button>
                                    )}
                                </div>
                            ))}
                            {teamID && (
                                <>
                                    <Select
                                        label={intl.formatMessage({id: 'my_calendar.add_channel', defaultMessage: 'Add channel calendar'})}
                                        value={candidate}
                                        options={choices.map((c) => ({value: c.id, label: c.display_name}))}
                                        onChange={setCandidate}
                                        disabled={calendars.filter((c) => c.kind === 'channel').length >= channelLimit}
                                    />
                                    <Button
                                        disabled={!candidate || calendars.filter((c) => c.kind === 'channel').length >= channelLimit}
                                        onClick={add}
                                    >
                                        <FormattedMessage
                                            id='my_calendar.add'
                                            defaultMessage='Add calendar'
                                        />
                                    </Button>
                                    <p>
                                        <FormattedMessage
                                            id='my_calendar.limit'
                                            defaultMessage='Choose up to 10 channel calendars, including calendars switched off.'
                                        />
                                    </p>
                                </>
                            )}
                        </fieldset>
                    </>
                )}
            </section>
        </CalendarSources.Provider>
    );
}
