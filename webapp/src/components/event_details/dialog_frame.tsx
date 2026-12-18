import {useLayoutEffect, useRef, useState} from 'react';
import type {ReactNode} from 'react';
import {createPortal} from 'react-dom';

import {DialogPopupContext} from './dialog_popups';

import './dialog_frame.css';

// Compass Modal owns focus but leaves the portal and backdrop to the host.
// This frame supplies them for the calendar's dialogs, and closes them on
// Escape: Compass listens on document, but Mattermost marks every Escape as
// handled on its way up through body, so Compass's listener ignores it. The
// frame sees the key first, which is also before React dispatches inner
// widgets' onKeyDown at body, so it can't wait for them to mark the key
// handled. Instead it leaves Escape to a focused widget whose popup is open
// (aria-expanded), such as the time zone combobox, and to any native listener
// that already handled it. Pass closeOnEscape={false} to the Modal inside.
export function DialogFrame({children, onClose}: {children: ReactNode; onClose: () => void}) {
    const frame = useRef<HTMLDivElement>(null);
    const [dialog, setDialog] = useState<HTMLElement | null>(null);
    const [popupContainer, setPopupContainer] = useState<HTMLDivElement | null>(null);
    const close = useRef(onClose);
    close.current = onClose;
    useLayoutEffect(() => {
        const root = frame.current!;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || event.defaultPrevented) {
                return;
            }
            const target = event.target instanceof Element ? event.target : null;
            if (target?.closest('[aria-expanded="true"]')) {
                return;
            }
            event.preventDefault();
            close.current();
        };
        root.addEventListener('keydown', onKeyDown);

        // The dialogs are aria-modal, but Compass doesn't stop focus leaving
        // them. The host does move it: opening the calendar from a link, such
        // as /letsdance add's create link, expands the RHS and focuses its
        // collapse button after the form has focused its title (R-UI-10).
        let inside: HTMLElement | null = null;
        const onFocusIn = (event: FocusEvent) => {
            const target = event.target instanceof HTMLElement ? event.target : null;
            if (!target) {
                return;
            }
            if (root.contains(target)) {
                inside = target;
                return;
            }
            const modal = root.querySelector<HTMLElement>('[role="dialog"]');
            if (modal) {
                (inside?.isConnected && root.contains(inside) ? inside : modal).focus();
            }
        };
        document.addEventListener('focusin', onFocusIn);

        const managed = new WeakSet<Element>();
        const nameRegions = () => {
            setDialog(root.querySelector<HTMLElement>('[role="dialog"]'));

            // Modal and Combobox both use SimpleBar's English default region
            // name, without exposing an inner-region label prop. Adapt only
            // those defaults, within our frame, using existing translated names.
            root.querySelectorAll('[role="region"]').forEach((region) => {
                if (!managed.has(region) && region.getAttribute('aria-label') !== 'scrollable content') {
                    return;
                }
                managed.add(region);
                const list = [...region.querySelectorAll('[role="listbox"]')].find((node) => node.closest('[role="region"]') === region);

                const labelledBy = list?.getAttribute('aria-labelledby') ?? (list ? undefined : region.closest('[role="dialog"]')?.getAttribute('aria-labelledby'));
                const label = list?.getAttribute('aria-label');
                if (labelledBy) {
                    if (region.getAttribute('aria-labelledby') !== labelledBy) {
                        region.setAttribute('aria-labelledby', labelledBy);
                    }
                    region.removeAttribute('aria-label');
                } else if (label) {
                    if (region.getAttribute('aria-label') !== label) {
                        region.setAttribute('aria-label', label);
                    }
                    region.removeAttribute('aria-labelledby');
                }
            });
        };
        nameRegions();
        const observer = new MutationObserver(nameRegions);
        observer.observe(root, {childList: true, characterData: true, subtree: true, attributes: true, attributeFilter: ['aria-label', 'aria-labelledby']});
        return () => {
            root.removeEventListener('keydown', onKeyDown);
            document.removeEventListener('focusin', onFocusIn);
            observer.disconnect();
        };
    }, []);
    return createPortal(
        <DialogPopupContext.Provider value={popupContainer}>
            <div
                ref={frame}
                className='Dancecard-DialogFrame'
            >
                {children}
                {dialog && createPortal(
                    <div
                        ref={setPopupContainer}
                        className='Dancecard-DialogFrame__popups'
                    />,
                    dialog,
                )}
            </div>
        </DialogPopupContext.Provider>,
        document.body,
    );
}
