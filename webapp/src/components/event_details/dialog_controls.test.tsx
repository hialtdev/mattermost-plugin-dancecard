import {render, screen, waitFor, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {createRef, useState} from 'react';
import {IntlProvider} from 'react-intl';

import {Modal} from '@mattermost/compass-ui/components/modal';

import {Combobox, Select} from './dialog_controls';
import {DialogFrame} from './dialog_frame';

const options = [{value: 'a', label: 'Alpha'}, {value: 'b', label: 'Beta'}];
const selectRef = createRef<HTMLButtonElement>();
const comboRef = createRef<HTMLInputElement>();
function Controls() {
    const [value, setValue] = useState('a');
    return (
        <section
            role='region'
            aria-label='Form fields'
        >
            <Select
                ref={selectRef}
                label='Repeat'
                options={options}
                value={value}
                onChange={setValue}
            />
            <Combobox
                ref={comboRef}
                label='Time zone'
                options={options}
            />
        </section>
    );
}
function setup() {
    const onClose = jest.fn();
    render(
        <IntlProvider locale='en'>
            <DialogFrame onClose={onClose}>
                <Modal
                    title='Event'
                    onClose={onClose}
                    closeOnEscape={false}
                >
                    <Controls/>
                </Modal>
            </DialogFrame>
        </IntlProvider>,
    );
    return {onClose};
}

test('Select options stay inside the Modal focus boundary and outside its scrolling form body', async () => {
    const {onClose} = setup();
    const control = screen.getByRole('combobox', {name: 'Repeat'});
    await userEvent.click(control);
    const list = screen.getByRole('listbox', {name: 'Repeat'});
    expect(screen.getByRole('dialog')).toContainElement(list);
    expect(screen.getByRole('region', {name: 'Form fields'})).not.toContainElement(list);
    await userEvent.click(within(list).getByRole('option', {name: 'Beta'}));
    expect(control).toHaveTextContent('Beta');
    expect(selectRef.current).toHaveFocus();
    await userEvent.keyboard('{ArrowDown}{Escape}');
    await waitFor(() => expect(screen.queryByRole('listbox')).not.toBeInTheDocument());
    expect(onClose).not.toHaveBeenCalled();
});

test('Combobox options share the safe portal and retain input focus and Escape handling', async () => {
    const {onClose} = setup();
    const control = screen.getByRole('combobox', {name: 'Time zone'});
    await userEvent.type(control, 'Be');
    const list = screen.getByRole('listbox');
    expect(screen.getByRole('dialog')).toContainElement(list);
    expect(screen.getByRole('region', {name: 'Form fields'})).not.toContainElement(list);
    expect(within(list).getByRole('option', {name: 'Beta'})).toBeVisible();
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('listbox')).not.toBeInTheDocument());
    expect(comboRef.current).toHaveFocus();
    expect(onClose).not.toHaveBeenCalled();
});

test('controls outside a calendar dialog preserve their supplied popup container', async () => {
    const host = document.createElement('div');
    document.body.append(host);
    const view = render(
        <Select
            label='Standalone'
            options={options}
            portalContainer={host}
        />,
    );
    await userEvent.click(screen.getByRole('combobox', {name: 'Standalone'}));
    expect(host).toContainElement(screen.getByRole('listbox'));
    view.unmount();
    host.remove();
});

test('focus the host moves outside an open dialog comes back to where it was', async () => {
    const outside = document.createElement('button');
    outside.textContent = 'Collapse the right sidebar';
    document.body.appendChild(outside);
    setup();
    const control = screen.getByRole('combobox', {name: 'Time zone'});
    control.focus();
    expect(control).toHaveFocus();
    outside.focus();
    expect(control).toHaveFocus();
    outside.remove();
});
