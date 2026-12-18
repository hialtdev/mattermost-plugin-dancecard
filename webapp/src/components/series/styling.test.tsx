import {readFileSync} from 'fs';
import path from 'path';

import {screen} from '@testing-library/react';

import {Preferences} from 'mattermost-redux/constants';

import {EventDetails} from 'components/event_details/event_details';

import {SeriesDialog} from './series_dialog';
import {event, handlers, mockSeriesClient, renderSeries, series} from './test_utils';

jest.mock('client', () => ({ApiError: jest.requireActual('client').ApiError, getEventV2: jest.fn(), getSeries: jest.fn(), listSeriesExceptions: jest.fn(), previewSeries: jest.fn(), mutateSeries: jest.fn()}));
beforeEach(() => {
    jest.resetAllMocks();
    mockSeriesClient();
});
function stylesheet(file: string) {
    const style = document.createElement('style');
    style.textContent = readFileSync(path.join(__dirname, file), 'utf8');
    document.head.append(style);
    return style;
}
function luminance(color: string) {
    const channels = color.match(/[\d.]+/g)!.slice(0, 3).map(Number).map((value) => {
        const c = value / 255;
        return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
    });
    return (channels[0] * 0.2126) + (channels[1] * 0.7152) + (channels[2] * 0.0722);
}

test('the actual details action container allows buttons to wrap at narrow widths', async () => {
    const compass = stylesheet('../../../node_modules/@mattermost/compass-ui/dist/components/modal-footer/ModalFooter.css');
    const style = stylesheet('../event_details/event_details.css');
    try {
        renderSeries(
            <EventDetails
                eventID={event.id}
                zone='UTC'
                canEdit={() => true}
                onEdit={jest.fn()}
                onClose={jest.fn()}
                onDeleted={jest.fn()}
                seriesHandlers={handlers}
            />,
        );
        const button = await screen.findByRole('button', {name: 'Restore series values'});
        const row = button.parentElement!;
        expect(getComputedStyle(row).display).toBe('flex');
        expect(getComputedStyle(row).flexWrap).toBe('wrap');
        expect(getComputedStyle(row).minWidth).toBe('0');
        expect(getComputedStyle(row.parentElement!).flexShrink).toBe('1');
    } finally {
        style.remove();
        compass.remove();
    }
});

test.each(['denim', 'onyx'] as const)('Scope legend meets 4.5:1 against the %s modal background', (name) => {
    const theme = Preferences.THEMES[name];
    const host = document.createElement('style');

    // Bootstrap's global legend color caused the Onyx finding. Resolve theme
    // variables here because jsdom does not compute custom-property colors.
    host.textContent = 'legend { color: #333333; }';
    document.head.append(host);
    const style = stylesheet('./series.css');
    style.textContent = style.textContent!.replaceAll('var(--center-channel-color)', theme.centerChannelColor);
    try {
        renderSeries(
            <SeriesDialog
                action='update'
                event={event}
                series={series}
                handlers={handlers}
                zone='UTC'
                onClose={jest.fn()}
                onApplied={jest.fn()}
                onUnavailable={jest.fn()}
            />,
        );
        const legend = screen.getByText('Scope');
        const rgb = theme.centerChannelBg.match(/[a-f\d]{2}/gi)!.map((channel) => parseInt(channel, 16));
        const foreground = luminance(getComputedStyle(legend).color);
        const background = luminance(`rgb(${rgb.join(',')})`);
        expect((Math.max(foreground, background) + 0.05) / (Math.min(foreground, background) + 0.05)).toBeGreaterThanOrEqual(4.5);
    } finally {
        style.remove();
        host.remove();
    }
});
