// In-memory adapter for UI exploration. This is not an authorization boundary.
// A future HTTP adapter will call the plugin service; the server enforces access.
import { sampleEvents, toInstant } from './model.mjs';
export function createMockCalendarClient() {
    let events = sampleEvents();
    let scenario = { readOnly: false, empty: false, loadError: false };
    function writable() {
        if (scenario.readOnly) throw new Error('This calendar is read-only.');
    }
    return {
        configure(options) {
            scenario = { ...scenario, ...options };
        },
        reset() {
            events = sampleEvents();
            scenario = { readOnly: false, empty: false, loadError: false };
        },
        async listEvents({ channelId, startDate, endDate, timeZone }) {
            if (scenario.loadError) throw new Error('We couldn’t load this calendar.');
            if (scenario.empty) return [];
            const start = toInstant(startDate, '00:00', timeZone);
            const end = toInstant(endDate, '00:00', timeZone);
            return structuredClone(
                events.filter(
                    (event) =>
                        event.channel === channelId &&
                        (event.allDay
                            ? event.start < endDate && event.end > startDate
                            : Date.parse(event.start) < Date.parse(end) &&
                              Date.parse(event.end) > Date.parse(start)),
                ),
            );
        },
        async createEvent(input) {
            writable();
            const event = { ...structuredClone(input), id: crypto.randomUUID(), creator: 'Robert Glasser' };
            events.push(event);
            scenario.empty = false;
            return structuredClone(event);
        },
        async updateEvent(id, input) {
            writable();
            const index = events.findIndex((event) => event.id === id);
            if (index < 0) throw new Error('This event is no longer available.');
            events[index] = {
                ...events[index],
                ...structuredClone(input),
                id,
                creator: events[index].creator,
            };
            return structuredClone(events[index]);
        },
        async deleteEvent(id) {
            writable();
            const index = events.findIndex((event) => event.id === id);
            if (index < 0) throw new Error('This event is no longer available.');
            events.splice(index, 1);
        },
    };
}
