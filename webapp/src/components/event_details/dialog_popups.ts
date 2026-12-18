import {createContext, useContext} from 'react';

export const DialogPopupContext = createContext<HTMLElement | null>(null);

export function useDialogPopupContainer() {
    return useContext(DialogPopupContext);
}
