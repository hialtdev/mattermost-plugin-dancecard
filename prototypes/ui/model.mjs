// Prototype-only data and date helpers; not a proposed API or persistence model.
export const REFERENCE_DATE = '2026-11-24';
export const channels = [
    {
        id: 'engineering',
        name: 'Engineering',
        description: 'Planning, reviews, and the space between shipping.',
    },
    { id: 'operations', name: 'Operations', description: 'Keep the team aligned on what’s coming next.' },
    { id: 'town-square', name: 'Town Square', description: 'The moments that bring everyone together.' },
];
export function addDays(date, count) {
    const value = new Date(`${date}T12:00:00Z`);
    value.setUTCDate(value.getUTCDate() + count);
    return value.toISOString().slice(0, 10);
}
export function dateParts(instant, zone) {
    return Object.fromEntries(
        new Intl.DateTimeFormat('en-CA', {
            timeZone: zone,
            year: 'numeric',
            month: '2-digit',
            day: '2-digit',
            hour: '2-digit',
            minute: '2-digit',
            hourCycle: 'h23',
        })
            .formatToParts(new Date(instant))
            .filter((p) => p.type !== 'literal')
            .map((p) => [p.type, p.value]),
    );
}
export function localDate(instant, zone) {
    const p = dateParts(instant, zone);
    return `${p.year}-${p.month}-${p.day}`;
}
export function localTime(instant, zone) {
    const p = dateParts(instant, zone);
    return `${p.hour}:${p.minute}`;
}
export function toInstant(date, time, zone) {
    const target = new Date(`${date}T${time}:00Z`).getTime();
    let candidate = target;
    for (let i = 0; i < 4; i++) {
        const p = dateParts(candidate, zone);
        const wall = Date.UTC(+p.year, +p.month - 1, +p.day, +p.hour, +p.minute);
        candidate += target - wall;
    }
    if (localDate(candidate, zone) !== date || localTime(candidate, zone) !== time)
        throw new Error('That local time does not exist because the clocks change. Choose another time.');
    return new Date(candidate).toISOString();
}
export function occursOn(event, date, zone) {
    if (event.allDay) return event.start <= date && date < event.end;
    return (
        Date.parse(event.start) < Date.parse(toInstant(addDays(date, 1), '00:00', zone)) &&
        Date.parse(event.end) > Date.parse(toInstant(date, '00:00', zone))
    );
}
export function sampleEvents() {
    const timed = (
        id,
        title,
        date,
        time,
        minutes,
        location = '',
        description = '',
        channel = 'engineering',
    ) => {
        const start = toInstant(date, time, 'America/Denver');
        return {
            id,
            title,
            channel,
            start,
            end: new Date(new Date(start).getTime() + minutes * 60000).toISOString(),
            allDay: false,
            zone: 'America/Denver',
            location,
            description,
            creator: 'Robert Glasser',
        };
    };
    return [
        timed('planning', 'Sprint planning', '2026-11-02', '09:30', 60, 'Conference room A'),
        timed('design-review', 'Design review', '2026-11-05', '13:00', 60, 'Design studio'),
        timed('retro', 'Team retrospective', '2026-11-13', '14:00', 45, 'Conference room A'),
        timed('architecture', 'Architecture sync', '2026-11-18', '10:00', 60, 'Engineering room'),
        timed(
            'standup',
            'Engineering standup',
            REFERENCE_DATE,
            '09:00',
            30,
            'Engineering room',
            'A quick look at what’s moving, what’s blocked, and where we can help each other.',
        ),
        timed(
            'dancecard-review',
            'Dancecard · design walkthrough',
            REFERENCE_DATE,
            '10:00',
            60,
            'Design studio',
            'Walk through the calendar together. Bring the awkward cases: all-day events, busy weeks, and last-minute changes.',
        ),
        timed(
            'pairing',
            'API pairing session',
            REFERENCE_DATE,
            '10:30',
            60,
            'Focus room 2',
            'Pair on the first event endpoint and agree on the smallest useful contract.',
        ),
        timed('lunch', 'Team lunch', REFERENCE_DATE, '12:00', 60, 'The kitchen'),
        timed(
            'review',
            'Release readiness',
            '2026-11-25',
            '14:00',
            45,
            'Conference room A',
            'Review the checklist and call out anything that needs more time.',
        ),
        {
            id: 'freeze',
            channel: 'engineering',
            title: 'Release freeze',
            start: '2026-11-25',
            end: '2026-11-28',
            allDay: true,
            zone: 'America/Denver',
            location: '',
            description: 'Only approved fixes during the release window.',
            creator: 'Maya Chen',
        },
        timed('demo', 'Show & tell', '2026-11-30', '15:00', 60, 'Town hall'),
        timed(
            'ops-handoff',
            'Operations handoff',
            REFERENCE_DATE,
            '08:30',
            30,
            'Operations room',
            'Review open incidents and the coverage plan.',
            'operations',
        ),
        timed(
            'maintenance',
            'Maintenance planning',
            '2026-11-25',
            '11:00',
            60,
            'Operations room',
            '',
            'operations',
        ),
        timed(
            'all-hands',
            'November all-hands',
            REFERENCE_DATE,
            '13:00',
            60,
            'Town hall',
            'Team updates, milestones, and questions.',
            'town-square',
        ),
    ];
}
