import {displayEvent} from 'calendar/time';
import type {CalendarEvent, CalendarSeries} from 'calendar/types';
import {useIntl} from 'react-intl';
import type {IntlShape} from 'react-intl';

import {SeriesRepeatSummary} from 'components/repeat/repeat_summary';

import {seriesMessages as m} from './messages';

function scheduleLabel(series: CalendarSeries, intl: IntlShape): string {
    const s = series.schedule;
    const start = s.all_day ? s.start_date : s.start_local;
    return intl.formatMessage(m.scheduleValue, {start, zone: s.all_day ? intl.formatMessage(m.dates) : s.time_zone, duration: intl.formatNumber(s.all_day ? s.duration_days : s.duration_seconds, {style: 'unit', unit: s.all_day ? 'day' : 'second', unitDisplay: 'long'})});
}
export function LatestValues({before, after, event, latestEvent, zone}: {before: CalendarSeries; after: CalendarSeries; event: CalendarEvent; latestEvent?: CalendarEvent; zone: string}) {
    const intl = useIntl();
    const changes: Array<{field: 'title' | 'description' | 'location' | 'schedule' | 'time'; before: string; after: string}> = (['title', 'description', 'location'] as const).filter((field) => before[field] !== after[field]).map((field) => ({field, before: before[field], after: after[field]}));
    if (JSON.stringify(before.schedule) !== JSON.stringify(after.schedule)) {
        changes.push({field: 'schedule', before: scheduleLabel(before, intl), after: scheduleLabel(after, intl)});
    }
    if (latestEvent) {
        for (const field of ['title', 'description', 'location'] as const) {
            if (event[field] !== latestEvent[field] && !changes.some((change) => change.field === field && change.after === latestEvent[field])) {
                changes.push({field, before: event[field], after: latestEvent[field]});
            }
        }
        const a = displayEvent(event, zone, intl.locale);
        const b = displayEvent(latestEvent, zone, intl.locale);
        if (a.start !== b.start || a.end !== b.end) {
            changes.push({field: 'time', before: `${a.start} – ${a.end}`, after: `${b.start} – ${b.end}`});
        }
    }
    return (
        <section aria-label={intl.formatMessage(m.latest)}>
            <p>{intl.formatMessage(m.latestRevision, {revision: after.revision})}</p>
            {changes.length > 0 && <ul>{changes.map((change) => <li key={`${change.field}:${change.after}`}>{intl.formatMessage(m.difference, {field: intl.formatMessage(m[change.field]), before: change.before, after: change.after})}</li>)}</ul>}
            {before.rrule !== after.rrule && (
                <section>
                    <h3>{intl.formatMessage(m.rule)}</h3>
                    <h4>{intl.formatMessage(m.before)}</h4>
                    <SeriesRepeatSummary series={before}/>
                    <h4>{intl.formatMessage(m.after)}</h4>
                    <SeriesRepeatSummary series={after}/>
                </section>
            )}
            {!changes.length && before.rrule === after.rrule && <p>{intl.formatMessage(m.noDifferences)}</p>}
        </section>
    );
}
