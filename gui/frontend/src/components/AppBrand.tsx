import React from 'react';
import { Stack, Text } from '@mantine/core';

export interface AppBrandProps {
    /** The product under the ageServer name: Launcher, Launcher Configurator, ... */
    product: string;
    className?: string;
}

/** The name of the suite and the window, at the top of every navigation pane. */
export const AppBrand: React.FC<AppBrandProps> = ({ product, className }) => (
    <Stack gap={0} className={className}>
        <Text size="sm" fw={700} lh={1.1}>
            ageServer
        </Text>
        <Text size="xs" c="dimmed" lh={1.2}>
            {product}
        </Text>
    </Stack>
);
