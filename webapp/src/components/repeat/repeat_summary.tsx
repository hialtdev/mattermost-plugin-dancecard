import type {CalendarSeries} from 'calendar/types';
import {FormattedMessage, useIntl} from 'react-intl';
import type {IntlShape} from 'react-intl';

import {repeatMessages as m} from './messages';
import {repeatFromSeries, repeatRule, untilDate, weekdays} from './model';
import type {RepeatValues, Weekday} from './model';

export function weekdayLabel(intl: IntlShape, day: Weekday) {
    return intl.formatDate(new Date(Date.UTC(2026, 0, 5 + weekdays.indexOf(day))), {timeZone: 'UTC', weekday: 'long'});
}

type Props = {repeat: RepeatValues; startDate: string; startTime: string; allDay: boolean; timeZone: string};
export function RepeatSummary({repeat, startDate, startTime, allDay, timeZone}: Props) {
    const intl = useIntl();
    if (repeat.frequency === 'none') {
        return null;
    }
    let summary: string;
    try {
        repeatRule(repeat, {startDate, startTime, allDay, timeZone});
        const interval = Number(repeat.interval);
        let pattern: string;
        if (repeat.frequency === 'DAILY') {
            pattern = intl.formatMessage(m.dailyPattern, {interval});
        } else if (repeat.frequency === 'WEEKLY') {
            pattern = intl.formatMessage(m.weeklyPattern, {interval, days: intl.formatList(weekdays.filter((d) => repeat.weekdays.includes(d)).map((d) => weekdayLabel(intl, d)), {type: 'conjunction'})});
        } else if (repeat.monthly === 'day') {
            pattern = intl.formatMessage(m.monthlyDayPattern, {interval, day: Number(repeat.monthDay)});
        } else {
            pattern = intl.formatMessage(m.monthlyPositionPattern, {interval, position: repeat.position, weekday: weekdayLabel(intl, repeat.weekday)});
        }
        const date = untilDate(repeat, startDate);
        const ending = repeat.end === 'count' ? intl.formatMessage(m.countEnding, {count: Number(repeat.count)}) : intl.formatMessage(m.untilEnding, {date: intl.formatDate(new Date(`${date}T12:00:00Z`), {timeZone: 'UTC', dateStyle: 'long'})});
        summary = allDay ? intl.formatMessage(m.allDaySummary, {pattern, ending}) : intl.formatMessage(m.timedSummary, {pattern, ending, time: intl.formatTime(new Date(`${startDate}T${startTime}:00Z`), {timeZone: 'UTC', hour: 'numeric', minute: '2-digit'}), zone: timeZone});
    } catch {
        summary = intl.formatMessage(m.incomplete);
    }
    return <p aria-live='polite'>{summary}</p>;
}

// The effective occurrence is displayed by EventDetails; this is the original
// series pattern, not an RRULE reconstructed from a moved exception.
export function SeriesRepeatSummary({series}: {series: CalendarSeries}) {
    const repeat = repeatFromSeries(series);
    if (!repeat) {
        return <p><FormattedMessage {...m.unavailable}/></p>;
    }
    const s = series.schedule;
    return (
        <RepeatSummary
            repeat={repeat}
            startDate={s.all_day ? s.start_date : s.start_local.slice(0, 10)}
            startTime={s.all_day ? '' : s.start_local.slice(11, 16)}
            allDay={s.all_day}
            timeZone={s.all_day ? '' : s.time_zone}
        />
    );
}
