import { Modal, Tooltip, createTheme } from '@mantine/core';

/**
 * The application's Mantine theme: Source Sans 3 for all text, the blue of the logo as
 * the primary color, navy surfaces for the dark scheme, and tooltips that open for the
 * pointer and for keyboard focus alike.
 */
export const theme = createTheme({
  primaryColor: 'blue',
  primaryShade: 7,
  fontFamily: '"Source Sans 3 Variable", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif',
  headings: { fontFamily: 'inherit', fontWeight: '650' },
  defaultRadius: 'md',
  colors: {
    blue: [
      '#edf3ff',
      '#dce7fb',
      '#b7cef4',
      '#8eb1ec',
      '#6a97e5',
      '#5286e1',
      '#447cde',
      '#326ac5',
      '#285eb1',
      '#1d509c',
    ],
    // Navy shades anchored on the logo's dark tile; Mantine reads its dark surfaces from these.
    dark: [
      '#e3e9f2',
      '#c5d3e6',
      '#9aa7bc',
      '#6f7c94',
      '#33405a',
      '#283449',
      '#1f2a3f',
      '#161f30',
      '#121a29',
      '#0d1420',
    ],
  },
  components: {
    // A tooltip names its control for the pointer and for the keyboard alike.
    Tooltip: Tooltip.extend({
      defaultProps: { events: { hover: true, focus: true, touch: true }, openDelay: 300 },
    }),
    // A dialog is dismissed by its own named button or by Escape, so its header has no close control.
    Modal: Modal.extend({
      defaultProps: {
        radius: 'md',
        overlayProps: { backgroundOpacity: 0.4 },
        withCloseButton: false,
      },
    }),
  },
});
