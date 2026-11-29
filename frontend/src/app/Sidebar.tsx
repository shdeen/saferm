import { Tooltip, useComputedColorScheme, useMantineColorScheme } from '@mantine/core';
import { useDisclosure, useMediaQuery, useWindowEvent } from '@mantine/hooks';
import { CircleHelp, Eraser, Moon, Plus, Settings, Sun } from 'lucide-react';
import { useId, useRef, type ReactNode } from 'react';
import { OperationListSymbol } from './OperationListSymbol';
import birdForDarkScheme from '../assets/saferm-icon-small-dark.svg';
import birdForLightScheme from '../assets/saferm-icon-small-light.svg';
import logoForDarkScheme from '../assets/saferm-logo-horizontal-dark.svg';
import logoForLightScheme from '../assets/saferm-logo-horizontal-light.svg';
import { operationIcons, type OperationType } from '../operations/OperationTypeIcon';
import { appstrings } from '../shared/text';

/** Media query for the window widths at which the stylesheet collapses the sidebar to icons. */
const collapsedSidebarQuery = '(max-width: 850px)';

/**
 * For each color scheme: the full logo, the bird icon that replaces it in the collapsed
 * sidebar, and the scheme, label, and icon of the control that switches to the opposite scheme.
 */
const colorSchemes = {
  light: {
    logo: logoForLightScheme,
    bird: birdForLightScheme,
    oppositeScheme: 'dark',
    oppositeLabel: appstrings.darkMode,
    OppositeIcon: Moon,
  },
  dark: {
    logo: logoForDarkScheme,
    bird: birdForDarkScheme,
    oppositeScheme: 'light',
    oppositeLabel: appstrings.lightMode,
    OppositeIcon: Sun,
  },
} as const;

/**
 * Shows the logo, the control that starts a new operation, the section navigation, the
 * command that cleans up history, and the control that switches the color scheme. Every
 * control is its symbol followed by its name. In a window narrow enough to collapse the
 * sidebar to symbols, each control shows its name in a tooltip.
 */
export function Sidebar({
  section,
  onNavigate,
  onCreate,
  onCleanup,
  busy,
}: {
  /** The section on display: operations, help, or settings. */
  section: string;
  onNavigate: (section: string) => void;
  /** Starts a new operation of the type. */
  onCreate: (operationType: OperationType) => void;
  onCleanup: () => void;
  busy: boolean;
}) {
  const { setColorScheme } = useMantineColorScheme();
  const colorScheme =
    colorSchemes[useComputedColorScheme('light', { getInitialValueInEffect: false })];
  const isCollapsed =
    useMediaQuery(collapsedSidebarQuery, false, { getInitialValueInEffect: false }) ?? false;
  return (
    <aside className="sidebar">
      <picture className="brand">
        <source media={collapsedSidebarQuery} srcSet={colorScheme.bird} />
        <img src={colorScheme.logo} alt={appstrings.appName} />
      </picture>
      <NewOperationControl isCollapsed={isCollapsed} disabled={busy} onCreate={onCreate} />
      <nav aria-label={appstrings.appName} className="main-nav">
        <SidebarControl
          controlName={appstrings.operations}
          isCollapsed={isCollapsed}
          isCurrent={section === 'operations'}
          onClick={function operations() {
            onNavigate('operations');
          }}
        >
          <OperationListSymbol size={18} />
        </SidebarControl>
      </nav>
      <div className="sidebar-bottom">
        <SidebarControl
          controlName={appstrings.maintenance}
          isCollapsed={isCollapsed}
          disabled={busy}
          onClick={onCleanup}
        >
          <Eraser size={18} aria-hidden="true" />
        </SidebarControl>
        <SidebarControl
          controlName={appstrings.help}
          isCollapsed={isCollapsed}
          isCurrent={section === 'help'}
          onClick={function help() {
            onNavigate('help');
          }}
        >
          <CircleHelp size={18} aria-hidden="true" />
        </SidebarControl>
        <SidebarControl
          controlName={colorScheme.oppositeLabel}
          isCollapsed={isCollapsed}
          onClick={function switchColorScheme() {
            setColorScheme(colorScheme.oppositeScheme);
          }}
        >
          <colorScheme.OppositeIcon size={18} aria-hidden="true" />
        </SidebarControl>
        <SidebarControl
          controlName={appstrings.settings}
          isCollapsed={isCollapsed}
          isCurrent={section === 'settings'}
          onClick={function settings() {
            onNavigate('settings');
          }}
        >
          <Settings size={18} aria-hidden="true" />
        </SidebarControl>
      </div>
    </aside>
  );
}

/**
 * Shows the control that starts a new operation: a plus on the clay of the logo followed by
 * the control's name, in the layout of the other sidebar controls. It opens in place. The
 * commands for a delete and a move appear in rows beneath it, one frame holds the three,
 * and the plus turns to a cross that closes them again. A chosen command closes the group
 * and opens the form of its type. The group does not stay open on its own: Escape, a
 * gesture of the pointer anywhere else, and keyboard focus leaving the group all close it.
 * Closing moves the controls beneath, so a click or a tap elsewhere closes the group only
 * after it has acted on the control it landed on.
 */
function NewOperationControl({
  isCollapsed,
  disabled,
  onCreate,
}: {
  isCollapsed: boolean;
  disabled: boolean;
  onCreate: (operationType: OperationType) => void;
}) {
  const [isOpen, { close: closeGroup, toggle: toggleGroup }] = useDisclosure(false);
  const openingControl = useRef<HTMLButtonElement>(null);
  const groupFrame = useRef<HTMLDivElement>(null);
  const wasLastInputKeyboard = useRef(false);
  const commandsID = useId();

  /** Closes the group for a gesture of the pointer that landed outside it. */
  function closeForOutsideGesture(gestureEvent: Event) {
    if (!groupFrame.current?.contains(gestureEvent.target as Node)) closeGroup();
  }
  useWindowEvent('keydown', function noteKeyboardInput() {
    wasLastInputKeyboard.current = true;
  });
  useWindowEvent('pointerdown', function notePointerInput() {
    wasLastInputKeyboard.current = false;
  });
  // A click arrives here after the control that it landed on has handled it. A press of another
  // button and a scroll by touch deliver no click, so each closes the group through its own event.
  useWindowEvent('click', closeForOutsideGesture);
  useWindowEvent('auxclick', closeForOutsideGesture);
  useWindowEvent('contextmenu', closeForOutsideGesture);
  useWindowEvent('pointercancel', closeForOutsideGesture);

  /** Closes the group and opens the form of the type. */
  function startOperation(operationType: OperationType) {
    // The chosen command is about to be removed, so focus goes to the control that stays. A canceled form returns focus there.
    openingControl.current?.focus();
    closeGroup();
    onCreate(operationType);
  }

  return (
    <div
      ref={groupFrame}
      className={isOpen ? 'new-operation-group open' : 'new-operation-group'}
      onBlur={function closeWhenFocusLeaves(focusEvent) {
        // A press or a tap moves focus before its click arrives, and that click closes the group. Only the keyboard closes it here.
        if (!wasLastInputKeyboard.current) return;
        if (!focusEvent.currentTarget.contains(focusEvent.relatedTarget)) closeGroup();
      }}
      // The key is read before it reaches a command, whose tooltip would otherwise take the first Escape for itself.
      onKeyDownCapture={function closeOnEscape(keyEvent) {
        if (keyEvent.key !== 'Escape' || !isOpen) return;
        closeGroup();
        openingControl.current?.focus();
      }}
    >
      <Tooltip label={appstrings.newOperation} position="right" disabled={!isCollapsed}>
        <button
          ref={openingControl}
          className="nav-item new-operation"
          aria-expanded={isOpen}
          aria-controls={isOpen ? commandsID : undefined}
          disabled={disabled}
          onClick={toggleGroup}
        >
          <span className="new-operation-mark">
            <Plus size={14} strokeWidth={2.5} aria-hidden="true" />
          </span>
          {appstrings.newOperation}
        </button>
      </Tooltip>
      {isOpen && (
        <div id={commandsID} role="group" aria-label={appstrings.newOperation}>
          <NewOperationCommand
            operationType="delete"
            commandName={appstrings.newDelete}
            isCollapsed={isCollapsed}
            disabled={disabled}
            onStartOperation={startOperation}
          />
          <NewOperationCommand
            operationType="move"
            commandName={appstrings.newMove}
            isCollapsed={isCollapsed}
            disabled={disabled}
            onStartOperation={startOperation}
          />
        </div>
      )}
    </div>
  );
}

/** Shows the command that starts a new operation of one type, as the type's symbol followed by the command's name. */
function NewOperationCommand({
  operationType,
  commandName,
  isCollapsed,
  disabled,
  onStartOperation,
}: {
  operationType: OperationType;
  commandName: string;
  isCollapsed: boolean;
  disabled: boolean;
  onStartOperation: (operationType: OperationType) => void;
}) {
  const TypeIcon = operationIcons[operationType];
  return (
    <SidebarControl
      controlName={commandName}
      isCollapsed={isCollapsed}
      disabled={disabled}
      onClick={function chooseCommand() {
        onStartOperation(operationType);
      }}
    >
      <TypeIcon size={18} aria-hidden="true" />
    </SidebarControl>
  );
}

/**
 * Shows one control of the sidebar as its symbol followed by its name. The collapsed
 * sidebar draws the symbol alone, so there the name is the control's tooltip. The control
 * of the section on display is marked as the current page.
 */
function SidebarControl({
  controlName,
  isCollapsed,
  isCurrent,
  disabled,
  onClick,
  children,
}: {
  controlName: string;
  isCollapsed: boolean;
  isCurrent?: boolean;
  disabled?: boolean;
  onClick: () => void;
  /** The icon of the control. */
  children: ReactNode;
}) {
  return (
    <Tooltip label={controlName} position="right" disabled={!isCollapsed}>
      <button
        className={isCurrent ? 'nav-item active' : 'nav-item'}
        aria-current={isCurrent ? 'page' : undefined}
        disabled={disabled}
        onClick={onClick}
      >
        {children}
        {controlName}
      </button>
    </Tooltip>
  );
}
