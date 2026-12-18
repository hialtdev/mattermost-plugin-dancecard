import {forwardRef} from 'react';
import type {ComponentPropsWithoutRef} from 'react';

import {Combobox as CompassCombobox} from '@mattermost/compass-ui/components/combobox';
import {Select as CompassSelect} from '@mattermost/compass-ui/components/select';

import './dialog_controls.css';

import {useDialogPopupContainer} from './dialog_popups';

// Keep Compass's controls, refs and keyboard handling. Only relocate their
// popups out of the scrolling body when a DialogFrame supplies a container.
export const Select = forwardRef<HTMLButtonElement, ComponentPropsWithoutRef<typeof CompassSelect> & {fitOptions?: boolean}>(({fitOptions, ...props}, ref) => {
    const container = useDialogPopupContainer();
    const select = (
        <CompassSelect
            {...props}
            ref={ref}
            portalContainer={container ?? props.portalContainer}
        />
    );
    if (!fitOptions) {
        return select;
    }
    return (
        <div className='Dancecard-DialogSelect Dancecard-DialogSelect--fit'>
            <span
                className='Dancecard-DialogSelect__measure'
                aria-hidden={true}
            >
                {props.options.map((option) => (
                    <span
                        key={option.value}
                        className='Dancecard-DialogSelect__option'
                    >{option.label}</span>
                ))}
            </span>
            {select}
        </div>
    );
});
Select.displayName = 'DialogSelect';

export const Combobox = forwardRef<HTMLInputElement, ComponentPropsWithoutRef<typeof CompassCombobox>>((props, ref) => {
    const container = useDialogPopupContainer();
    return (
        <CompassCombobox
            {...props}
            ref={ref}
            portalContainer={container ?? props.portalContainer}
        />
    );
});
Combobox.displayName = 'DialogCombobox';
