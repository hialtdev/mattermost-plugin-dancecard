import type {IntlShape} from 'react-intl';

import {reminderMessages as m} from './messages';

export function offsetLabel(intl: IntlShape, minutes?: number, days?: number, short = false) {
    if (days !== undefined) {
        return intl.formatMessage(short ? m.daysShort : m.days, {count: days});
    }
    if (minutes && minutes % 1440 === 0) {
        return intl.formatMessage(m.daysBefore, {count: minutes / 1440});
    }
    if (minutes && minutes % 60 === 0) {
        return intl.formatMessage(m.hours, {count: minutes / 60});
    }
    return intl.formatMessage(short ? m.minutesShort : m.minutes, {count: minutes});
}
