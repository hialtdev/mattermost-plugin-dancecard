import { REFERENCE_DATE, channels, addDays, localDate, localTime, toInstant, occursOn } from './model.mjs';
import { createMockCalendarClient } from './data.mjs';
const client = createMockCalendarClient();
const $ = (id) => document.getElementById(id);
const escape = (value) =>
    String(value ?? '').replace(
        /[&<>"']/g,
        (char) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[char],
    );
const calendarIcon =
    '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="5" width="18" height="16" rx="3"/><path d="M7 3v4m10-4v4M3 11h18"/></svg>';
const pinIcon =
    '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M19 10c0 5-7 11-7 11S5 15 5 10a7 7 0 1 1 14 0Z"/><circle cx="12" cy="10" r="2.5"/></svg>';
const state = {
    channel: 'engineering',
    anchor: REFERENCE_DATE,
    zone: 'America/Denver',
    view: window.matchMedia('(max-width:760px)').matches ? 'agenda' : 'month',
    events: [],
    readonly: false,
    empty: false,
    error: false,
    editing: null,
    selected: null,
};
let toastTimer;
let requestSequence = 0;
const dateLabel = (date, options = {}) =>
    new Intl.DateTimeFormat('en-US', { timeZone: 'UTC', month: 'long', day: 'numeric', ...options }).format(
        new Date(`${date}T12:00:00Z`),
    );
const timeLabel = (instant) =>
    new Intl.DateTimeFormat('en-US', { timeZone: state.zone, hour: 'numeric', minute: '2-digit' }).format(
        new Date(instant),
    );
const channel = () => channels.find((c) => c.id === state.channel);
const eventsOn = (date) =>
    state.events
        .filter((e) => occursOn(e, date, state.zone))
        .sort((a, b) => Number(b.allDay) - Number(a.allDay) || a.start.localeCompare(b.start));
function toast(message) {
    clearTimeout(toastTimer);
    $('toast').textContent = message;
    $('toast').hidden = false;
    toastTimer = setTimeout(() => {
        $('toast').hidden = true;
    }, 3500);
}
async function render() {
    const request = ++requestSequence;
    $('channels').innerHTML = channels
        .map(
            (c) =>
                `<button class="channel-button ${c.id === state.channel ? 'active' : ''}" data-channel="${c.id}" aria-current="${c.id === state.channel ? 'page' : 'false'}"><span class="channel-hash" aria-hidden="true">#</span>${c.name}</button>`,
        )
        .join('');
    $('channel-heading').textContent = `# ${channel().name}`;
    $('channel-description').textContent = channel().description;
    $('channel-access').textContent = state.readonly ? 'Read-only calendar' : 'Shared with channel members';
    $('new-event').hidden = state.readonly;
    $('month-view').setAttribute('aria-pressed', String(state.view === 'month'));
    $('agenda-view').setAttribute('aria-pressed', String(state.view === 'agenda'));
    $('previous').setAttribute('aria-label', state.view === 'month' ? 'Previous month' : 'Previous 14 days');
    $('next').setAttribute('aria-label', state.view === 'month' ? 'Next month' : 'Next 14 days');
    $('range-label').textContent =
        state.view === 'month'
            ? dateLabel(state.anchor, { day: undefined, year: 'numeric' })
            : `${dateLabel(state.anchor, { month: 'short' })} – ${dateLabel(addDays(state.anchor, 13), { month: 'short' })}`;
    const first = state.anchor.slice(0, 7) + '-01';
    const startDate =
        state.view === 'month' ? addDays(first, -new Date(`${first}T12:00Z`).getUTCDay()) : state.anchor;
    const endDate = addDays(startDate, state.view === 'month' ? 42 : 14);
    $('calendar-content').innerHTML =
        '<section class="loading-state" role="status">Loading calendar…</section>';
    try {
        const events = await client.listEvents({
            channelId: state.channel,
            startDate,
            endDate,
            timeZone: state.zone,
        });
        if (request !== requestSequence) return;
        state.events = events;
        if (state.view === 'month') renderMonth();
        else renderAgenda();
        $('calendar-summary').textContent =
            `${events.length} events in view · ${state.zone.replaceAll('_', ' ')}`;
    } catch (error) {
        if (request !== requestSequence) return;
        $('calendar-content').innerHTML =
            `<section class="empty-state" aria-labelledby="error-title"><span class="empty-icon" aria-hidden="true">!</span><h3 id="error-title">${escape(error.message)}</h3><p>Your events haven’t changed. Try loading the calendar again.</p><button class="button primary" data-retry>Try again</button></section>`;
        $('calendar-summary').textContent = 'Calendar unavailable';
    }
}
function renderMonth() {
    const first = state.anchor.slice(0, 7) + '-01';
    const start = addDays(first, -new Date(`${first}T12:00Z`).getUTCDay());
    const weekdays = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']
        .map((day) => `<div class="weekday">${day}</div>`)
        .join('');
    const days = Array.from({ length: 42 }, (_, index) => {
        const date = addDays(start, index),
            events = eventsOn(date);
        return `<div class="day-cell ${date.slice(0, 7) !== first.slice(0, 7) ? 'outside' : ''} ${index % 7 === 0 || index % 7 === 6 ? 'weekend' : ''} ${date === REFERENCE_DATE ? 'today' : ''}" role="group" aria-label="${escape(dateLabel(date, { weekday: 'long', year: 'numeric' }))}"><div class="day-top"><button class="day-number" data-new-date="${date}" aria-label="${state.readonly ? 'View' : 'Add event on'} ${escape(dateLabel(date))}">${+date.slice(8)}</button></div>${events
            .slice(0, 3)
            .map(
                (e) =>
                    `<button class="event-chip ${e.allDay ? 'all-day' : ''}" data-open="${escape(e.id)}" aria-label="${escape(e.title)}, ${e.allDay ? 'all day' : escape(timeLabel(e.start))}">${e.allDay ? '' : `<span class="event-time">${escape(timeLabel(e.start).replace(':00', ''))}</span>`}${escape(e.title)}</button>`,
            )
            .join(
                '',
            )}${events.length > 3 ? `<button class="more-events" data-day-agenda="${date}">+${events.length - 3} more</button>` : ''}</div>`;
    }).join('');
    $('calendar-content').innerHTML =
        `<div class="month-grid" role="region" aria-label="${escape($('range-label').textContent)}">${weekdays}${days}</div>`;
}
function renderAgenda() {
    const groups = Array.from({ length: 14 }, (_, i) => {
        const date = addDays(state.anchor, i);
        return { date, events: eventsOn(date) };
    }).filter((day) => day.events.length);
    if (!groups.length) {
        $('calendar-content').innerHTML =
            `<section class="empty-state"><span class="empty-icon" aria-hidden="true">${calendarIcon}</span><h3>A little breathing room.</h3><p>No events in this date range.${state.readonly ? ' Check another date or channel.' : ' Add something your team should know about.'}</p>${state.readonly ? '' : '<button class="button primary" data-new>Add an event</button>'}</section>`;
        return;
    }
    $('calendar-content').innerHTML =
        `<div class="agenda" aria-label="Upcoming events">${groups.map(({ date, events }) => `<section class="agenda-day"><div class="agenda-date ${date === REFERENCE_DATE ? 'today-label' : ''}"><strong>${+date.slice(8)}</strong><span>${date === REFERENCE_DATE ? 'Today' : dateLabel(date, { month: undefined, weekday: 'long', day: undefined })}</span><span>${dateLabel(date, { month: 'short', day: undefined })}</span></div><div>${events.map((e) => `<button class="agenda-event" data-open="${escape(e.id)}"><span class="agenda-event-time">${e.allDay ? 'All day' : `${escape(timeLabel(e.start))}<br>${escape(timeLabel(e.end))}`}</span><span><span class="agenda-event-title">${escape(e.title)}</span><span class="agenda-event-location">${escape(e.location || '# ' + channel().name)}</span></span>${e.allDay ? '<span class="agenda-event-tag">All day</span>' : '<span class="event-chevron" aria-hidden="true">›</span>'}</button>`).join('')}</div></section>`).join('')}</div>`;
}
function closeDialog(id) {
    $(id).close();
    requestAnimationFrame(() => {
        const trigger = state.selected
            ? document.querySelector(`[data-open="${CSS.escape(state.selected)}"]`)
            : $('new-event');
        (trigger || $('today')).focus();
    });
}
function openDetails(id, confirmDelete = false) {
    const e = state.events.find((event) => event.id === id);
    if (!e) return;
    state.selected = id;
    const startDate = e.allDay ? e.start : localDate(e.start, state.zone);
    const endDate = e.allDay ? addDays(e.end, -1) : localDate(e.end, state.zone);
    const dates =
        startDate === endDate
            ? dateLabel(startDate, { weekday: 'long', year: 'numeric' })
            : `${dateLabel(startDate)} – ${dateLabel(endDate, { year: 'numeric' })}`;
    $('details-content').innerHTML =
        `<div class="dialog-top"><span class="eyebrow"># ${escape(channel().name)}</span><button class="icon-button" data-close="details-dialog" aria-label="Close event details">×</button></div><h2 id="details-title">${escape(e.title)}</h2><div class="details-time">${calendarIcon}<div><strong>${escape(dates)}</strong><span>${e.allDay ? 'All-day event' : `${escape(timeLabel(e.start))} – ${escape(timeLabel(e.end))} · ${escape(state.zone.replaceAll('_', ' '))}`}</span>${!e.allDay && e.zone !== state.zone ? `<span>Event time zone: ${escape(e.zone)}</span>` : ''}</div></div>${e.location ? `<div class="details-location">${pinIcon}<span>${escape(e.location)}</span></div>` : ''}${e.description ? `<p class="details-description">${escape(e.description)}</p>` : ''}<div class="creator-line">Created by ${escape(e.creator)}</div>${state.readonly ? '<p class="read-only-note">This calendar is read-only. You can view events but cannot make changes.</p>' : confirmDelete ? `<div class="delete-confirmation"><p>Delete <strong>${escape(e.title)}</strong>? This removes the event for everyone in the channel.</p><div class="dialog-actions"><button class="button" data-cancel-delete>Keep event</button><button class="button danger" data-confirm-delete>Delete event</button></div></div>` : '<div class="dialog-actions"><button class="button ghost delete-event" data-delete>Delete</button><button class="button" data-close="details-dialog">Close</button><button class="button primary" data-edit>Edit event</button></div>'}`;
    if (!$('details-dialog').open) $('details-dialog').showModal();
    if (confirmDelete) $('details-dialog').querySelector('[data-cancel-delete]').focus();
}
function updateAllDayFields() {
    const allDay = $('event-all-day').checked;
    document.querySelectorAll('.time-field').forEach((field) => (field.hidden = allDay));
    $('start-time').required = !allDay;
    $('end-time').required = !allDay;
    $('event-zone-field').hidden = allDay;
    $('exclusive-hint').hidden = !allDay;
}
function openEditor(id = null, date = state.anchor) {
    if (state.readonly) return;
    const e = id ? state.events.find((event) => event.id === id) : null;
    state.editing = id;
    if ($('details-dialog').open) $('details-dialog').close();
    $('event-form').reset();
    $('form-error').hidden = true;
    $('editor-heading').textContent = e ? 'EDIT EVENT' : 'NEW EVENT';
    $('editor-title').textContent = e ? 'Make a little adjustment.' : 'Put it on the calendar.';
    $('editor-channel').textContent = `Shared with # ${channel().name}`;
    $('event-title').value = e?.title || '';
    $('event-all-day').checked = e?.allDay || false;
    const zone = e?.zone || state.zone;
    $('event-zone').value = zone;
    $('start-date').value = e ? (e.allDay ? e.start : localDate(e.start, zone)) : date;
    $('end-date').value = e ? (e.allDay ? addDays(e.end, -1) : localDate(e.end, zone)) : date;
    $('start-time').value = e && !e.allDay ? localTime(e.start, zone) : '10:00';
    $('end-time').value = e && !e.allDay ? localTime(e.end, zone) : '11:00';
    $('event-location').value = e?.location || '';
    $('event-description').value = e?.description || '';
    $('save-event').textContent = e ? 'Save changes' : 'Create event';
    updateAllDayFields();
    $('editor-dialog').showModal();
    $('event-title').focus();
}
$('event-form').addEventListener('submit', async (event) => {
    event.preventDefault();
    if (state.readonly) return;
    try {
        const allDay = $('event-all-day').checked,
            zone = $('event-zone').value;
        const start = allDay
            ? $('start-date').value
            : toInstant($('start-date').value, $('start-time').value, zone);
        const end = allDay
            ? addDays($('end-date').value, 1)
            : toInstant($('end-date').value, $('end-time').value, zone);
        const title = $('event-title').value.trim();
        if (!title) throw new Error('Give your event a title.');
        if (end <= start)
            throw new Error(
                allDay
                    ? 'The last day cannot be before the first day.'
                    : 'The event must end after it starts.',
            );
        const span = (new Date(end) - new Date(start)) / 86400000;
        if (span > (allDay ? 31 : 14))
            throw new Error(
                allDay ? 'All-day events can span up to 31 days.' : 'Timed events can span up to 14 days.',
            );
        const old = state.events.find((e) => e.id === state.editing);
        const input = {
            channel: state.channel,
            title,
            start,
            end,
            allDay,
            zone,
            location: $('event-location').value.trim(),
            description: $('event-description').value.trim(),
        };
        const updated = old ? await client.updateEvent(old.id, input) : await client.createEvent(input);
        state.empty = false;
        $('empty').checked = false;
        state.selected = updated.id;
        state.anchor = allDay ? start : localDate(start, state.zone);
        $('editor-dialog').close();
        await render();
        toast(old ? 'Event updated.' : 'Event added to the channel calendar.');
        openDetails(updated.id);
    } catch (error) {
        $('form-error').textContent = error.message;
        $('form-error').hidden = false;
    }
});
$('event-all-day').addEventListener('change', () => {
    if ($('event-all-day').checked && $('end-date').value < $('start-date').value)
        $('end-date').value = $('start-date').value;
    updateAllDayFields();
});
document.addEventListener('click', async (event) => {
    const button = event.target.closest('button');
    if (!button) return;
    if (button.dataset.channel) {
        state.channel = button.dataset.channel;
        state.selected = null;
        render();
    }
    if (button.dataset.open) openDetails(button.dataset.open);
    if (button.dataset.close) closeDialog(button.dataset.close);
    if (button.hasAttribute('data-edit')) openEditor(state.selected);
    if (button.hasAttribute('data-delete')) openDetails(state.selected, true);
    if (button.hasAttribute('data-cancel-delete')) openDetails(state.selected);
    if (button.hasAttribute('data-confirm-delete')) {
        await client.deleteEvent(state.selected);
        $('details-dialog').close();
        state.selected = null;
        await render();
        $('today').focus();
        toast('Event deleted.');
    }
    if (button.hasAttribute('data-new')) openEditor();
    if (button.dataset.newDate) {
        if (state.readonly) {
            state.anchor = button.dataset.newDate;
            state.view = 'agenda';
            render();
        } else openEditor(null, button.dataset.newDate);
    }
    if (button.dataset.dayAgenda) {
        state.anchor = button.dataset.dayAgenda;
        state.view = 'agenda';
        render();
    }
    if (button.hasAttribute('data-retry')) {
        state.error = false;
        client.configure({ loadError: false });
        $('load-error').checked = false;
        render();
    }
});
$('new-event').addEventListener('click', () => openEditor());
$('today').addEventListener('click', () => {
    state.anchor = REFERENCE_DATE;
    render();
});
for (const [id, delta] of [
    ['previous', -1],
    ['next', 1],
])
    $(id).addEventListener('click', () => {
        if (state.view === 'agenda') state.anchor = addDays(state.anchor, delta * 14);
        else {
            const d = new Date(`${state.anchor.slice(0, 7)}-01T12:00Z`);
            d.setUTCMonth(d.getUTCMonth() + delta);
            state.anchor = d.toISOString().slice(0, 10);
        }
        render();
    });
for (const view of ['month', 'agenda'])
    $(`${view}-view`).addEventListener('click', () => {
        state.view = view;
        render();
    });
$('viewer-zone').addEventListener('change', (event) => {
    state.zone = event.target.value;
    render();
});
for (const [id, key] of [
    ['readonly', 'readonly'],
    ['empty', 'empty'],
    ['load-error', 'error'],
])
    $(id).addEventListener('change', (event) => {
        state[key] = event.target.checked;
        client.configure({ readOnly: state.readonly, empty: state.empty, loadError: state.error });
        render();
    });
$('dark').addEventListener('change', (event) => document.body.classList.toggle('dark', event.target.checked));
$('reset').addEventListener('click', () => {
    client.reset();
    client.configure({ readOnly: state.readonly });
    state.empty = false;
    state.error = false;
    state.anchor = REFERENCE_DATE;
    $('empty').checked = false;
    $('load-error').checked = false;
    render();
    toast('Sample events restored.');
});
for (const id of ['details-dialog', 'editor-dialog'])
    $(id).addEventListener('cancel', (event) => {
        event.preventDefault();
        closeDialog(id);
    });
render();
