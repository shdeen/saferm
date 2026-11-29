import { ActionIcon, Tooltip, type ActionIconProps, type ElementProps } from '@mantine/core';

/**
 * Shows a control as an icon button. The control name is the button's accessible name.
 * The pointer and keyboard focus show that name in a tooltip, or the shorter tooltip
 * text when one is given.
 */
export function IconControl({
  controlName,
  tooltipText,
  ...buttonProps
}: ActionIconProps &
  ElementProps<'button', keyof ActionIconProps> & {
    controlName: string;
    /** The tooltip of a control whose name says more than the tooltip needs to. */
    tooltipText?: string;
  }) {
  return (
    <Tooltip label={tooltipText ?? controlName}>
      <ActionIcon aria-label={controlName} {...buttonProps} />
    </Tooltip>
  );
}
