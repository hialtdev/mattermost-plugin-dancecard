import type {History, LocationDescriptor} from 'history';

// Host history behavior checked in Mattermost v11.7.0 and v12.1.0:
// webapp/channels/src/utils/browser_history.tsx. Desktop v5+ wraps push and
// forwards only an object's pathname; replace remains the original router API.
// Use replace for calendar state and link handoffs, avoiding the desktop bridge.
// Back leaves the calendar entry instead of replaying view/date/dialog changes.
// https://github.com/mattermost/mattermost/blob/v11.7.0/webapp/channels/src/utils/browser_history.tsx
// https://github.com/mattermost/mattermost/blob/v12.1.0/webapp/channels/src/utils/browser_history.tsx
export function navigateCalendar(history: Pick<History, 'replace'>, destination: LocationDescriptor) {
    history.replace(destination);
}
