import {addDays, localDate, startOfDate} from 'calendar/time';
import {useEffect, useReducer} from 'react';

// No polling requests: refresh the anchor at viewer-local midnight or when the
// browser regains focus after sleep. DST changes the length of this timer.
export function useToday(zone: string) {
    const [, tick] = useReducer((value: number) => value + 1, 0);
    const today = localDate(Date.now(), zone);
    useEffect(() => {
        const update = () => tick();
        const timer = window.setTimeout(update, Math.max(1, startOfDate(addDays(today, 1), zone) - Date.now()));
        window.addEventListener('focus', update);
        document.addEventListener('visibilitychange', update);
        return () => {
            window.clearTimeout(timer);
            window.removeEventListener('focus', update);
            document.removeEventListener('visibilitychange', update);
        };
    }, [today, zone]);
    return today;
}
