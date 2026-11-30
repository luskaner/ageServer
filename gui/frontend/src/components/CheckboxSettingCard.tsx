import React from 'react';
import { Box } from '@mantine/core';
import { SettingCard, SettingCardProps } from './SettingCard';
import { WinUICheckbox } from './WinUICheckbox';

export interface CheckboxSettingCardProps extends Omit<SettingCardProps, 'control'> {
    /** Whether the setting is on. */
    checked: boolean;
    /** Receives the new state whenever the box changes. */
    onChange: (checked: boolean) => void;
    /** Called once the change is applied, so the new value can be validated. */
    onCommit?: () => void;
    disabled?: boolean;
    /** Labels for the on and off states (default: Enabled / Disabled). */
    labels?: [string, string];
    /** Accessible name for the box, when the state labels are not enough. */
    ariaLabel?: string;
}

/**
 * Setting row whose control is a WinUI 3 check box labelled with its state.
 * The box is kept from reaching the row, which toggles the card itself when the
 * card is expandable.
 */
export const CheckboxSettingCard: React.FC<CheckboxSettingCardProps> = ({
    checked,
    onChange,
    onCommit,
    disabled = false,
    labels = ['Enabled', 'Disabled'],
    ariaLabel,
    title,
    ...cardProps
}) => (
    <SettingCard
        {...cardProps}
        title={title}
        disabled={disabled}
        control={
            <Box onClick={(event) => event.stopPropagation()}>
                <WinUICheckbox
                    checked={checked}
                    onChange={onChange}
                    onCommit={onCommit}
                    label={checked ? labels[0] : labels[1]}
                    aria-label={ariaLabel ?? title}
                    disabled={disabled}
                />
            </Box>
        }
    />
);
