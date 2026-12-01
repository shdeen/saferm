import { ActionIcon, Tooltip, type ActionIconProps, type ElementProps } from '@mantine/core';

/**
 * Renders an icon button with the supplied accessible name. Its tooltip uses the same name
 * unless separate tooltip text is supplied.
 */
export function IconControl({
  controlName,
  tooltipText,
  ...buttonProps
}: ActionIconProps &
  ElementProps<'button', keyof ActionIconProps> & {
    controlName: string;
    /** Supplies alternate text for the tooltip. */
    tooltipText?: string;
  }) {
  return (
    <Tooltip label={tooltipText ?? controlName}>
      <ActionIcon aria-label={controlName} {...buttonProps} />
    </Tooltip>
  );
}
