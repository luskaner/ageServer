import React from 'react';
import { Checkbox } from '@mantine/core';

export interface WinUICheckboxProps {
    /** Whether the setting is on. */
    checked: boolean;
    /** Receives the new state whenever the box changes. */
    onChange: (checked: boolean) => void;
    /** Called once the change is applied, so the new value can be validated. */
    onCommit?: () => void;
    /** Visible state label, shown to the right of the box. */
    label?: string;
    /** Accessible name, when the state label is not enough. */
    ariaLabel?: string;
    disabled?: boolean;
}

/**
 * WinUI 3 check box: a 20 px rounded square that fills with the accent when it
 * is checked. Use it for a setting that is only applied when the form is
 * saved; a switch means the change takes effect immediately.
 */
export const WinUICheckbox: React.FC<WinUICheckboxProps> = ({
    checked,
    onChange,
    onCommit,
    label,
    ariaLabel,
    disabled = false,
}) => (
    <Checkbox
        className="winui-checkbox"
        checked={checked}
        onChange={(event) => {
            onChange(event.currentTarget.checked);
            onCommit?.();
        }}
        label={label}
        aria-label={ariaLabel}
        disabled={disabled}
    />
);
