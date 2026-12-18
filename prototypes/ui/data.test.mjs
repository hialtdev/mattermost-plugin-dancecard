import test from 'node:test';
import assert from 'node:assert/strict';
import { createMockCalendarClient } from './data.mjs';
const query = {
    channelId: 'engineering',
    startDate: '2026-11-01',
    endDate: '2026-12-01',
    timeZone: 'America/Denver',
};
const input = {
    channel: 'engineering',
    title: 'Prototype test',
    start: '2026-11-24',
    end: '2026-11-25',
    allDay: true,
    zone: 'America/Denver',
    location: '',
    description: '',
};
test('reads isolate returned data and respect channel and range', async () => {
    const client = createMockCalendarClient();
    const events = await client.listEvents(query);
    assert.ok(events.length > 0);
    assert.ok(events.every((event) => event.channel === 'engineering'));
    events[0].title = 'changed outside the adapter';
    assert.notEqual((await client.listEvents(query))[0].title, events[0].title);
    assert.deepEqual(
        await client.listEvents({ ...query, startDate: '2027-01-01', endDate: '2027-02-01' }),
        [],
    );
});
test('create, update and delete retain record identity', async () => {
    const client = createMockCalendarClient();
    const event = await client.createEvent(input);
    assert.ok(event.id);
    const updated = await client.updateEvent(event.id, {
        ...input,
        title: 'Edited',
        id: 'forged',
        creator: 'forged',
    });
    assert.equal(updated.id, event.id);
    assert.equal(updated.creator, event.creator);
    assert.equal(updated.title, 'Edited');
    await client.deleteEvent(event.id);
    assert.ok(!(await client.listEvents(query)).some((item) => item.id === event.id));
    await assert.rejects(client.updateEvent(event.id, input), /no longer available/);
    await assert.rejects(client.deleteEvent(event.id), /no longer available/);
});
test('read-only, empty, error and reset scenarios live in the adapter', async () => {
    const client = createMockCalendarClient();
    client.configure({ readOnly: true });
    await assert.rejects(client.createEvent(input), /read-only/);
    await assert.rejects(client.updateEvent('standup', input), /read-only/);
    await assert.rejects(client.deleteEvent('standup'), /read-only/);
    client.configure({ empty: true });
    assert.deepEqual(await client.listEvents(query), []);
    client.configure({ loadError: true });
    await assert.rejects(client.listEvents(query), /couldn’t load/);
    client.reset();
    assert.ok((await client.listEvents(query)).length > 0);
});
