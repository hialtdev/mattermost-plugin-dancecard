import {useId, useRef} from 'react';
import {useIntl} from 'react-intl';

import {Checkbox} from '@mattermost/compass-ui/components/checkbox';
import {TextInput} from '@mattermost/compass-ui/components/text-input';

import {Select} from 'components/event_details/dialog_controls';
import type {FormValues} from 'components/event_form/model';

import {repeatMessages as m} from './messages';
import {newRepeat, untilDate, weekdays} from './model';
import type {RepeatField, RepeatValues} from './model';
import {RepeatSummary, weekdayLabel} from './repeat_summary';

import './repeat.css';

type Props = {
    value: RepeatValues;
    onChange: (value: RepeatValues) => void;
    form: FormValues;
    portalContainer: HTMLElement | null;
    error?: RepeatField;
    errorSummaryId?: string;
    disabled?: boolean;
    allowNone?: boolean;
};
export function RepeatControls({value, onChange, form, portalContainer, error, errorSummaryId, disabled = false, allowNone = true}: Props) {
    const intl = useIntl();
    const localErrorID = useId();
    const errorID = errorSummaryId ?? localErrorID;
    const helpID = useId();
    const initialized = useRef(value.frequency !== 'none');
    const set = (patch: Partial<RepeatValues>) => onChange({...value, ...patch});
    const chooseFrequency = (frequency: RepeatValues['frequency']) => {
        if (!initialized.current && frequency !== 'none') {
            initialized.current = true;
            onChange({...newRepeat(form.startDate), frequency});
        } else {
            set({frequency});
        }
    };
    const message = (key: keyof typeof m) => intl.formatMessage(m[key]);
    const options = (keys: Array<keyof typeof m>) => keys.map((key) => ({value: key, label: message(key)}));
    const props = (field: RepeatField) => ({invalid: error === field, 'aria-describedby': error === field ? errorID : undefined});
    const frequencies = [
        ...(allowNone ? [{value: 'none', label: message('none')}] : []), {value: 'DAILY', label: message('daily')},
        {value: 'WEEKLY', label: message('weekly')}, {value: 'MONTHLY', label: message('monthly')},
    ];
    const positions = ['1', '2', '3', '4', '-1'].map((position, index) => ({value: position, label: message((['first', 'second', 'third', 'fourth', 'last'] as const)[index])}));
    return (
        <div className='Dancecard-Repeat'>
            <Select
                disabled={disabled}
                label={message('frequency')}
                portalContainer={portalContainer}
                value={value.frequency}
                onChange={(frequency) => chooseFrequency(frequency as RepeatValues['frequency'])}
                options={frequencies}
            />
            {value.frequency !== 'none' && (
                <fieldset
                    className='Dancecard-Repeat__fields'
                    disabled={disabled}
                    aria-describedby={helpID}
                >
                    <legend>{message('settings')}</legend>
                    {error && !errorSummaryId && (
                        <p
                            id={errorID}
                            role='alert'
                        >{message(`${error}Error` as keyof typeof m)}</p>
                    )}
                    <div data-repeat-field='interval'>
                        <TextInput
                            type='number'
                            min={1}
                            max={366}
                            label={message('interval')}
                            value={value.interval}
                            onChange={(e) => set({interval: e.target.value})}
                            {...props('interval')}
                        />
                        <p className='Dancecard-Repeat__help'>{message('intervalHelp')}</p>
                    </div>
                    {value.frequency === 'WEEKLY' && (
                        <fieldset
                            className='Dancecard-Repeat__fields'
                            data-repeat-field='weekdays'
                            aria-describedby={error === 'weekdays' ? errorID : undefined}
                        >
                            <legend>{message('weekdays')}</legend>
                            <div className='Dancecard-Repeat__weekdays'>
                                {weekdays.map((day) => (
                                    <Checkbox
                                        key={day}
                                        checked={value.weekdays.includes(day)}
                                        onChange={(e) => set({weekdays: e.target.checked ? [...value.weekdays, day] : value.weekdays.filter((d) => d !== day)})}
                                        {...props('weekdays')}
                                    >
                                        {weekdayLabel(intl, day)}
                                    </Checkbox>
                                ))}
                            </div>
                        </fieldset>
                    )}
                    {value.frequency === 'MONTHLY' && (
                        <fieldset
                            className='Dancecard-Repeat__fields'
                            data-repeat-field='monthly'
                            aria-describedby={error === 'monthly' ? errorID : undefined}
                        >
                            <legend>{message('monthlyMode')}</legend>
                            <Select
                                label={message('monthlyMode')}
                                portalContainer={portalContainer}
                                value={value.monthly}
                                options={[{value: 'day', label: message('dayMode')}, {value: 'position', label: message('positionMode')}]}
                                onChange={(monthly) => set({monthly: monthly as 'day' | 'position'})}
                                invalid={error === 'monthly'}
                            />
                            {value.monthly === 'day' && (
                                <TextInput
                                    type='number'
                                    min={1}
                                    max={31}
                                    label={message('monthDay')}
                                    value={value.monthDay}
                                    onChange={(e) => set({monthDay: e.target.value})}
                                    {...props('monthly')}
                                />
                            )}
                            {value.monthly === 'position' && (
                                <div className='Dancecard-Repeat__row'>
                                    <Select
                                        label={message('position')}
                                        portalContainer={portalContainer}
                                        value={value.position}
                                        options={positions}
                                        onChange={(position) => set({position})}
                                    />
                                    <Select
                                        label={message('weekday')}
                                        portalContainer={portalContainer}
                                        value={value.weekday}
                                        options={weekdays.map((day) => ({value: day, label: weekdayLabel(intl, day)}))}
                                        onChange={(weekday) => set({weekday: weekday as RepeatValues['weekday']})}
                                    />
                                </div>
                            )}
                            <p className='Dancecard-Repeat__help'>{message('monthHelp')}</p>
                        </fieldset>
                    )}
                    <Select
                        label={message('end')}
                        portalContainer={portalContainer}
                        value={value.end}
                        options={options(['until', 'count'])}
                        onChange={(end) => set({end: end as 'until' | 'count'})}
                    />
                    {value.end === 'until' && (
                        <div data-repeat-field='until'>
                            <TextInput
                                type='date'
                                label={message('untilDate')}
                                value={untilDate(value, form.startDate)}
                                onChange={(e) => set({until: e.target.value})}
                                {...props('until')}
                            />
                        </div>
                    )}
                    {value.end === 'count' && (
                        <div data-repeat-field='count'>
                            <TextInput
                                type='number'
                                min={1}
                                max={1000}
                                label={message('countValue')}
                                value={value.count}
                                onChange={(e) => set({count: e.target.value})}
                                {...props('count')}
                            />
                        </div>
                    )}
                    <p
                        id={helpID}
                        className='Dancecard-Repeat__help'
                    >{message('endHelp')}</p>
                    <RepeatSummary
                        repeat={value}
                        {...form}
                    />
                </fieldset>
            )}
        </div>
    );
}
