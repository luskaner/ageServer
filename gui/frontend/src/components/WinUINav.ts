import type { CSSProperties } from 'react';

/**
 * WinUI 3 navigation item: a neutral rounded row inset from the pane edges,
 * with a short accent bar, a subtle hover fill and a slightly stronger one when
 * selected instead of Mantine's accent-tinted row. The states cannot go through
 * the `styles` prop (it only supports flat properties), so they live in a small
 * stylesheet the app renders next to its navigation.
 */
export const WINUI_NAV_ITEM_CLASS = 'winui-nav-item';

export const WINUI_NAV_ITEM_STYLES: Record<'root', CSSProperties> = {
    root: { borderRadius: 4, paddingBlock: 8, paddingInline: 8 },
};

export const WINUI_NAV_ITEM_CSS = `
  .${WINUI_NAV_ITEM_CLASS} [data-position='left'] { color: var(--mantine-color-dimmed); }
  @media (hover: hover) {
    .${WINUI_NAV_ITEM_CLASS}:hover { background-color: color-mix(in srgb, var(--mantine-color-text) 5%, transparent); }
  }
  .${WINUI_NAV_ITEM_CLASS}[data-active] {
    background-color: color-mix(in srgb, var(--mantine-color-text) 7%, transparent);
    color: var(--mantine-color-text);
  }
  .${WINUI_NAV_ITEM_CLASS}[data-active] [data-position='left'] { color: var(--mantine-color-text); }
`;
