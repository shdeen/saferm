import { MantineProvider } from '@mantine/core';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';
import { theme } from './theme';
import {
  chooseDirectory,
  chooseFile,
  getOperationPage,
  getOperationStatuses,
  locateOperation,
  runOperation,
  updateSettings,
} from '../bridge/operations';
import { getVersion, onFailure, onReview, takeReview } from '../bridge/desktop';
import { Outcome } from '../../bindings/github.com/shdeen/saferm/cmd/saferm-app/models';
import { appstrings, formatDate, formatText } from '../shared/text';

vi.mock('../bridge/operations', async function mockBridge() {
  const models = await import('../../bindings/github.com/shdeen/saferm/cmd/saferm-app/models');
  return {
    Outcome: models.Outcome,
    getOperationPage: vi.fn(),
    getOperationStatuses: vi.fn(),
    locateOperation: vi.fn(),
    runOperation: vi.fn(),
    chooseFile: vi.fn(),
    chooseDirectory: vi.fn(),
    updateSettings: vi.fn(),
    directoryExists: vi.fn().mockResolvedValue(true),
    ruleMalformed: vi.fn().mockResolvedValue(false),
    openConfiguration: vi.fn(),
  };
});

vi.mock('../bridge/desktop', function mockDesktop() {
  return {
    takeReview: vi.fn(),
    onReview: vi.fn(),
    onFailure: vi.fn(),
    getVersion: vi.fn(),
    openDocumentation: vi.fn(),
  };
});

/** Represents the pending delete shown on the default history page. */
const pendingAction = {
  id: 1,
  type: 'delete',
  status: 2,
  source: '/Users/test/.draft',
  reason: 'Remove obsolete draft',
  requester: 'Agent',
  createdAt: '2026-11-03T12:00:00Z',
  updatedAt: '2026-11-03T12:00:00Z',
  inProgress: false,
};
/** Provides the completed delete used in successful operation responses. */
const completedAction = { ...pendingAction, status: 1 };
/** Represents a desktop launch with no action to display. */
const noActivation = { id: 0, decision: '', failure: '', result: {} };

/**
 * Describes an action accepted by the history stub, including optional details used by
 * individual cases.
 */
type ListedAction = typeof pendingAction & Record<string, unknown>;

/**
 * Configures the history stub to return the supplied actions on page one with the given total,
 * which defaults to their count.
 */
function listActions(actions: ListedAction[], total = actions.length) {
  vi.mocked(getOperationPage).mockResolvedValue({
    actions,
    total,
    pending: actions.filter(function pendingListed(action) {
      return action.status === 2;
    }).length,
    page: 1,
    pageSize: 20,
  });
}

/** Returns a completed operation response containing the supplied result. */
function makeCompleted(result = {}) {
  return { result, error: '', outcome: Outcome.Completed };
}

/** Returns a failed operation response containing the diagnostic and any partial result. */
function makeFailed(error: string, result = {}) {
  return { result, error, outcome: Outcome.Failed };
}

/** Returns a confirmation response containing the supplied question and optional actions. */
function makeQuestion(confirmation: Record<string, unknown>, actions?: ListedAction[]) {
  return {
    result: { actions, confirmation: { defaultYes: false, ...confirmation } },
    error: 'confirmation is required',
    outcome: Outcome.Confirmation,
  } as Awaited<ReturnType<typeof runOperation>>;
}

/** Mounts the desktop app with its theme and returns the render result. */
function renderApp() {
  return render(
    <MantineProvider env="test" theme={theme}>
      <App />
    </MantineProvider>,
  );
}

/** Finds the history row whose first cell contains the requested action ID. */
async function findRow(actionID: number) {
  const idCell = (await screen.findAllByRole('cell', { name: String(actionID) })).find(
    function isFirstCell(cell) {
      return cell.previousElementSibling === null;
    },
  );
  expect(idCell).toBeDefined();
  return idCell!.closest('tr')!;
}

/** The name of the sidebar command that starts each type of operation. */
const commandNames = { delete: appstrings.newDelete, move: appstrings.newMove };

/** Opens the New operation control and selects the requested delete or move command. */
async function startOperation(
  user: ReturnType<typeof userEvent.setup>,
  operationType: keyof typeof commandNames,
) {
  await user.click(await screen.findByRole('button', { name: appstrings.newOperation }));
  await user.click(await screen.findByRole('button', { name: commandNames[operationType] }));
}

/** Supplies the next desktop activation and invokes the app’s registered review handler. */
async function activate(activation: Record<string, unknown>) {
  vi.mocked(takeReview).mockResolvedValueOnce({ ...noActivation, ...activation });
  const launch = vi.mocked(onReview).mock.calls.at(-1)![0];
  await act(async function receiveLaunch() {
    launch();
  });
}

/** Delivers the failure text to the app’s registered desktop failure handler. */
async function reportFailure(failure: string) {
  const receiveFailure = vi.mocked(onFailure).mock.calls.at(-1)![0];
  await act(async function receiveReport() {
    receiveFailure(failure);
  });
}

/** Resets operation mocks and supplies the initial history page, status codes, and desktop responses. */
beforeEach(function prepareBridge() {
  vi.mocked(runOperation).mockReset();
  vi.mocked(locateOperation).mockReset();
  vi.mocked(chooseFile).mockReset();
  vi.mocked(chooseDirectory).mockReset();
  vi.mocked(takeReview).mockResolvedValue(noActivation);
  vi.mocked(onReview).mockReturnValue(function unsubscribe() {});
  vi.mocked(onFailure).mockReturnValue(function unsubscribe() {});
  vi.mocked(updateSettings).mockReset();
  vi.mocked(getVersion).mockResolvedValue('1.2.3');
  vi.mocked(getOperationStatuses).mockResolvedValue({
    completed: 1,
    pending: 2,
    denied: 3,
    restored: 4,
    purged: 5,
    failed: 6,
  });
  listActions([pendingAction], 45);
  vi.mocked(runOperation).mockResolvedValue(makeCompleted({ actions: [completedAction] }));
});

afterEach(cleanup);

describe('History list', function historyListTests() {
  // Kind: permanent. A row shows what identifies its record, with both paths of a move.
  it('shows the ID, status, paths, reason, and requester of each record', async function recordFields() {
    const move = {
      ...completedAction,
      id: 7,
      type: 'move',
      source: '/Users/test/drafts/brief.txt',
      destination: '/Users/test/sent/brief.txt',
      reason: 'File the brief',
    };
    const unattributed = {
      ...completedAction,
      id: 8,
      reason: 'Remove a log',
      requester: undefined,
    };
    listActions([pendingAction, move, unattributed as unknown as ListedAction]);
    renderApp();
    const moveRow = await findRow(7);
    expect(moveRow).toHaveTextContent(move.source);
    expect(moveRow).toHaveTextContent(move.destination);
    expect(within(moveRow).getByText(move.reason)).toBeVisible();
    expect(within(moveRow).getByText(appstrings.status.completed)).toBeVisible();
    expect(moveRow).toHaveTextContent(move.requester);
    const unattributedRow = await findRow(8);
    expect(unattributedRow).not.toHaveTextContent(move.requester);
    expect(unattributedRow).toHaveTextContent(pendingAction.source);
  });

  // Kind: permanent. The list discloses the review details that a record has, one record at a time.
  it('discloses the rule, blocker, description, failure, and interruption of a record in the list', async function disclosedDetails() {
    const reviewed = {
      ...pendingAction,
      type: 'move',
      destination: '/Users/test/sent',
      reviewRule: '/protected/*',
      blockerID: 12,
      description: 'Agreed with the editor',
      failure: '2026-11-03T12:00:00Z move: file transfer failed',
      inProgress: true,
    };
    const described = {
      ...completedAction,
      id: 2,
      reason: 'Remove a log',
      description: 'Kept for the tax return',
    };
    listActions([reviewed, described]);
    const user = userEvent.setup();
    renderApp();
    await findRow(1);
    const historyTable = screen.getByRole('table');
    expect(within(historyTable).queryByText(reviewed.reviewRule)).toBeNull();
    await user.click(screen.getByRole('button', { name: `${appstrings.details} #1` }));
    expect(within(historyTable).getByText(reviewed.reviewRule)).toBeVisible();
    expect(within(historyTable).getByText('#12')).toBeVisible();
    expect(within(historyTable).getByText(reviewed.description)).toBeVisible();
    expect(within(historyTable).getByText(reviewed.failure)).toBeVisible();
    expect(within(historyTable).getByText(appstrings.busyDescription)).toBeVisible();
    await user.click(screen.getByRole('button', { name: `${appstrings.details} #2` }));
    expect(within(historyTable).getByText(described.description)).toBeVisible();
    expect(within(historyTable).queryByText(appstrings.reviewRule)).toBeNull();
    expect(within(historyTable).queryByText(appstrings.failure)).toBeNull();
    expect(within(historyTable).queryByText(reviewed.reviewRule)).toBeNull();
  });

  // Kind: permanent. The list discloses the stored decision, last operation, and resolution time of a record.
  it('discloses the decision, last operation, and resolution time of a record', async function storedDetails() {
    const resolved = {
      ...completedAction,
      decision: 'approve',
      operation: 'delete',
      resolvedAt: '2026-11-05T14:00:00Z',
    };
    listActions([
      resolved,
      { ...pendingAction, id: 2, reason: 'Still waiting', reviewRule: '*.pem' },
    ]);
    const user = userEvent.setup();
    renderApp();
    await findRow(1);
    const historyTable = screen.getByRole('table');
    await user.click(screen.getByRole('button', { name: `${appstrings.details} #1` }));
    for (const [label, value] of [
      [appstrings.decision, resolved.decision],
      [appstrings.lastOperation, resolved.operation],
      [appstrings.resolved, formatDate(resolved.resolvedAt)],
    ]) {
      const fieldLabel = within(historyTable).getByText(label, { selector: 'dt' });
      expect(within(fieldLabel.parentElement!).getByText(value)).toBeVisible();
    }
    await user.click(screen.getByRole('button', { name: `${appstrings.details} #2` }));
    expect(within(historyTable).getByText('*.pem')).toBeVisible();
    expect(within(historyTable).queryByText(appstrings.resolved, { selector: 'dt' })).toBeNull();
    expect(within(historyTable).queryByText(appstrings.decision, { selector: 'dt' })).toBeNull();
  });

  // Kind: permanent. A decision that succeeds refreshes the row, closes its review, and opens nothing.
  it.each(['approve', 'deny'])(
    'carries out %s from the row, closes the disclosed review, and shows the new status',
    async function decisionFromRow(decision) {
      listActions([{ ...pendingAction, reviewRule: '*.pem' }]);
      const user = userEvent.setup();
      renderApp();
      await user.click(await screen.findByRole('button', { name: `${appstrings.details} #1` }));
      const decided = {
        ...pendingAction,
        reviewRule: '*.pem',
        status: decision === 'approve' ? 1 : 3,
      };
      vi.mocked(runOperation).mockResolvedValue(makeCompleted({ actions: [decided] }));
      listActions([decided]);
      await user.click(
        screen.getByRole('button', { name: appstrings[decision as 'approve' | 'deny'] }),
      );
      const recordRow = await findRow(1);
      await waitFor(function decisionShown() {
        expect(
          within(recordRow).getByText(
            appstrings.status[decision === 'approve' ? 'completed' : 'denied'],
          ),
        ).toBeVisible();
      });
      expect(runOperation).toHaveBeenCalledWith({
        Command: 'dispose',
        ID: '1',
        Decision: decision,
      });
      expect(screen.queryByText('*.pem')).toBeNull();
      expect(screen.queryByRole('dialog')).toBeNull();
      await waitFor(function rowFocused() {
        expect(recordRow).toHaveFocus();
      });
    },
  );

  // Kind: permanent. A decision that fails shows its error, its problems, and its partial result in one message.
  it('shows the error, problems, and partial result of a failed decision in one message', async function failedDecision() {
    const occupyingDelete = { ...completedAction, id: 2 };
    vi.mocked(runOperation).mockResolvedValue(
      makeFailed('Unable to transfer the item', {
        actions: [occupyingDelete, pendingAction],
        problems: ['Permission denied at /Users/test/.draft'],
      }),
    );
    const user = userEvent.setup();
    renderApp();
    await user.click(await screen.findByRole('button', { name: appstrings.approve }));
    const message = await screen.findByRole('dialog', { name: appstrings.requestFailed });
    expect(within(message).getByText('Unable to transfer the item')).toBeVisible();
    expect(within(message).getByText('Permission denied at /Users/test/.draft')).toBeVisible();
    expect(
      within(message).getByText(
        formatText(appstrings.resultAction, { id: 2, status: appstrings.status.completed }),
      ),
    ).toBeVisible();
    expect(
      within(message).getByText(
        formatText(appstrings.resultAction, { id: 1, status: appstrings.status.pending }),
      ),
    ).toBeVisible();
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    await user.click(within(message).getByRole('button', { name: appstrings.close }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByRole('button', { name: appstrings.approve })).toBeEnabled();
  });

  // Kind: permanent. A failure that left an action out of history shows where that action's item went, and no ID.
  it.each(['delete', 'move'])(
    'shows the recovery location of a %s that could not be recorded',
    async function unrecordedAction(operationType) {
      const recoveryLocation: Record<string, string> =
        operationType === 'move'
          ? { destination: '/Users/test/archive/occupant' }
          : { trashPath: '/Users/test/.saferm/trash', trashID: 'trash-item-9' };
      const unrecorded = {
        ...completedAction,
        id: 0,
        type: operationType,
        source: '/Users/test/occupant',
        ...recoveryLocation,
      };
      vi.mocked(runOperation).mockResolvedValue(
        makeFailed('its result could not be saved', { actions: [unrecorded] }),
      );
      const user = userEvent.setup();
      renderApp();
      await user.click(await screen.findByRole('button', { name: appstrings.approve }));
      const message = await screen.findByRole('dialog', { name: appstrings.requestFailed });
      expect(within(message).getByText('its result could not be saved')).toBeVisible();
      expect(
        within(message).getByText(
          formatText(appstrings.unrecordedAction, { status: appstrings.status.completed }),
        ),
      ).toBeVisible();
      expect(within(message).getByText(unrecorded.source)).toBeVisible();
      for (const recoveryValue of Object.values(recoveryLocation))
        expect(within(message).getByText(recoveryValue)).toBeVisible();
      expect(within(message).queryByText(/#0/)).toBeNull();
    },
  );

  // Kind: permanent. A linked decision asks once; only Yes sends the confirmed request.
  it.each([
    ['approve', 'confirm'],
    ['approve', 'cancel'],
    ['approve', 'close'],
    ['deny', 'confirm'],
    ['deny', 'cancel'],
    ['deny', 'close'],
  ])('asks before linked %s with answer %s', async function linkedConsent(decision, answer) {
    const path = '/Users/test/$& $$ {{.MoveID}} {{.BlockerID}} (y/N)';
    const move = { ...pendingAction, type: 'move', blockerID: 12 };
    const decidedActions = [
      { ...move, status: 3 },
      { ...pendingAction, id: 12, status: 3 },
    ];
    listActions([move]);
    vi.mocked(runOperation)
      .mockResolvedValueOnce(
        makeQuestion(
          { prompt: '{{.MoveID}} / {{.BlockerID}} / {{.Path}}', path, moveID: 1, blockerID: 12 },
          [move, { ...pendingAction, id: 12 }],
        ),
      )
      .mockResolvedValueOnce(makeCompleted({ actions: decidedActions }));
    const user = userEvent.setup();
    renderApp();
    await user.click(
      await screen.findByRole('button', { name: appstrings[decision as 'approve' | 'deny'] }),
    );
    const dialog = await screen.findByRole('dialog', { name: appstrings.confirmationTitle });
    expect(dialog).toHaveTextContent(`1 / 12 / ${path}`);
    expect(runOperation).toHaveBeenCalledTimes(1);
    expect(within(await findRow(1)).getByText(appstrings.status.pending)).toBeVisible();
    if (answer === 'confirm') listActions(decidedActions);
    if (answer === 'close') await user.keyboard('{Escape}');
    else
      await user.click(
        within(dialog).getByRole('button', { name: appstrings[answer as 'confirm' | 'cancel'] }),
      );
    if (answer === 'confirm') {
      await waitFor(function decisionRefreshes() {
        expect(runOperation).toHaveBeenLastCalledWith({
          Command: 'dispose',
          ID: '1',
          Decision: decision,
          Confirmed: true,
          ConfirmedOccupant: null,
        });
        expect(
          within(screen.getByRole('table')).getAllByText(appstrings.status.denied),
        ).toHaveLength(2);
      });
    } else {
      expect(runOperation).toHaveBeenCalledTimes(1);
      expect(within(await findRow(1)).getByText(appstrings.status.pending)).toBeVisible();
      expect(screen.getByRole('button', { name: appstrings.approve })).toBeEnabled();
    }
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  // Kind: permanent. A question's confirm control sends one confirmed request when it is activated twice.
  it('sends one confirmed request when Yes is activated twice', async function confirmedOnce() {
    let finishDecision!: () => void;
    const slowDecision = new Promise<Awaited<ReturnType<typeof runOperation>>>(
      function waitForDecision(resolve) {
        finishDecision = function resolveDecision() {
          resolve(makeCompleted({ actions: [completedAction] }));
        };
      },
    );
    vi.mocked(runOperation)
      .mockResolvedValueOnce(
        makeQuestion({ prompt: '{{.Path}}?', path: '/occupied', moveID: 1, blockerID: 2 }),
      )
      .mockReturnValueOnce(slowDecision as ReturnType<typeof runOperation>);
    renderApp();
    fireEvent.click(await screen.findByRole('button', { name: appstrings.approve }));
    const confirmControl = within(
      await screen.findByRole('dialog', { name: appstrings.confirmationTitle }),
    ).getByRole('button', { name: appstrings.confirm });
    fireEvent.click(confirmControl);
    fireEvent.click(confirmControl);
    await act(async function completeDecision() {
      finishDecision();
    });
    expect(runOperation).toHaveBeenCalledTimes(2);
  });

  // Permanent: the default page size is twenty and navigation requests the next page.
  it('requests twenty operations and supports the next page', async function changePage() {
    const user = userEvent.setup();
    renderApp();
    await screen.findByText('Remove obsolete draft');
    expect(getOperationPage).toHaveBeenCalledWith('', '', 1, 20);
    await user.click(screen.getByRole('button', { name: '2' }));
    await waitFor(function checkPage() {
      expect(getOperationPage).toHaveBeenCalledWith('', '', 2, 20);
    });
  });

  // Permanent: a partial purge does not resubmit already purged items on retry.
  it('retries only remaining eligible items after a partial purge', async function retryPartialPurge() {
    const firstAction = { ...completedAction };
    const secondAction = { ...completedAction, id: 2, source: '/Users/test/second' };
    listActions([firstAction, secondAction]);
    vi.mocked(runOperation).mockResolvedValueOnce(
      makeFailed('Partial failure', {
        actions: [{ ...firstAction, status: 5 }],
        problems: ['Second file is busy'],
      }),
    );
    const user = userEvent.setup();
    renderApp();
    await user.click(
      await screen.findByRole('checkbox', {
        name: formatText(appstrings.selectOperation, { id: 1 }),
      }),
    );
    await user.click(
      screen.getByRole('checkbox', { name: formatText(appstrings.selectOperation, { id: 2 }) }),
    );
    await user.click(
      screen.getByRole('button', { name: formatText(appstrings.purgeSelected, { count: 2 }) }),
    );
    listActions([{ ...firstAction, status: 5 }, secondAction]);
    await user.click(
      within(screen.getByRole('dialog', { name: appstrings.purgeTitle })).getByRole('button', {
        name: appstrings.purge,
      }),
    );
    const message = await screen.findByRole('dialog', { name: appstrings.requestFailed });
    expect(within(message).getByText('Second file is busy')).toBeVisible();
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    await user.click(within(message).getByRole('button', { name: appstrings.close }));
    await user.click(
      screen.getByRole('button', { name: formatText(appstrings.purgeSelected, { count: 1 }) }),
    );
    vi.mocked(runOperation).mockResolvedValueOnce(
      makeCompleted({ actions: [{ ...secondAction, status: 5 }] }),
    );
    await user.click(
      within(screen.getByRole('dialog', { name: appstrings.purgeTitle })).getByRole('button', {
        name: appstrings.purge,
      }),
    );
    await waitFor(function onlyRemainingID() {
      expect(runOperation).toHaveBeenLastCalledWith({ Command: 'purge', IDs: ['2'] });
    });
  });
});

describe('History list presentation', function presentationTests() {
  const move = {
    ...completedAction,
    id: 7,
    type: 'move',
    source: '/Users/test/drafts/brief.txt',
    destination: '/Users/test/sent/brief.txt',
    reason: 'File the brief',
  };
  const unattributed = {
    ...completedAction,
    id: 8,
    reason: 'Remove a log',
    requester: undefined,
  } as unknown as ListedAction;

  /** Reports whether the first element comes before the second in the document. */
  function precedes(earlier: Element, later: Element) {
    return Boolean(earlier.compareDocumentPosition(later) & Node.DOCUMENT_POSITION_FOLLOWING);
  }

  // Kind: permanent. A row begins with the ID of its record, printed as the number alone, in a column that has a programmatic name.
  it('begins a row with the ID of its record as a number alone', async function idColumn() {
    renderApp();
    const recordRow = await findRow(1);
    expect(within(recordRow).getAllByRole('cell')[0]).toHaveTextContent(/^1$/);
    expect(screen.getAllByRole('columnheader')[0]).toHaveAccessibleName(appstrings.idLabel);
  });

  // Kind: permanent. The request date and its time are in one cell, with the time on a line of its own under the date.
  it('shows the request date in one cell, with the time on its own line and no joining word', async function requestDate() {
    renderApp();
    const recordRow = await findRow(1);
    const requested = new Date(pendingAction.createdAt);
    const dateLine = within(recordRow).getByText(
      requested.toLocaleDateString(undefined, { dateStyle: 'medium' }),
    );
    const timeLine = within(recordRow).getByText(
      requested.toLocaleTimeString(undefined, { timeStyle: 'short' }),
    );
    expect(precedes(dateLine, timeLine)).toBe(true);
    expect(dateLine.contains(timeLine)).toBe(false);
    expect(dateLine.closest('td')).toContainElement(timeLine);
  });

  // Kind: permanent. A row names its type once, through an icon that differs between a delete and a move.
  it('names the type of a record once, with a different icon for a delete and a move', async function typeIcon() {
    listActions([pendingAction, move]);
    renderApp();
    const moveIcons = within(await findRow(7)).getAllByRole('img', { name: appstrings.type.move });
    const deleteIcons = within(await findRow(1)).getAllByRole('img', {
      name: appstrings.type.delete,
    });
    expect(moveIcons).toHaveLength(1);
    expect(deleteIcons).toHaveLength(1);
    expect(moveIcons[0].innerHTML).not.toBe(deleteIcons[0].innerHTML);
  });

  // Kind: permanent. A row prints each path once: the name of the item appears with its path and nowhere else.
  it('prints the name of an item once for each path of its row', async function pathsOnce() {
    listActions([pendingAction, move]);
    renderApp();
    expect((await findRow(1)).textContent!.split('.draft')).toHaveLength(2);
    expect((await findRow(7)).textContent!.split('brief.txt')).toHaveLength(3);
  });

  // Kind: permanent. The requester has a column of its own, and the cell of a record without a requester is empty.
  it('shows the requester in its own column and leaves it empty for a record without one', async function requesterColumn() {
    listActions([pendingAction, move, unattributed]);
    renderApp();
    const attributedRow = await findRow(7);
    const requesterColumn = screen
      .getAllByRole('columnheader')
      .findIndex(function requesterHeading(heading) {
        return heading.textContent === appstrings.requester;
      });
    expect(requesterColumn).toBeGreaterThan(0);
    expect(within(attributedRow).getAllByRole('cell')[requesterColumn].textContent).toBe('Agent');
    expect(within(await findRow(8)).getAllByRole('cell')[requesterColumn].textContent).toBe('');
  });

  // Kind: permanent. Every column has a programmatic name, including the columns of the items and of the controls.
  it('names every column of the list', async function columnNames() {
    renderApp();
    await findRow(1);
    for (const heading of screen.getAllByRole('columnheader'))
      expect(heading).toHaveAccessibleName();
    expect(screen.getByRole('columnheader', { name: appstrings.created })).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: appstrings.file })).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: appstrings.statusLabel })).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: appstrings.actions })).toBeInTheDocument();
  });

  // Kind: permanent. Only a record that has details has a details control.
  it('offers the details control only for a record that has details', async function detailsControl() {
    listActions([
      { ...pendingAction, reviewRule: '*.pem' },
      { ...completedAction, id: 2, reason: 'Remove a log' },
      { ...completedAction, id: 3, reason: 'Remove a cache', operation: 'delete' },
    ]);
    renderApp();
    await findRow(2);
    expect(screen.getByRole('button', { name: `${appstrings.details} #1` })).toBeEnabled();
    expect(screen.getByRole('button', { name: `${appstrings.details} #3` })).toBeEnabled();
    expect(screen.queryByRole('button', { name: `${appstrings.details} #2` })).toBeNull();
  });

  // Kind: permanent. Disclosed details are in a row of their own, directly under the row of their record.
  it('discloses details in a row of their own under the row of their record', async function detailsRow() {
    listActions([
      { ...pendingAction, reviewRule: '*.pem' },
      { ...completedAction, id: 2, reason: 'Remove a log' },
    ]);
    const user = userEvent.setup();
    renderApp();
    const recordRow = await findRow(1);
    await user.click(screen.getByRole('button', { name: `${appstrings.details} #1` }));
    const detailsRow = screen.getByText('*.pem').closest('tr');
    expect(detailsRow).not.toBe(recordRow);
    expect(recordRow.nextElementSibling).toBe(detailsRow);
    expect(detailsRow!.nextElementSibling).toBe(await findRow(2));
  });

  // Kind: permanent. The recorded trash directory and trash item are disclosed for an interrupted delete, and not for a routine one.
  it('discloses the recorded trash location only while an operation on a delete is in progress or was interrupted', async function trashLocation() {
    const interrupted = {
      ...completedAction,
      inProgress: true,
      trashPath: '/Users/test/.saferm/trash',
      trashID: 'trash-item-7',
    };
    const routine = {
      ...completedAction,
      id: 2,
      description: 'Kept for the tax return',
      trashPath: '/Users/test/.saferm/older-trash',
      trashID: 'trash-item-8',
    };
    listActions([interrupted, routine]);
    const user = userEvent.setup();
    renderApp();
    await user.click(await screen.findByRole('button', { name: `${appstrings.details} #1` }));
    for (const [label, value] of [
      [appstrings.trashPath, interrupted.trashPath],
      [appstrings.trashID, interrupted.trashID],
    ]) {
      const fieldLabel = screen.getByText(label, { selector: 'dt' });
      expect(within(fieldLabel.parentElement!).getByText(value)).toBeVisible();
    }
    await user.click(screen.getByRole('button', { name: `${appstrings.details} #2` }));
    expect(screen.getByText(routine.description)).toBeVisible();
    expect(screen.queryByText(routine.trashID)).toBeNull();
    expect(screen.queryByText(routine.trashPath)).toBeNull();
  });

  // Kind: permanent. A pending row offers Approve first, Deny second, and the details control after them.
  it('orders the controls of a pending row as Approve, Deny, and details', async function controlOrder() {
    listActions([{ ...pendingAction, reviewRule: '*.pem' }]);
    renderApp();
    const recordRow = await findRow(1);
    const approveControl = within(recordRow).getByRole('button', { name: appstrings.approve });
    const denyControl = within(recordRow).getByRole('button', { name: appstrings.deny });
    const detailsControl = within(recordRow).getByRole('button', {
      name: `${appstrings.details} #1`,
    });
    expect(precedes(approveControl, denyControl)).toBe(true);
    expect(precedes(denyControl, detailsControl)).toBe(true);
  });

  // Kind: permanent. A row control shows its name in a tooltip when the keyboard focuses it.
  it.each([
    ['approve', pendingAction],
    ['deny', pendingAction],
    ['restore', completedAction],
  ] as const)(
    'shows the name of the %s control in a tooltip on keyboard focus',
    async function controlTooltip(controlName, action) {
      listActions([action]);
      const user = userEvent.setup();
      renderApp();
      const control = within(await findRow(1)).getByRole('button', {
        name: appstrings[controlName],
      });
      await user.tab();
      act(function focusControl() {
        control.focus();
      });
      expect(await screen.findByRole('tooltip')).toHaveTextContent(appstrings[controlName]);
    },
  );

  // Kind: permanent. The sidebar holds the control that starts a new operation, ahead of the navigation.
  it('holds the control for a new operation in the sidebar ahead of the navigation', async function newOperationPlace() {
    renderApp();
    await findRow(1);
    const sidebar = screen.getByRole('complementary');
    const control = within(sidebar).getByRole('button', { name: appstrings.newOperation });
    expect(precedes(control, within(sidebar).getByRole('navigation'))).toBe(true);
  });

  // Kind: permanent. The two controls that turn the page are named; the one that can act shows its name in a tooltip on keyboard focus and turns the page.
  it('names the two controls that turn the page', async function pageControls() {
    const user = userEvent.setup();
    renderApp();
    await findRow(1);
    expect(screen.getByRole('button', { name: appstrings.previousPage })).toBeDisabled();
    const nextPage = screen.getByRole('button', { name: appstrings.nextPage });
    await user.tab();
    act(function focusControl() {
      nextPage.focus();
    });
    expect(await screen.findByRole('tooltip')).toHaveTextContent(appstrings.nextPage);
    await user.click(nextPage);
    await waitFor(function checkPage() {
      expect(getOperationPage).toHaveBeenCalledWith('', '', 2, 20);
    });
  });

  // Kind: permanent. The control that permanently deletes the checked records is in the list's pane, and not in the sidebar.
  it('keeps permanent deletion with the list and out of the sidebar', async function purgeControlPlace() {
    listActions([completedAction]);
    const user = userEvent.setup();
    renderApp();
    await user.click(
      await screen.findByRole('checkbox', {
        name: formatText(appstrings.selectOperation, { id: 1 }),
      }),
    );
    const purgeControl = screen.getByRole('button', {
      name: formatText(appstrings.purgeSelected, { count: 1 }),
    });
    expect(screen.getByRole('main')).toContainElement(purgeControl);
    expect(precedes(purgeControl, screen.getByRole('table'))).toBe(true);
    expect(screen.getByRole('complementary')).not.toContainElement(purgeControl);
  });
});

describe('Form and question presentation', function formPresentationTests() {
  // Kind: permanent. Every control of a creation form has an accessible name, and every field has a placeholder.
  it('names every control of a form and gives every field a label and a placeholder', async function namedControls() {
    const user = userEvent.setup();
    renderApp();
    await startOperation(user, 'move');
    const form = screen.getByRole('dialog');
    for (const control of within(form).getAllByRole('button'))
      expect(control).toHaveAccessibleName();
    const fields = within(form).getAllByRole('textbox');
    expect(fields).toHaveLength(3);
    for (const field of fields) {
      expect(field).toHaveAccessibleName();
      expect(field.getAttribute('placeholder')).toBeTruthy();
    }
    await user.type(fields[0], '/Users/test/source');
    expect(fields[0]).toHaveAccessibleName(new RegExp(appstrings.source));
  });

  // Kind: permanent. The submit control of a form shows its name in a tooltip when the keyboard focuses it.
  it.each([
    ['delete', appstrings.deleteSubmit],
    ['move', appstrings.moveSubmit],
  ] as const)(
    'shows the name of the submit control of the %s form in a tooltip',
    async function submitTooltip(operationType, submitName) {
      const user = userEvent.setup();
      renderApp();
      await startOperation(user, operationType);
      const form = screen.getByRole('dialog');
      for (const field of within(form).getAllByRole('textbox'))
        await user.type(field, '/Users/test/item');
      const submitControl = within(form).getByRole('button', { name: submitName });
      act(function focusSubmit() {
        submitControl.focus();
      });
      expect(await screen.findByRole('tooltip')).toHaveTextContent(submitName);
    },
  );

  // Kind: permanent. The error of a picker is shown with the field that the picker belongs to.
  it('shows the error of a failed picker with its own field', async function pickerError() {
    vi.mocked(chooseFile).mockRejectedValue(new Error('the picker could not be opened'));
    const user = userEvent.setup();
    renderApp();
    await startOperation(user, 'move');
    const form = screen.getByRole('dialog');
    const sourceField = within(form).getByRole('textbox', { name: new RegExp(appstrings.source) });
    const destinationField = within(form).getByRole('textbox', {
      name: new RegExp(appstrings.destination),
    });
    await user.type(sourceField, '/Users/test/source');
    await user.click(
      within(form).getAllByRole('button', { name: new RegExp(appstrings.chooseFile) })[1],
    );
    await waitFor(function errorShown() {
      expect(destinationField).toHaveAccessibleDescription(/the picker could not be opened/);
    });
    expect(destinationField).toBeInvalid();
    expect(sourceField).not.toBeInvalid();
    expect(sourceField).not.toHaveAccessibleDescription(/the picker could not be opened/);
  });

  // Kind: permanent. Every button of a dialog that has a title has an accessible name.
  it('gives every button of a titled dialog an accessible name', async function namedDialogButtons() {
    listActions([completedAction]);
    const user = userEvent.setup();
    renderApp();
    await user.click(within(await findRow(1)).getByRole('button', { name: appstrings.restore }));
    const restoreDialog = screen.getByRole('dialog', { name: appstrings.restoreTitle });
    for (const dialogButton of within(restoreDialog).getAllByRole('button'))
      expect(dialogButton).toHaveAccessibleName();
  });

  // Kind: permanent. A question holds its path once, in an element that holds the whole path and nothing else.
  it('sets the path of a question apart in an element of its own', async function questionPath() {
    const destination = '/Users/test/archive of drafts/brief.txt';
    vi.mocked(runOperation).mockResolvedValueOnce(
      makeQuestion({ prompt: 'Replace the item at {{.Path}} with yours?', path: destination }),
    );
    const user = userEvent.setup();
    renderApp();
    await startOperation(user, 'move');
    const form = screen.getByRole('dialog');
    const [sourceField, destinationField, reasonField] = within(form).getAllByRole('textbox');
    await user.type(sourceField, '/Users/test/brief.txt');
    await user.type(destinationField, destination);
    await user.type(reasonField, 'Organize files');
    await user.click(within(form).getByRole('button', { name: appstrings.moveSubmit }));
    const question = await screen.findByRole('dialog', { name: appstrings.confirmationTitle });
    const pathHolders = Array.from(question.querySelectorAll('*')).filter(
      function holdsPath(element) {
        return element.textContent === destination;
      },
    );
    expect(pathHolders.length).toBeGreaterThan(0);
    expect(question.textContent!.split(destination)).toHaveLength(2);
    expect(question).toHaveTextContent(`Replace the item at ${destination} with yours?`);
  });
});

describe('Record named by a launch', function launchTests() {
  // Kind: permanent. A launch shows the record's page under the filters that include it, with its row in focus.
  it('shows the page of the named record, clears a filter that excludes it, and focuses its row', async function revealRecord() {
    const user = userEvent.setup();
    renderApp();
    await findRow(1);
    await user.click(screen.getByRole('textbox', { name: appstrings.statusFilter }));
    await user.click(screen.getByRole('option', { name: appstrings.status.pending }));
    await user.click(screen.getByRole('textbox', { name: appstrings.typeFilter }));
    await user.click(screen.getByRole('option', { name: appstrings.type.delete }));
    await user.click(screen.getByRole('button', { name: appstrings.settings }));
    const named = { ...completedAction, id: 99, reason: 'Named by a notification' };
    vi.mocked(locateOperation).mockResolvedValue({
      exists: true,
      typeFilter: 'delete',
      statusFilter: '',
      page: 3,
    });
    listActions([pendingAction, named], 45);
    await activate({ id: 99 });
    const recordRow = await findRow(99);
    await waitFor(function rowFocused() {
      expect(recordRow).toHaveFocus();
    });
    expect(locateOperation).toHaveBeenCalledWith(99, 'delete', 'pending', 20);
    expect(getOperationPage).toHaveBeenLastCalledWith('delete', '', 3, 20);
    expect(recordRow.scrollIntoView).toHaveBeenCalled();
    expect(within(recordRow).getByRole('button', { name: appstrings.restore })).toBeEnabled();
    expect(within(recordRow).queryByRole('button', { name: appstrings.approve })).toBeNull();
    expect(runOperation).not.toHaveBeenCalledWith(expect.objectContaining({ Command: 'dispose' }));
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  // Kind: permanent. The named row keeps focus through a refresh of the list.
  it('keeps focus on the named row when the list refreshes', async function focusThroughRefresh() {
    vi.mocked(locateOperation).mockResolvedValue({
      exists: true,
      typeFilter: '',
      statusFilter: '',
      page: 1,
    });
    renderApp();
    await findRow(1);
    await activate({ id: 1 });
    await waitFor(async function rowFocused() {
      expect(await findRow(1)).toHaveFocus();
    });
    const refreshes = vi.mocked(getOperationPage).mock.calls.length;
    listActions([{ ...pendingAction, id: 2, reason: 'Newer request' }, pendingAction], 45);
    fireEvent.focus(window);
    await findRow(2);
    expect(vi.mocked(getOperationPage).mock.calls.length).toBeGreaterThan(refreshes);
    expect(await findRow(1)).toHaveFocus();
  });

  // Kind: permanent. Of two launches, the later one's row is shown, also when the earlier lookup finishes last.
  it('settles on the later of two launches when the earlier lookup finishes last', async function laterLaunch() {
    let finishEarlier!: () => void;
    const earlierLookup = new Promise<Awaited<ReturnType<typeof locateOperation>>>(
      function waitForLookup(resolve) {
        finishEarlier = function resolveLookup() {
          resolve({ exists: true, typeFilter: '', statusFilter: '', page: 2 });
        };
      },
    );
    vi.mocked(locateOperation)
      .mockReturnValueOnce(earlierLookup as ReturnType<typeof locateOperation>)
      .mockResolvedValueOnce({ exists: true, typeFilter: '', statusFilter: '', page: 1 });
    listActions([pendingAction, { ...completedAction, id: 5, reason: 'Later record' }], 45);
    renderApp();
    await findRow(1);
    await activate({ id: 1 });
    await activate({ id: 5 });
    await waitFor(async function laterFocused() {
      expect(await findRow(5)).toHaveFocus();
    });
    await act(async function completeEarlier() {
      finishEarlier();
    });
    expect(await findRow(5)).toHaveFocus();
    expect(getOperationPage).not.toHaveBeenCalledWith('', '', 2, 20);
  });

  // Kind: permanent. A record that history no longer holds is named in one message, and the list stays as it was.
  it('names a record that no longer exists and leaves the list as it was', async function missingRecord() {
    vi.mocked(locateOperation).mockResolvedValue({
      exists: false,
      typeFilter: '',
      statusFilter: '',
      page: 0,
    });
    renderApp();
    await findRow(1);
    const requests = vi.mocked(getOperationPage).mock.calls.length;
    await activate({ id: 404 });
    const message = await screen.findByRole('dialog');
    expect(
      within(message).getByText(formatText(appstrings.unavailableOperation, { id: 404 })),
    ).toBeVisible();
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    expect(vi.mocked(getOperationPage).mock.calls.length).toBe(requests);
    expect(runOperation).not.toHaveBeenCalled();
    expect(await findRow(1)).toBeVisible();
  });

  // Kind: permanent. A launch with a decision shows the handed-over question; only Yes sends the confirmed decision.
  it.each(['confirm', 'cancel'])(
    'asks the question of a launched decision once and honors %s',
    async function launchedDecision(answer) {
      const move = { ...pendingAction, type: 'move', blockerID: 12 };
      listActions([move]);
      vi.mocked(locateOperation).mockResolvedValue({
        exists: true,
        typeFilter: '',
        statusFilter: '',
        page: 1,
      });
      vi.mocked(runOperation).mockImplementation(async function answerRequest(request) {
        if (request.Command !== 'view') return makeCompleted({ actions: [completedAction] });
        return makeCompleted({
          actions: [request.ID === '12' ? { ...pendingAction, id: 12 } : move],
        });
      });
      const user = userEvent.setup();
      renderApp();
      await findRow(1);
      await activate({
        id: 1,
        decision: 'deny',
        result: {
          actions: [move],
          confirmation: {
            prompt: 'Deny #{{.MoveID}} and #{{.BlockerID}} of {{.Path}}?',
            path: '/occupied',
            moveID: 1,
            blockerID: 12,
            defaultYes: false,
          },
        },
      });
      const dialog = await screen.findByRole('dialog', { name: appstrings.confirmationTitle });
      expect(dialog).toHaveTextContent('Deny #1 and #12 of /occupied?');
      expect(screen.getAllByRole('dialog')).toHaveLength(1);
      const decisions = expect.objectContaining({ Command: 'dispose' });
      expect(runOperation).not.toHaveBeenCalledWith(decisions);
      await user.click(
        within(dialog).getByRole('button', { name: appstrings[answer as 'confirm' | 'cancel'] }),
      );
      if (answer === 'confirm') {
        await waitFor(function decisionSent() {
          expect(runOperation).toHaveBeenCalledWith({
            Command: 'dispose',
            ID: '1',
            Decision: 'deny',
            Confirmed: true,
            ConfirmedOccupant: null,
          });
        });
        expect(
          vi.mocked(runOperation).mock.calls.filter(function decisionRequest([request]) {
            return request.Command === 'dispose';
          }),
        ).toHaveLength(1);
      } else {
        expect(runOperation).not.toHaveBeenCalledWith(decisions);
      }
      await waitFor(function questionClosed() {
        expect(screen.queryByRole('dialog')).toBeNull();
      });
    },
  );

  // Kind: permanent. A launch that reports a failed decision shows its diagnostic and result, and sends nothing.
  it('shows the diagnostic and result of a launched failure and sends no request', async function launchedFailure() {
    vi.mocked(locateOperation).mockResolvedValue({
      exists: true,
      typeFilter: '',
      statusFilter: '',
      page: 1,
    });
    renderApp();
    await findRow(1);
    await activate({
      id: 1,
      failure: '1 "/Users/test/.draft": not the same item',
      result: { actions: [pendingAction], problems: ['A second problem'] },
    });
    const message = await screen.findByRole('dialog', { name: appstrings.requestFailed });
    expect(
      within(message).getByText(formatText(appstrings.decisionFailed, { id: 1 })),
    ).toBeVisible();
    expect(within(message).getByText('1 "/Users/test/.draft": not the same item')).toBeVisible();
    expect(within(message).getByText('A second problem')).toBeVisible();
    expect(
      within(message).getByText(
        formatText(appstrings.resultAction, { id: 1, status: appstrings.status.pending }),
      ),
    ).toBeVisible();
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    expect(runOperation).not.toHaveBeenCalled();
  });

  // Kind: permanent. A launched failure is shown with its ID and partial result also when its record is gone or cannot be looked up.
  it.each(['missing', 'unreadable'])(
    'shows a launched failure whose record is %s, with its result, and sends no request',
    async function failureWithoutRecord(lookup) {
      if (lookup === 'missing')
        vi.mocked(locateOperation).mockResolvedValue({
          exists: false,
          typeFilter: '',
          statusFilter: '',
          page: 0,
        });
      else vi.mocked(locateOperation).mockRejectedValue(new Error('history could not be read'));
      renderApp();
      await findRow(1);
      await activate({
        id: 15,
        failure: 'the move could not be inspected',
        result: { actions: [{ ...completedAction, id: 5 }] },
      });
      const message = await screen.findByRole('dialog', { name: appstrings.requestFailed });
      expect(
        within(message).getByText(formatText(appstrings.decisionFailed, { id: 15 })),
      ).toBeVisible();
      expect(within(message).getByText('the move could not be inspected')).toBeVisible();
      expect(
        within(message).getByText(
          formatText(appstrings.resultAction, { id: 5, status: appstrings.status.completed }),
        ),
      ).toBeVisible();
      expect(
        within(message).getByText(
          lookup === 'missing'
            ? formatText(appstrings.unavailableOperation, { id: 15 })
            : /history could not be read/,
        ),
      ).toBeVisible();
      expect(screen.getAllByRole('dialog')).toHaveLength(1);
      expect(runOperation).not.toHaveBeenCalled();
    },
  );

  // Kind: permanent. A launch for another record closes the question of an earlier one, whose Yes can no longer be sent.
  it('closes the question of an earlier record when a launch names another record', async function supersededQuestion() {
    const later = { ...completedAction, id: 5, reason: 'Later record' };
    listActions([{ ...pendingAction, type: 'move', blockerID: 12 }, later]);
    vi.mocked(runOperation).mockResolvedValue(
      makeQuestion({ prompt: 'Approve #1 and #12?', moveID: 1, blockerID: 12 }),
    );
    vi.mocked(locateOperation).mockResolvedValue({
      exists: true,
      typeFilter: '',
      statusFilter: '',
      page: 1,
    });
    const user = userEvent.setup();
    renderApp();
    await user.click(await screen.findByRole('button', { name: appstrings.approve }));
    expect(await screen.findByText('Approve #1 and #12?')).toBeVisible();
    await activate({ id: 5 });
    await waitFor(function questionClosed() {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    await waitFor(async function laterFocused() {
      expect(await findRow(5)).toHaveFocus();
    });
    expect(runOperation).toHaveBeenCalledTimes(1);
    expect(runOperation).not.toHaveBeenCalledWith(expect.objectContaining({ Confirmed: true }));
  });

  // Kind: permanent. A launch that names a record closes an unsubmitted form and sends nothing; an empty launch leaves the form.
  it('closes an unsubmitted form for a launch that names a record, and keeps it for an empty launch', async function supersededForm() {
    vi.mocked(locateOperation).mockResolvedValue({
      exists: true,
      typeFilter: '',
      statusFilter: '',
      page: 1,
    });
    const user = userEvent.setup();
    renderApp();
    await startOperation(user, 'delete');
    const sourceField = within(screen.getByRole('dialog')).getByRole('textbox', {
      name: new RegExp(appstrings.source),
    });
    await user.type(sourceField, '/Users/test/source');
    await activate({});
    expect(sourceField).toHaveValue('/Users/test/source');
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    await activate({ id: 1 });
    await waitFor(function formClosed() {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    await waitFor(async function rowFocused() {
      expect(await findRow(1)).toHaveFocus();
    });
    expect(runOperation).not.toHaveBeenCalled();
    expect(getOperationPage).toHaveBeenCalled();
  });

  // Kind: permanent. A launch reads the list again, so a row that was decided elsewhere offers its current controls.
  it('shows the current controls of a named row that is already on the page', async function currentControls() {
    vi.mocked(locateOperation).mockResolvedValue({
      exists: true,
      typeFilter: '',
      statusFilter: '',
      page: 1,
    });
    renderApp();
    const recordRow = await findRow(1);
    expect(within(recordRow).getByRole('button', { name: appstrings.approve })).toBeEnabled();
    listActions([completedAction], 45);
    await activate({ id: 1 });
    await waitFor(function controlsCurrent() {
      expect(within(recordRow).queryByRole('button', { name: appstrings.approve })).toBeNull();
    });
    expect(within(recordRow).getByRole('button', { name: appstrings.restore })).toBeEnabled();
  });

  // Kind: permanent. A launched decision on a record that is no longer pending asks nothing.
  it('asks nothing for a launched decision on a record that was decided elsewhere', async function staleDecision() {
    listActions([completedAction]);
    vi.mocked(locateOperation).mockResolvedValue({
      exists: true,
      typeFilter: '',
      statusFilter: '',
      page: 1,
    });
    vi.mocked(runOperation).mockResolvedValue(makeCompleted({ actions: [completedAction] }));
    renderApp();
    await findRow(1);
    await activate({
      id: 1,
      decision: 'approve',
      result: { confirmation: { prompt: 'Approve #1 and #12?', moveID: 1, blockerID: 12 } },
    });
    await waitFor(async function rowFocused() {
      expect(await findRow(1)).toHaveFocus();
    });
    expect(runOperation).toHaveBeenCalledWith({ Command: 'view', ID: '1' });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(runOperation).not.toHaveBeenCalledWith(expect.objectContaining({ Command: 'dispose' }));
  });

  // Kind: permanent. Launches are taken in the order in which they arrive, so the later one's row is shown also when the earlier hand-over is slow.
  it('settles on the later of two launches when the earlier hand-over finishes last', async function slowHandOver() {
    vi.mocked(locateOperation).mockResolvedValue({
      exists: true,
      typeFilter: '',
      statusFilter: '',
      page: 1,
    });
    listActions([pendingAction, { ...completedAction, id: 5, reason: 'Later record' }], 45);
    renderApp();
    await findRow(1);
    let finishEarlier!: () => void;
    const earlierHandOver = new Promise<Awaited<ReturnType<typeof takeReview>>>(
      function waitForHandOver(resolve) {
        finishEarlier = function resolveHandOver() {
          resolve({ ...noActivation, id: 1 });
        };
      },
    );
    vi.mocked(takeReview)
      .mockReturnValueOnce(earlierHandOver as ReturnType<typeof takeReview>)
      .mockResolvedValueOnce({ ...noActivation, id: 5 });
    const launch = vi.mocked(onReview).mock.calls.at(-1)![0];
    await act(async function receiveLaunches() {
      launch();
      launch();
    });
    await act(async function completeEarlier() {
      finishEarlier();
    });
    await waitFor(async function laterFocused() {
      expect(await findRow(5)).toHaveFocus();
    });
    expect(locateOperation).toHaveBeenLastCalledWith(5, '', '', 20);
  });

  // Kind: permanent. A launch whose hand-over comes back empty does not displace the launch that was handed over.
  it('keeps the launch that was handed over when a second hand-over is empty', async function emptyHandOver() {
    vi.mocked(locateOperation).mockResolvedValue({
      exists: true,
      typeFilter: '',
      statusFilter: '',
      page: 1,
    });
    listActions([pendingAction, { ...completedAction, id: 5, reason: 'Later record' }], 45);
    renderApp();
    await findRow(1);
    vi.mocked(takeReview).mockResolvedValueOnce({ ...noActivation, id: 5 });
    const launch = vi.mocked(onReview).mock.calls.at(-1)![0];
    await act(async function receiveLaunches() {
      launch();
      launch();
    });
    await waitFor(async function handedOverFocused() {
      expect(await findRow(5)).toHaveFocus();
    });
  });

  // Kind: permanent. A launched decision whose occupying delete was decided since asks nothing and shows the move's controls.
  it('asks nothing for a launched decision whose occupying delete was decided elsewhere', async function decidedBlocker() {
    const move = { ...pendingAction, type: 'move', blockerID: 12 };
    listActions([move]);
    vi.mocked(locateOperation).mockResolvedValue({
      exists: true,
      typeFilter: '',
      statusFilter: '',
      page: 1,
    });
    vi.mocked(runOperation).mockImplementation(async function answerRequest(request) {
      return makeCompleted({
        actions: [request.ID === '12' ? { ...completedAction, id: 12 } : move],
      });
    });
    renderApp();
    const recordRow = await findRow(1);
    await activate({
      id: 1,
      decision: 'deny',
      result: { confirmation: { prompt: 'Deny #1 and #12?', moveID: 1, blockerID: 12 } },
    });
    await waitFor(function rowFocused() {
      expect(recordRow).toHaveFocus();
    });
    expect(runOperation).toHaveBeenCalledWith({ Command: 'view', ID: '12' });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(within(recordRow).getByRole('button', { name: appstrings.deny })).toBeEnabled();
    expect(runOperation).not.toHaveBeenCalledWith(expect.objectContaining({ Command: 'dispose' }));
  });

  // Kind: permanent. A launched decision whose record cannot be read shows one message with the ID and the cause, and asks nothing.
  it('reports a launched decision whose record cannot be read, and asks nothing', async function unreadableDecision() {
    listActions([{ ...pendingAction, type: 'move', blockerID: 12 }]);
    vi.mocked(locateOperation).mockResolvedValue({
      exists: true,
      typeFilter: '',
      statusFilter: '',
      page: 1,
    });
    vi.mocked(runOperation).mockResolvedValue(makeFailed('history could not be read'));
    renderApp();
    await findRow(1);
    await activate({
      id: 1,
      decision: 'approve',
      result: { confirmation: { prompt: 'Approve #1 and #12?', moveID: 1, blockerID: 12 } },
    });
    const message = await screen.findByRole('dialog', { name: appstrings.requestFailed });
    expect(
      within(message).getByText(formatText(appstrings.unreadableOperation, { id: 1 })),
    ).toBeVisible();
    expect(within(message).getByText('history could not be read')).toBeVisible();
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    expect(screen.queryByText('Approve #1 and #12?')).toBeNull();
    expect(runOperation).not.toHaveBeenCalledWith(expect.objectContaining({ Command: 'dispose' }));
  });

  // Kind: permanent. The response of a decision that a launch superseded asks nothing and takes no focus; its error is still shown.
  it.each(['question', 'failure'])(
    'handles the late %s of a decision that a launch for another record superseded',
    async function lateResponse(lateOutcome) {
      const later = { ...completedAction, id: 5, reason: 'Later record' };
      listActions([{ ...pendingAction, type: 'move', blockerID: 12 }, later]);
      let finishDecision!: (response: Awaited<ReturnType<typeof runOperation>>) => void;
      vi.mocked(runOperation).mockReturnValue(
        new Promise(function waitForDecision(resolve) {
          finishDecision = resolve;
        }),
      );
      vi.mocked(locateOperation).mockResolvedValue({
        exists: true,
        typeFilter: '',
        statusFilter: '',
        page: 1,
      });
      const user = userEvent.setup();
      renderApp();
      await user.click(await screen.findByRole('button', { name: appstrings.approve }));
      await activate({ id: 5 });
      await waitFor(async function laterFocused() {
        expect(await findRow(5)).toHaveFocus();
      });
      await act(async function completeDecision() {
        finishDecision(
          lateOutcome === 'question'
            ? makeQuestion({ prompt: 'Approve #1 and #12?', moveID: 1, blockerID: 12 })
            : makeFailed('the item changed', { actions: [pendingAction] }),
        );
      });
      if (lateOutcome === 'question') {
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(await findRow(5)).toHaveFocus();
      } else {
        const message = await screen.findByRole('dialog', { name: appstrings.requestFailed });
        expect(within(message).getByText('the item changed')).toBeVisible();
      }
      expect(runOperation).toHaveBeenCalledTimes(1);
    },
  );

  // Kind: permanent. The late failure of a superseded request is shown without discarding the question that a launch brought.
  it('returns to the question of a launch after the late failure of an earlier request is closed', async function lateFailureOverQuestion() {
    const earlier = { ...pendingAction, reason: 'Earlier request' };
    const move = { ...pendingAction, id: 5, type: 'move', blockerID: 12, reason: 'Later move' };
    listActions([earlier, move]);
    let finishDecision!: (response: Awaited<ReturnType<typeof runOperation>>) => void;
    const earlierDecision = new Promise<Awaited<ReturnType<typeof runOperation>>>(
      function waitForDecision(resolve) {
        finishDecision = resolve;
      },
    );
    vi.mocked(runOperation).mockImplementation(function answerRequest(request) {
      if (request.Command === 'view')
        return Promise.resolve(
          makeCompleted({ actions: [request.ID === '12' ? { ...pendingAction, id: 12 } : move] }),
        );
      if (request.ID === '1') return earlierDecision;
      return Promise.resolve(makeCompleted({ actions: [{ ...move, status: 3 }] }));
    });
    vi.mocked(locateOperation).mockResolvedValue({
      exists: true,
      typeFilter: '',
      statusFilter: '',
      page: 1,
    });
    const user = userEvent.setup();
    renderApp();
    await user.click(within(await findRow(1)).getByRole('button', { name: appstrings.approve }));
    await activate({
      id: 5,
      decision: 'deny',
      result: { confirmation: { prompt: 'Deny #5 and #12?', moveID: 5, blockerID: 12 } },
    });
    expect(await screen.findByText('Deny #5 and #12?')).toBeVisible();
    await act(async function completeDecision() {
      finishDecision(makeFailed('the item changed', { actions: [earlier] }));
    });
    const message = await screen.findByRole('dialog', { name: appstrings.requestFailed });
    expect(within(message).getByText('the item changed')).toBeVisible();
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    await user.click(within(message).getByRole('button', { name: appstrings.close }));
    const question = await screen.findByRole('dialog', { name: appstrings.confirmationTitle });
    expect(within(question).getByText('Deny #5 and #12?')).toBeVisible();
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    await user.click(within(question).getByRole('button', { name: appstrings.confirm }));
    await waitFor(function decisionSent() {
      expect(runOperation).toHaveBeenCalledWith({
        Command: 'dispose',
        ID: '5',
        Decision: 'deny',
        Confirmed: true,
        ConfirmedOccupant: null,
      });
    });
  });

  // Kind: permanent. A launched decision names the record that could not be read: the move when the lookup fails, the waiting delete when its read fails.
  it.each([
    ['lookup', 1],
    ['blocker', 12],
    ['interrupted blocker', 12],
  ])(
    'names the unreadable record when the %s of a launched decision fails',
    async function unreadableRecord(failingRead, unreadableID) {
      const move = { ...pendingAction, type: 'move', blockerID: 12 };
      listActions([move]);
      if (failingRead === 'lookup')
        vi.mocked(locateOperation).mockRejectedValue(new Error('history could not be read'));
      else
        vi.mocked(locateOperation).mockResolvedValue({
          exists: true,
          typeFilter: '',
          statusFilter: '',
          page: 1,
        });
      vi.mocked(runOperation).mockImplementation(async function answerRequest(request) {
        if (request.ID !== '12') return makeCompleted({ actions: [move] });
        if (failingRead === 'interrupted blocker') throw new Error('history could not be read');
        return makeFailed('history could not be read');
      });
      renderApp();
      await findRow(1);
      await activate({
        id: 1,
        decision: 'approve',
        result: { confirmation: { prompt: 'Approve #1 and #12?', moveID: 1, blockerID: 12 } },
      });
      const message = await screen.findByRole('dialog');
      expect(
        within(message).getByText(formatText(appstrings.unreadableOperation, { id: unreadableID })),
      ).toBeVisible();
      expect(within(message).getByText(/history could not be read/)).toBeVisible();
      expect(
        within(message).getByText(formatText(appstrings.decisionNotCarriedOut, { id: 1 })),
      ).toBeVisible();
      expect(screen.getAllByRole('dialog')).toHaveLength(1);
      expect(screen.queryByText('Approve #1 and #12?')).toBeNull();
      expect(runOperation).not.toHaveBeenCalledWith(
        expect.objectContaining({ Command: 'dispose' }),
      );
    },
  );
});

describe('Request forms', function requestFormTests() {
  // Kind: permanent. A form that is canceled, by Escape or by its Cancel control, returns keyboard focus to the control for a new operation.
  it.each(['Escape', 'Cancel'])(
    'returns keyboard focus to the control for a new operation when a form is canceled by %s',
    async function canceledFormFocus(cancelWay) {
      const user = userEvent.setup();
      renderApp();
      await startOperation(user, 'move');
      const form = screen.getByRole('dialog');
      if (cancelWay === 'Escape') await user.keyboard('{Escape}');
      else await user.click(within(form).getByRole('button', { name: appstrings.cancel }));
      await waitFor(function formClosed() {
        expect(screen.queryByRole('dialog')).toBeNull();
      });
      expect(screen.getByRole('button', { name: appstrings.newOperation })).toHaveFocus();
    },
  );

  // Kind: permanent. Each entry opens its own blank form, and the form sends its type, paths, and reason once.
  it.each([
    ['delete', appstrings.deleteSubmit],
    ['move', appstrings.moveSubmit],
  ] as const)(
    'opens a blank %s form that needs its inputs and sends one request',
    async function requestForm(operationType, submitName) {
      listActions([completedAction]);
      const user = userEvent.setup();
      renderApp();
      const selection = await screen.findByRole('checkbox', {
        name: formatText(appstrings.selectOperation, { id: 1 }),
      });
      await user.click(selection);
      await startOperation(user, operationType);
      const form = screen.getByRole('dialog');
      const sourceField = within(form).getByRole('textbox', {
        name: new RegExp(appstrings.source),
      });
      const reasonField = within(form).getByRole('textbox', {
        name: new RegExp(appstrings.reason),
      });
      expect(sourceField).toHaveValue('');
      expect(reasonField).toHaveValue('');
      const submitControl = within(form).getByRole('button', { name: submitName });
      expect(submitControl).toBeDisabled();
      await user.type(sourceField, '/Users/test/source');
      expect(submitControl).toBeDisabled();
      await user.type(reasonField, 'Tidy the folder');
      if (operationType === 'move') {
        expect(submitControl).toBeDisabled();
        await user.type(
          within(form).getByRole('textbox', { name: new RegExp(appstrings.destination) }),
          '/Users/test/destination',
        );
      } else {
        expect(
          within(form).queryByRole('textbox', { name: new RegExp(appstrings.destination) }),
        ).toBeNull();
      }
      expect(submitControl).toBeEnabled();
      await user.dblClick(submitControl);
      await waitFor(function formClosed() {
        expect(screen.queryByRole('dialog')).toBeNull();
      });
      expect(runOperation).toHaveBeenCalledTimes(1);
      expect(runOperation).toHaveBeenCalledWith(
        operationType === 'move'
          ? {
              Command: 'move',
              Source: '/Users/test/source',
              Destination: '/Users/test/destination',
              Reason: 'Tidy the folder',
            }
          : { Command: 'delete', Source: '/Users/test/source', Reason: 'Tidy the folder' },
      );
      expect(selection).toBeChecked();
      await startOperation(user, operationType);
      expect(
        within(screen.getByRole('dialog')).getByRole('textbox', {
          name: new RegExp(appstrings.source),
        }),
      ).toHaveValue('');
    },
  );

  // Kind: permanent. Closing a form sends nothing and leaves the checked rows checked.
  it('sends nothing and keeps the selection when a form is canceled', async function canceledForm() {
    listActions([completedAction]);
    const user = userEvent.setup();
    renderApp();
    const selection = await screen.findByRole('checkbox', {
      name: formatText(appstrings.selectOperation, { id: 1 }),
    });
    await user.click(selection);
    await startOperation(user, 'delete');
    const form = screen.getByRole('dialog');
    await user.type(
      within(form).getByRole('textbox', { name: new RegExp(appstrings.source) }),
      '/Users/test/source',
    );
    await user.click(within(form).getByRole('button', { name: appstrings.cancel }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(runOperation).not.toHaveBeenCalled();
    expect(selection).toBeChecked();
  });

  // Kind: permanent. Each path field offers a file picker and a folder picker; a canceled picker keeps the field's text.
  it('fills a path field from either picker and keeps its text when a picker is canceled', async function pathPickers() {
    const user = userEvent.setup();
    renderApp();
    await startOperation(user, 'move');
    const form = screen.getByRole('dialog');
    const sourceField = within(form).getByRole('textbox', { name: new RegExp(appstrings.source) });
    const destinationField = within(form).getByRole('textbox', {
      name: new RegExp(appstrings.destination),
    });
    const filePickers = within(form).getAllByRole('button', {
      name: new RegExp(appstrings.chooseFile),
    });
    const folderPickers = within(form).getAllByRole('button', {
      name: new RegExp(appstrings.chooseFolder),
    });
    expect(filePickers).toHaveLength(2);
    expect(folderPickers).toHaveLength(2);
    vi.mocked(chooseFile).mockResolvedValueOnce('/picked/file.txt').mockResolvedValue('');
    vi.mocked(chooseDirectory).mockResolvedValueOnce('/picked/folder').mockResolvedValue('');
    await user.click(filePickers[0]);
    expect(sourceField).toHaveValue('/picked/file.txt');
    await user.click(folderPickers[1]);
    expect(destinationField).toHaveValue('/picked/folder');
    await user.clear(sourceField);
    await user.type(sourceField, '/typed/source');
    await user.click(filePickers[0]);
    await user.click(folderPickers[0]);
    expect(chooseDirectory).toHaveBeenLastCalledWith('/typed/source');
    expect(sourceField).toHaveValue('/typed/source');
    await user.click(filePickers[1]);
    expect(destinationField).toHaveValue('/picked/folder');
    expect(runOperation).not.toHaveBeenCalled();
  });

  // Kind: permanent. A move to an occupied path replaces the form with one question; Yes returns the observed occupant.
  it('asks one question in place of the move form and returns the occupant with Yes', async function moveReplacement() {
    const destination = '/destination/$& {{.Path}}';
    const occupant = {
      path: destination,
      identity: '16777231:42',
      type: 0,
      modifiedAt: '2026-11-03T12:00:00.123456789Z',
      size: 12,
    };
    vi.mocked(runOperation).mockResolvedValueOnce(
      makeQuestion({ prompt: 'Replace {{.Path}}?', path: destination, occupant }),
    );
    const user = userEvent.setup();
    renderApp();
    await startOperation(user, 'move');
    const form = screen.getByRole('dialog');
    await user.type(
      within(form).getByRole('textbox', { name: new RegExp(appstrings.source) }),
      '/source',
    );
    await user.click(
      within(form).getByRole('textbox', { name: new RegExp(appstrings.destination) }),
    );
    await user.paste(destination);
    await user.type(
      within(form).getByRole('textbox', { name: new RegExp(appstrings.reason) }),
      'Organize files',
    );
    await user.click(within(form).getByRole('button', { name: appstrings.moveSubmit }));
    const dialog = await screen.findByRole('dialog', { name: appstrings.confirmationTitle });
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    expect(within(dialog).getAllByText(new RegExp('\\$& \\{\\{\\.Path\\}\\}'))).toHaveLength(1);
    expect(dialog).toHaveTextContent(`Replace ${destination}?`);
    expect(runOperation).toHaveBeenCalledTimes(1);
    const request = vi.mocked(runOperation).mock.calls[0][0];
    await user.click(within(dialog).getByRole('button', { name: appstrings.confirm }));
    await waitFor(function confirmedMove() {
      expect(runOperation).toHaveBeenLastCalledWith({
        ...request,
        Confirmed: true,
        ConfirmedOccupant: occupant,
      });
    });
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  // Kind: permanent. A request that is saved pending with a warning shows the warning in one message.
  it('shows the warning of a request that waits for approval', async function requestWarning() {
    const warning = 'Could not read "/Users/test/old/locked".';
    vi.mocked(runOperation).mockResolvedValue({
      result: { actions: [pendingAction], problems: [warning] },
      error: '',
      outcome: Outcome.Pending,
    });
    const user = userEvent.setup();
    renderApp();
    await startOperation(user, 'delete');
    const form = screen.getByRole('dialog');
    await user.type(
      within(form).getByRole('textbox', { name: new RegExp(appstrings.source) }),
      '/Users/test/old',
    );
    await user.type(
      within(form).getByRole('textbox', { name: new RegExp(appstrings.reason) }),
      'Remove old downloads',
    );
    await user.click(within(form).getByRole('button', { name: appstrings.deleteSubmit }));
    const message = await screen.findByRole('dialog', { name: appstrings.requestPending });
    expect(within(message).getByText(warning)).toBeVisible();
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
  });

  // Kind: permanent. An error that comes with a saved action shows both together.
  it('shows an error together with the action that was saved', async function errorWithSavedAction() {
    const ruleError = 'ERROR: review rule "[abc" is malformed.';
    vi.mocked(runOperation).mockResolvedValue(makeFailed(ruleError, { actions: [pendingAction] }));
    const user = userEvent.setup();
    renderApp();
    await startOperation(user, 'delete');
    const form = screen.getByRole('dialog');
    await user.type(
      within(form).getByRole('textbox', { name: new RegExp(appstrings.source) }),
      '/Users/test/old',
    );
    await user.type(
      within(form).getByRole('textbox', { name: new RegExp(appstrings.reason) }),
      'Remove old downloads',
    );
    await user.click(within(form).getByRole('button', { name: appstrings.deleteSubmit }));
    const message = await screen.findByRole('dialog', { name: appstrings.requestFailed });
    expect(within(message).getByText(ruleError)).toBeVisible();
    expect(
      within(message).getByText(
        formatText(appstrings.resultAction, { id: 1, status: appstrings.status.pending }),
      ),
    ).toBeVisible();
  });
});

describe('Reported failures', function reportedFailureTests() {
  // Kind: permanent. A failure that the application reports is shown alone, and closing it returns to the open form with its values.
  it('shows a reported failure in one message and returns to the open form with its values', async function failureOverForm() {
    const user = userEvent.setup();
    renderApp();
    await startOperation(user, 'move');
    const form = screen.getByRole('dialog');
    await user.type(
      within(form).getByRole('textbox', { name: new RegExp(appstrings.source) }),
      '/Users/test/source',
    );
    await user.type(
      within(form).getByRole('textbox', { name: new RegExp(appstrings.reason) }),
      'Tidy the folder',
    );
    await reportFailure('the documentation could not be opened');
    const message = await screen.findByRole('dialog', { name: appstrings.requestFailed });
    expect(within(message).getByText('the documentation could not be opened')).toBeVisible();
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    await user.click(within(message).getByRole('button', { name: appstrings.close }));
    const restoredForm = await screen.findByRole('dialog');
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    expect(
      within(restoredForm).getByRole('textbox', { name: new RegExp(appstrings.source) }),
    ).toHaveValue('/Users/test/source');
    expect(
      within(restoredForm).getByRole('textbox', { name: new RegExp(appstrings.reason) }),
    ).toHaveValue('Tidy the folder');
    expect(runOperation).not.toHaveBeenCalled();
  });

  // Kind: permanent. A launch that names a record closes a reported failure; a launch that names nothing leaves it.
  it('closes a reported failure for a launch that names a record, and keeps it for an empty launch', async function failureBeforeLaunch() {
    listActions([pendingAction, { ...completedAction, id: 5, reason: 'Later record' }]);
    vi.mocked(locateOperation).mockResolvedValue({
      exists: true,
      typeFilter: '',
      statusFilter: '',
      page: 1,
    });
    renderApp();
    await findRow(1);
    await reportFailure('the documentation could not be opened');
    expect(await screen.findByText('the documentation could not be opened')).toBeVisible();
    await activate({});
    expect(screen.getByText('the documentation could not be opened')).toBeVisible();
    await activate({ id: 5 });
    await waitFor(function failureClosed() {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    await waitFor(async function laterFocused() {
      expect(await findRow(5)).toHaveFocus();
    });
  });

  // Kind: permanent. A settings save that fails after Settings was left is still shown.
  it('shows a settings save that fails after Settings was left', async function failedSaveAfterLeaving() {
    vi.mocked(runOperation).mockResolvedValue(
      makeCompleted({
        config: {
          path: '/Users/test/.saferm/config.toml',
          external: true,
          trashPath: '/Users/test/.saferm/trash',
          retainPeriod: 30,
          listLimit: 20,
          cliNoNotify: false,
          requireReview: [],
        },
      }),
    );
    vi.mocked(updateSettings).mockRejectedValue(
      new Error('the configuration could not be written'),
    );
    const user = userEvent.setup();
    renderApp();
    await user.click(await screen.findByRole('button', { name: appstrings.settings }));
    await user.click(await screen.findByRole('checkbox', { name: appstrings.cliNoNotify }));
    await user.click(screen.getByRole('button', { name: appstrings.operations }));
    const message = await screen.findByRole('dialog', { name: appstrings.requestFailed });
    expect(within(message).getByText(/the configuration could not be written/)).toBeVisible();
    expect(updateSettings).toHaveBeenCalledWith({ cliNoNotify: true });
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
  });
});

describe('Restore', function restoreTests() {
  /** Opens the restore form of record 1 and submits it. */
  async function submitRestore(user: ReturnType<typeof userEvent.setup>) {
    await user.click(within(await findRow(1)).getByRole('button', { name: appstrings.restore }));
    await user.click(
      within(screen.getByRole('dialog', { name: appstrings.restoreTitle })).getByRole('button', {
        name: appstrings.restore,
      }),
    );
  }

  // Kind: permanent. A restore to a free path completes with no further dialog.
  it('restores to a free path and shows the record restored', async function freePath() {
    listActions([completedAction]);
    vi.mocked(runOperation).mockResolvedValue(
      makeCompleted({ actions: [{ ...completedAction, status: 4 }] }),
    );
    const user = userEvent.setup();
    renderApp();
    listActions([{ ...completedAction, status: 4 }]);
    await submitRestore(user);
    await waitFor(async function restoredShown() {
      expect(within(await findRow(1)).getByText(appstrings.status.restored)).toBeVisible();
    });
    expect(runOperation).toHaveBeenCalledWith({ Command: 'restore', ID: '1' });
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  // Kind: permanent. A restore to an occupied path asks one question that names the path once; only Yes replaces.
  it.each(['confirm', 'cancel'])(
    'asks once with the path named once and honors %s',
    async function occupiedPath(answer) {
      const original = { ...completedAction, source: '/Users/test/$&/$$/{{.Path}}' };
      const occupant = {
        path: original.source,
        identity: '16777231:7',
        type: 0,
        modifiedAt: '2026-11-03T12:00:00Z',
        size: 3,
      };
      listActions([original]);
      vi.mocked(runOperation).mockResolvedValueOnce(
        makeQuestion({ prompt: 'Restore {{.Path}}?', path: original.source, occupant }, [original]),
      );
      const user = userEvent.setup();
      renderApp();
      await submitRestore(user);
      const dialog = await screen.findByRole('dialog', { name: appstrings.confirmationTitle });
      expect(screen.getAllByRole('dialog')).toHaveLength(1);
      expect(dialog).toHaveTextContent(`Restore ${original.source}?`);
      expect(dialog.textContent!.split(original.source)).toHaveLength(2);
      expect(within(dialog).queryByText(/\(y\/N\)/)).toBeNull();
      expect(runOperation).toHaveBeenCalledTimes(1);
      await user.click(
        within(dialog).getByRole('button', { name: appstrings[answer as 'confirm' | 'cancel'] }),
      );
      if (answer === 'confirm') {
        await waitFor(function explicitConsent() {
          expect(runOperation).toHaveBeenLastCalledWith({
            Command: 'restore',
            ID: '1',
            Confirmed: true,
            ConfirmedOccupant: occupant,
          });
        });
      } else {
        expect(runOperation).toHaveBeenCalledTimes(1);
        expect(
          within(await findRow(1)).getByRole('button', { name: appstrings.restore }),
        ).toBeEnabled();
      }
      await waitFor(function questionClosed() {
        expect(screen.queryByRole('dialog')).toBeNull();
      });
    },
  );

  // Kind: permanent. A protected occupant gives one notice with the pending delete; a failure after the delete shows both.
  it.each([
    [Outcome.Pending, appstrings.requestPending, 2],
    [Outcome.Failed, appstrings.requestFailed, 1],
  ])(
    'shows one %s message with the occupying delete after a confirmed restore',
    async function blockedRestore(outcome, title, deleteStatus) {
      const occupyingDelete = {
        ...pendingAction,
        id: 2,
        status: deleteStatus,
        reason: 'Make room',
      };
      listActions([completedAction]);
      vi.mocked(runOperation)
        .mockResolvedValueOnce(
          makeQuestion({ prompt: 'Restore {{.Path}}?', path: completedAction.source }, [
            completedAction,
          ]),
        )
        .mockResolvedValueOnce({
          result: { actions: [occupyingDelete] },
          error: 'Delete 2 is awaiting approval under review rule "*.draft".',
          outcome,
        });
      const user = userEvent.setup();
      renderApp();
      await submitRestore(user);
      listActions([occupyingDelete, completedAction]);
      await user.click(await screen.findByRole('button', { name: appstrings.confirm }));
      const message = await screen.findByRole('dialog', { name: title });
      expect(
        within(message).getByText('Delete 2 is awaiting approval under review rule "*.draft".'),
      ).toBeVisible();
      expect(
        within(message).getByText(
          formatText(appstrings.resultAction, {
            id: 2,
            status: appstrings.status[deleteStatus === 2 ? 'pending' : 'completed'],
          }),
        ),
      ).toBeVisible();
      expect(screen.getAllByRole('dialog')).toHaveLength(1);
      await user.click(within(message).getByRole('button', { name: appstrings.close }));
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(
        within(await findRow(1)).getByRole('button', { name: appstrings.restore }),
      ).toBeEnabled();
      expect(within(await findRow(2)).getByText('Make room')).toBeVisible();
    },
  );

  // Kind: permanent. A restore that cannot start closes its form and shows one message with the cause.
  it('closes the form and shows the cause when a restore cannot start', async function ineligibleRestore() {
    listActions([completedAction]);
    vi.mocked(runOperation).mockResolvedValue(
      makeFailed('1: action is not eligible for this operation'),
    );
    const user = userEvent.setup();
    renderApp();
    await submitRestore(user);
    const message = await screen.findByRole('dialog', { name: appstrings.requestFailed });
    expect(within(message).getByText('1: action is not eligible for this operation')).toBeVisible();
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    expect(screen.queryByRole('dialog', { name: appstrings.restoreTitle })).toBeNull();
  });
});
