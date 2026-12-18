import {useCalendarClient} from 'calendar/scope';
import {useEffect, useState} from 'react';
import {FormattedMessage, useIntl} from 'react-intl';

import type {ComboboxOption} from '@mattermost/compass-ui/components/combobox';

import {Combobox} from 'components/event_details/dialog_controls';

import {attendeeMessages as m} from './messages';

// 11.7 publishes no user-picker component. Use host member search with Compass.
export function InvitePicker({channelID, label, selected, onChange, disabled, invited}: {
    channelID: string;
    label?: string;
    selected: string[];
    onChange: (ids: string[]) => void;
    disabled: boolean;
    invited: string[];
}) {
    const {searchInvitees} = useCalendarClient();
    const intl = useIntl();
    const [query, setQuery] = useState('');
    const [options, setOptions] = useState<ComboboxOption[]>([]);
    const [known, setKnown] = useState<Record<string, ComboboxOption>>({});
    const [loading, setLoading] = useState(false);
    const [failed, setFailed] = useState(false);
    useEffect(() => {
        let active = true;
        setOptions([]);
        setFailed(false);
        if (disabled) {
            return undefined;
        }
        setLoading(true);
        const timer = setTimeout(() => {
            searchInvitees(channelID, query).then((users) => {
                if (active) {
                    const next = users.filter((u) => !u.delete_at && !invited.includes(u.id)).map((u) => ({value: u.id, label: u.username}));
                    setOptions(next);
                    setKnown((prev) => ({...prev, ...Object.fromEntries(next.map((o) => [o.value, o]))}));
                    setLoading(false);
                }
            }, () => {
                if (active) {
                    setFailed(true);
                    setLoading(false);
                }
            });
        }, 200);
        return () => {
            active = false;
            clearTimeout(timer);
        };
    }, [channelID, query, disabled, invited, searchInvitees]);
    return (
        <>
            <Combobox
                multiple={true}
                label={label ?? intl.formatMessage(m.picker)}
                value={selected}
                options={options.map((o) => ({...o, disabled: selected.length >= 50 && !selected.includes(o.value)}))}
                selectedOptions={selected.map((id) => known[id] ?? {value: id, label: id})}
                inputValue={query}
                onInputChange={setQuery}
                onChange={(value) => onChange(Array.isArray(value) ? value : [])}
                filter={false}
                loading={loading}
                loadingMessage={<FormattedMessage {...m.loading}/>}
                emptyMessage={<FormattedMessage {...m.noResults}/>}
                disabled={disabled}
            />
            {failed && <p role='alert'><FormattedMessage {...m.failed}/>
            </p>}
        </>
    );
}
