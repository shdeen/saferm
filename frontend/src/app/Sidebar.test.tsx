import { MantineProvider } from '@mantine/core';
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Sidebar } from './Sidebar';
import { theme } from './theme';
import { appstrings } from '../shared/text';

/** Leaves the test view unchanged when the user selects navigation or history cleanup. */
function ignoreSidebarCommand() {}

/** Records the operation type selected from the sidebar. */
const startOperation = vi.fn();

/**
 * Mounts the sidebar on the Operations section with the supplied busy state and returns the
 * render result.
 */
function renderSidebar(busy = false) {
  return render(
    <MantineProvider env="test" theme={theme}>
      <Sidebar
        section="operations"
        onNavigate={ignoreSidebarCommand}
        onCreate={startOperation}
        onCleanup={ignoreSidebarCommand}
        busy={busy}
      />
    </MantineProvider>,
  );
}

/** Reads the color scheme applied to the document root. */
function appliedColorScheme() {
  return document.documentElement.getAttribute('data-mantine-color-scheme');
}

/** Returns the source URLs of the sidebar’s compact and full logos. */
function logoFiles(sidebar: HTMLElement) {
  return [...sidebar.querySelectorAll('picture source, picture img')].map(function logoFile(image) {
    return image.getAttribute('srcset') ?? image.getAttribute('src');
  });
}

/** Makes the window’s media query stub return the supplied match result for every query. */
function setMediaQueriesMatching(matches: boolean) {
  vi.mocked(window.matchMedia).mockImplementation(function matchMedia(query: string) {
    return {
      matches,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    } as unknown as MediaQueryList;
  });
}

/** Unmounts the sidebar and clears the simulated media state, command history, and color scheme. */
afterEach(function resetColorScheme() {
  cleanup();
  setMediaQueriesMatching(false);
  startOperation.mockReset();
  window.localStorage.clear();
  document.documentElement.removeAttribute('data-mantine-color-scheme');
});

describe('Sidebar color scheme', function colorSchemeTests() {
  // Permanent: the sidebar control switches the interface to dark and back to light.
  it('switches between the light and dark schemes', async function switchScheme() {
    renderSidebar();
    expect(appliedColorScheme()).toBe('light');
    await userEvent.click(screen.getByRole('button', { name: appstrings.darkMode }));
    expect(appliedColorScheme()).toBe('dark');
    await userEvent.click(screen.getByRole('button', { name: appstrings.lightMode }));
    expect(appliedColorScheme()).toBe('light');
  });

  // Permanent: a chosen scheme is applied when the interface next starts.
  it('applies the chosen scheme on the next start', async function storedScheme() {
    const firstStart = renderSidebar();
    await userEvent.click(screen.getByRole('button', { name: appstrings.darkMode }));
    firstStart.unmount();
    document.documentElement.removeAttribute('data-mantine-color-scheme');
    renderSidebar();
    expect(appliedColorScheme()).toBe('dark');
    expect(screen.getByRole('button', { name: appstrings.lightMode })).toBeVisible();
  });
});

describe('Sidebar logo', function logoTests() {
  // Permanent: the logo is an image named for the application, with separate files per scheme.
  it('shows a different logo file in each scheme', async function schemeLogo() {
    const sidebar = renderSidebar().container;
    expect(screen.getByRole('img', { name: appstrings.appName })).toBeVisible();
    const lightFiles = logoFiles(sidebar);
    expect(lightFiles).toHaveLength(2);
    await userEvent.click(screen.getByRole('button', { name: appstrings.darkMode }));
    const darkFiles = logoFiles(sidebar);
    expect(darkFiles).toHaveLength(2);
    expect(darkFiles[0]).not.toBe(lightFiles[0]);
    expect(darkFiles[1]).not.toBe(lightFiles[1]);
  });
});

describe('Sidebar control for a new operation', function newOperationTests() {
  /** Returns the sidebar button that reveals the delete and move commands. */
  function openingControl() {
    return screen.getByRole('button', { name: appstrings.newOperation });
  }

  // Kind: permanent. The control opens in place to show the two commands, and a chosen command starts its type and closes the group.
  it.each([
    [appstrings.newDelete, 'delete'],
    [appstrings.newMove, 'move'],
  ])(
    'starts an operation from the command %s',
    async function startFromCommand(commandName, operationType) {
      const user = userEvent.setup();
      renderSidebar();
      await user.click(openingControl());
      expect(openingControl()).toHaveAttribute('aria-expanded', 'true');
      const commands = within(
        screen.getByRole('group', { name: appstrings.newOperation }),
      ).getAllByRole('button');
      expect(
        commands.map(function commandText(command) {
          return command.textContent;
        }),
      ).toEqual([appstrings.newDelete, appstrings.newMove]);
      await user.click(screen.getByRole('button', { name: commandName }));
      expect(startOperation).toHaveBeenCalledTimes(1);
      expect(startOperation).toHaveBeenCalledWith(operationType);
      expect(screen.queryByRole('group', { name: appstrings.newOperation })).toBeNull();
      expect(openingControl()).toHaveAttribute('aria-expanded', 'false');
    },
  );

  // Kind: permanent. Until the control is opened, the sidebar offers no delete command and no move command.
  it('offers no delete or move command until it is opened', function closedGroup() {
    renderSidebar();
    expect(openingControl()).toHaveTextContent(appstrings.newOperation);
    expect(openingControl()).toHaveAttribute('aria-expanded', 'false');
    expect(screen.queryByRole('button', { name: appstrings.newDelete })).toBeNull();
    expect(screen.queryByRole('button', { name: appstrings.newMove })).toBeNull();
  });

  // Kind: permanent. The control closes the group that it opened.
  it('closes the open group when it is activated again', async function closeAgain() {
    const user = userEvent.setup();
    renderSidebar();
    await user.click(openingControl());
    await user.click(openingControl());
    expect(screen.queryByRole('button', { name: appstrings.newDelete })).toBeNull();
    expect(openingControl()).toHaveAttribute('aria-expanded', 'false');
    expect(startOperation).not.toHaveBeenCalled();
  });

  // Kind: permanent. The open group closes when the pointer is pressed outside it, without starting an operation.
  it('closes the open group when the pointer is pressed elsewhere', async function pressElsewhere() {
    const user = userEvent.setup();
    renderSidebar();
    await user.click(openingControl());
    await user.click(screen.getByRole('button', { name: appstrings.settings }));
    await waitFor(function groupClosed() {
      expect(screen.queryByRole('button', { name: appstrings.newDelete })).toBeNull();
    });
    expect(openingControl()).toHaveAttribute('aria-expanded', 'false');
    expect(startOperation).not.toHaveBeenCalled();
  });

  // Kind: permanent. A press of the secondary or the middle button outside the open group closes it.
  it.each(['[MouseRight]', '[MouseMiddle]'])(
    'closes the open group when the button %s is pressed elsewhere',
    async function otherButtonPress(pressedButton) {
      const user = userEvent.setup();
      renderSidebar();
      await user.click(openingControl());
      await user.pointer({
        keys: pressedButton,
        target: screen.getByRole('button', { name: appstrings.settings }),
      });
      await waitFor(function groupClosed() {
        expect(screen.queryByRole('button', { name: appstrings.newDelete })).toBeNull();
      });
    },
  );

  // Kind: permanent. The open group closes when keyboard focus leaves it, without starting an operation.
  it('closes the open group when keyboard focus leaves it', async function focusLeaves() {
    const user = userEvent.setup();
    renderSidebar();
    act(function focusControl() {
      openingControl().focus();
    });
    await user.keyboard('{Enter}');
    await user.tab();
    await user.tab();
    expect(screen.getByRole('button', { name: appstrings.newMove })).toHaveFocus();
    await user.tab();
    expect(screen.queryByRole('button', { name: appstrings.newMove })).toBeNull();
    expect(openingControl()).toHaveAttribute('aria-expanded', 'false');
    expect(startOperation).not.toHaveBeenCalled();
  });

  // Kind: permanent. Escape closes the group, starts no operation, and returns keyboard focus to the control.
  it('closes the group on Escape without starting an operation', async function escapeGroup() {
    const user = userEvent.setup();
    renderSidebar();
    await user.click(openingControl());
    await user.tab();
    expect(screen.getByRole('button', { name: appstrings.newDelete })).toHaveFocus();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('button', { name: appstrings.newDelete })).toBeNull();
    expect(startOperation).not.toHaveBeenCalled();
    expect(openingControl()).toHaveFocus();
  });

  // Kind: permanent. The keyboard alone opens the group, moves to a command, and chooses it.
  it('starts an operation with the keyboard alone', async function keyboardGroup() {
    const user = userEvent.setup();
    renderSidebar();
    act(function focusControl() {
      openingControl().focus();
    });
    await user.keyboard('{Enter}');
    await user.tab();
    await user.tab();
    expect(screen.getByRole('button', { name: appstrings.newMove })).toHaveFocus();
    await user.keyboard('{Enter}');
    expect(startOperation).toHaveBeenCalledWith('move');
  });

  // Kind: permanent. The control cannot be used while an operation is being carried out.
  it('is disabled while the app is busy', function busyControl() {
    renderSidebar(true);
    expect(openingControl()).toBeDisabled();
  });
});

describe('Collapsed sidebar', function collapsedSidebarTests() {
  /** Milliseconds that outlast the delay before a tooltip opens. */
  const tooltipWait = 600;
  /** Lists the sidebar buttons whose tooltips the collapsed-sidebar tests inspect. */
  const namedControls = [
    appstrings.newOperation,
    appstrings.operations,
    appstrings.maintenance,
    appstrings.help,
    appstrings.darkMode,
    appstrings.settings,
  ];

  // Kind: permanent. In a window narrow enough to collapse the sidebar to icons, each control of the sidebar shows its name in a tooltip on keyboard focus.
  it.each(namedControls)(
    'shows the name of %s in a tooltip when the sidebar is collapsed',
    async function collapsedTooltip(controlName) {
      setMediaQueriesMatching(true);
      const user = userEvent.setup();
      renderSidebar();
      await user.tab();
      act(function focusControl() {
        screen.getByRole('button', { name: controlName }).focus();
      });
      expect(await screen.findByRole('tooltip')).toHaveTextContent(controlName);
    },
  );

  // Kind: permanent. In the collapsed sidebar, the two commands of the open group show their names in tooltips on keyboard focus.
  it.each([appstrings.newDelete, appstrings.newMove])(
    'shows the name of the command %s in a tooltip when the sidebar is collapsed',
    async function collapsedCommandTooltip(commandName) {
      setMediaQueriesMatching(true);
      const user = userEvent.setup();
      renderSidebar();
      await user.click(screen.getByRole('button', { name: appstrings.newOperation }));
      await user.tab();
      act(function focusCommand() {
        screen.getByRole('button', { name: commandName }).focus();
      });
      expect(await screen.findByRole('tooltip')).toHaveTextContent(commandName);
    },
  );

  // Kind: permanent. A wide sidebar prints the names of its controls and shows no tooltip for them.
  it('shows no tooltip for a control whose name the wide sidebar prints', async function wideSidebar() {
    const user = userEvent.setup();
    renderSidebar();
    await user.tab();
    act(function focusControl() {
      screen.getByRole('button', { name: appstrings.settings }).focus();
    });
    await act(async function waitPastTooltipDelay() {
      await new Promise(function afterDelay(resolve) {
        setTimeout(resolve, tooltipWait);
      });
    });
    expect(screen.queryByRole('tooltip')).toBeNull();
  });
});
