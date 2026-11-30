import React, { useEffect, useMemo, useState } from 'react';
import { MantineProvider } from '@mantine/core';
import { Notifications } from '@mantine/notifications';
import { Events } from '@wailsio/runtime';
import { createAppTheme, cssVariablesResolver } from './theme';

export interface RootProps {
    children: React.ReactNode;
    /**
     * Reads the desktop accent colour from the app's own bindings. The kit cannot
     * import them: every app generates its own, under a namespace taken from its
     * Go module. It has to be a stable function (a module function or a
     * `useCallback`), because it sits in the effect's dependencies and a new
     * lambda on every render would register the listeners again each time.
     */
    getAccentColour: () => Promise<string | undefined>;
}

/**
 * The application shell: desktop colours, the Mantine provider and the
 * notification host, with the app itself passed as children. It follows the
 * desktop it runs on: `auto` takes the light or dark scheme straight from the
 * system, and the accent colour is read at startup, when the desktop reports a
 * theme change and when the window comes back to the front.
 */
export function Root({ children, getAccentColour }: RootProps) {
    const [accent, setAccent] = useState('');

    useEffect(() => {
        const readAccent = () => {
            getAccentColour()
                .then((colour) => setAccent(colour ?? ''))
                .catch(() => setAccent(''));
        };
        readAccent();
        // The desktop reports theme changes while the window is open. Windows
        // does not report an accent change on its own, and the usual way of
        // changing it is to leave the window for the system settings and come
        // back, so reading the accent again on focus keeps it up to date.
        window.addEventListener('focus', readAccent);
        const stopListening = Events.On('system-theme-changed', readAccent);
        return () => {
            window.removeEventListener('focus', readAccent);
            stopListening();
        };
    }, [getAccentColour]);

    const theme = useMemo(() => createAppTheme(accent), [accent]);

    return (
        <MantineProvider
            theme={theme}
            defaultColorScheme="auto"
            cssVariablesResolver={cssVariablesResolver}
        >
            <Notifications position="bottom-right" limit={3} />
            {children}
        </MantineProvider>
    );
}
