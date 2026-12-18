// Reminder definitions target a single event or a complete series. Occurrence
// keys remain opaque and are never used as reminder target IDs.
export type ReminderTarget = {event_id: string; series_id?: never} | {series_id: string; event_id?: never};
export type ReminderKind = 'channel' | 'personal';
export type ReminderAudience = 'channel' | 'going';
export type ReminderOffset = {offset_minutes: number; offset_days?: never} | {offset_days: number; offset_minutes?: never};
export type ReminderDraft = ReminderOffset & {mention_here: boolean; audience?: ReminderAudience};
export type ReminderRequest = ReminderDraft & {kind: ReminderKind; expected_series_revision?: number};
export type ReminderSendStatus = {

    // Scheduled fire identity, not an actual posting timestamp (D-50).
    fire_at: string;
    status: 'sent' | 'skipped' | 'missed';
    reason_code: 'delivered' | 'going_fanout' | 'delivery_unknown' | 'too_late' | 'outage' | 'event_ended' | 'reminders_disabled' | 'event_changed' | 'event_missing' | 'event_invalid' | 'occurrence_cancelled' | 'channel_missing' | 'channel_archived' | 'recipient_missing' | 'recipient_inactive' | 'recipient_bot' | 'recipient_forbidden' | 'recipient_not_member' | 'response_changed' | 'permission_unavailable' | 'team_unavailable' | 'dm_unavailable' | 'unknown_reason';
    recipients?: {sent: number; skipped: number; unknown: number};
};
export type Reminder = ReminderOffset & {
    id: string;
    event_id?: string;
    series_id?: string;
    channel_id: string;
    kind: ReminderKind;
    audience?: ReminderAudience;
    recipient_id?: string;
    setter_id: string;
    time_zone?: string;
    mention_here: boolean;
    paused: boolean;
    next_fire_at: string | null;
    latest_send?: ReminderSendStatus;
};
export type ReminderList = {reminders: Reminder[]; series_revision?: number; enabled?: boolean};
export type ReminderResult = {reminder?: Reminder; series_revision?: number};

// A changed picker participates in Save without requiring Add reminder.
export type PendingReminder = {draft: ReminderDraft} | {code: 'reminder_invalid' | 'reminder_duplicate' | 'reminder_limit' | 'forbidden' | 'reminders_disabled' | 'series_conflict' | 'failed'};

export function checkPendingReminder(pending: PendingReminder | undefined, reminders: ReminderDraft[]): PendingReminder | undefined {
    if (!pending || 'code' in pending) {
        return pending;
    }
    if (reminders.some((r) => r.offset_days === pending.draft.offset_days && r.offset_minutes === pending.draft.offset_minutes && (r.audience ?? 'channel') === (pending.draft.audience ?? 'channel'))) {
        return {code: 'reminder_duplicate'};
    }
    return reminders.length >= 2 ? {code: 'reminder_limit'} : pending;
}

export function reminderTarget(event: {id: string; series_id?: string}): ReminderTarget {
    return event.series_id ? {series_id: event.series_id} : {event_id: event.id};
}
