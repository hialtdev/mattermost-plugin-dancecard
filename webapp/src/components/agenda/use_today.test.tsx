import {act, fireEvent, renderHook} from '@testing-library/react';

import {useToday} from './use_today';

beforeEach(() => jest.useFakeTimers());
afterEach(() => jest.useRealTimers());

test.each([
    ['2026-03-08T07:59:59Z', '2026-03-08', 23, '2026-03-09'],
    ['2026-11-01T06:59:59Z', '2026-11-01', 25, '2026-11-02'],
])('midnight timer follows DST from %s', (now, today, hours, tomorrow) => {
    jest.setSystemTime(new Date(now));
    const {result, unmount} = renderHook(() => useToday('America/Los_Angeles'));
    act(() => jest.advanceTimersByTime(1000));
    expect(result.current).toBe(today);
    act(() => jest.advanceTimersByTime(hours * 3600000));
    expect(result.current).toBe(tomorrow);
    unmount();
    expect(jest.getTimerCount()).toBe(0);
});

test('focus/visibility after sleep and zone changes refresh the anchor', () => {
    jest.setSystemTime(new Date('2026-11-24T18:00:00Z'));
    const {result, rerender} = renderHook(({zone}) => useToday(zone), {initialProps: {zone: 'America/Los_Angeles'}});
    expect(result.current).toBe('2026-11-24');
    jest.setSystemTime(new Date('2026-11-25T18:00:00Z'));
    fireEvent.focus(window);
    expect(result.current).toBe('2026-11-25');
    jest.setSystemTime(new Date('2026-11-26T18:00:00Z'));
    act(() => document.dispatchEvent(new Event('visibilitychange')));
    expect(result.current).toBe('2026-11-26');
    rerender({zone: 'Asia/Tokyo'});
    expect(result.current).toBe('2026-11-27');
});
