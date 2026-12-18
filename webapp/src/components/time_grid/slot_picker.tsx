import {addDays} from 'calendar/time';
import {useMemo, useState} from 'react';
import {FormattedMessage, useIntl} from 'react-intl';

import {Button} from '@mattermost/compass-ui/components/button';
import {Select} from '@mattermost/compass-ui/components/select';

import {dateForLabel} from 'components/agenda/model';

import {daySlots, timedSlot} from './slots';
import type {CreationSlot} from './slots';

export function SlotPicker({
    start,
    end,
    anchor,
    zone,
    onCreate,
}: {
    start: string;
    anchor?: string;
    end: string;
    zone: string;
    onCreate: (slot: CreationSlot) => void;
}) {
    const intl = useIntl();
    const [chosenDate, chooseDate] = useState(anchor ?? start);
    const date = chosenDate >= start && chosenDate < end ? chosenDate : start;
    const slots = useMemo(() => daySlots(date, zone), [date, zone]);
    const [chosenTime, chooseTime] = useState('');
    const value =
        chosenTime === 'all-day' ||
        slots.some((instant) => String(instant) === chosenTime) ?
            chosenTime :
            String(slots[0] ?? '');
    const dates = [];
    for (let day = start; day < end; day = addDays(day, 1)) {
        dates.push({
            value: day,
            label: intl.formatDate(dateForLabel(day), {
                timeZone: 'UTC',
                weekday: 'short',
                month: 'short',
                day: 'numeric',
            }),
        });
    }
    return (
        <div
            className='Dancecard-TimeGrid__picker'
            role='group'
            aria-label={intl.formatMessage({
                id: 'calendar.choose_slot',
                defaultMessage: 'Choose a time slot',
            })}
        >
            <Select
                className='Dancecard-TimeGrid__select'
                label={
                    <span className='Dancecard-TimeGrid__label'>
                        <FormattedMessage
                            id='calendar.slot_date'
                            defaultMessage='Date'
                        />
                    </span>
                }
                listboxLabel={intl.formatMessage({
                    id: 'calendar.slot_date',
                    defaultMessage: 'Date',
                })}
                options={dates}
                value={date}
                onChange={(next) => {
                    chooseDate(next);
                    chooseTime('');
                }}
            />
            <Select
                className='Dancecard-TimeGrid__select'
                label={
                    <span className='Dancecard-TimeGrid__label'>
                        <FormattedMessage
                            id='calendar.slot_time'
                            defaultMessage='Time'
                        />
                    </span>
                }
                listboxLabel={intl.formatMessage({
                    id: 'calendar.slot_time',
                    defaultMessage: 'Time',
                })}
                options={[
                    {
                        value: 'all-day',
                        label: intl.formatMessage({
                            id: 'agenda.all_day',
                            defaultMessage: 'All day',
                        }),
                    },
                    ...slots.map((instant) => ({
                        value: String(instant),
                        label: intl.formatTime(instant, {
                            timeZone: zone,
                            hour: 'numeric',
                            minute: '2-digit',
                            timeZoneName: 'shortOffset',
                        }),
                    })),
                ]}
                value={value}
                onChange={chooseTime}
                disabled={!slots.length}
            />
            <Button
                onClick={() =>
                    onCreate(
                        value === 'all-day' ?
                            {all_day: true, start_date: date} :
                            timedSlot(Number(value), zone),
                    )
                }
                disabled={!slots.length}
            >
                <FormattedMessage
                    id='calendar.add_at_time'
                    defaultMessage='Add at selected time'
                />
            </Button>
        </div>
    );
}
