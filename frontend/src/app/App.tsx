import { useCallback, useEffect, useRef, useState } from 'react';
import { Sidebar } from './Sidebar';
import { Help } from './Help';
import { onFailure, onReview, takeReview, type Activation } from '../bridge/desktop';
import { getOperationStatuses, locateOperation, Outcome, runOperation } from '../bridge/operations';
import type { Action, Confirmation, OperationResponse, Request } from '../bridge/operations';
import { OperationList, type RowFocusRequest } from '../operations/OperationList';
import { CleanupHistoryDialog } from '../operations/dialogs/CleanupHistoryDialog';
import { ConfirmationDialog } from '../operations/dialogs/ConfirmationDialog';
import { MessageDialog } from '../operations/dialogs/MessageDialog';
import { NewOperationDialog } from '../operations/dialogs/NewOperationDialog';
import { PurgeOperationsDialog } from '../operations/dialogs/PurgeOperationsDialog';
import { RestoreOperationDialog } from '../operations/dialogs/RestoreOperationDialog';
import { Configuration } from '../configuration/Configuration';
import { describeOutcome, type OutcomeMessage } from '../operations/operationOutcome';
import { canPurge } from '../operations/operationStatus';
import { useOperationHistory } from '../operations/useOperationHistory';
import { useOperationRequest } from '../operations/useOperationRequest';
import { appstrings, formatText } from '../shared/text';

/** The one dialog that the application shows, if any. */
type AppDialog =
  | { kind: 'delete' | 'move' | 'cleanup' }
  | { kind: 'restore'; action: Action }
  | { kind: 'purge'; actions: Action[] }
  | { kind: 'question'; request: Partial<Request>; confirmation: Confirmation }
  | { kind: 'message'; message: OutcomeMessage };

/**
 * Composes the sidebar, the operation history, dialogs, and configuration. It shows at most
 * one dialog: a form gives way to the question or the message that its request leads
 * to. When a launch of the application names an action, it closes the dialog that is
 * open and shows that action's row. A failure that is reported outside of a request is
 * shown alone, and closing it returns to the dialog that was open.
 */
export function App() {
  const [section, setSection] = useState('operations');
  const [dialog, setDialog] = useState<AppDialog>();
  const [reportedFailure, setReportedFailure] = useState<OutcomeMessage>();
  const [selectedIDs, setSelectedIDs] = useState<number[]>([]);
  const [expandedID, setExpandedID] = useState<number>();
  const [focusRequest, setFocusRequest] = useState<RowFocusRequest>();
  const operation = useOperationRequest();
  const historyState = useOperationHistory(operation.revision);
  const currentHistory = useRef(historyState);
  /** Counts the launches that showed something, each of which supersedes the requests then running. */
  const shownLaunches = useRef(0);
  useEffect(
    function rememberHistory() {
      currentHistory.current = historyState;
    },
    [historyState],
  );

  /** Asks the history list to scroll the action's row into view and focus it. */
  function focusRow(actionID: number) {
    setFocusRequest(function nextRequest(previousRequest) {
      return { actionID, sequence: (previousRequest?.sequence ?? 0) + 1 };
    });
  }

  /**
   * Shows what a response leaves for the user: the question of a confirmation, with the
   * request that it belongs to, or the message of any other outcome that has one. A
   * decision that was carried out closes the disclosed review and returns focus to the
   * decided row.
   *
   * A response of a request that a launch superseded asks no question and moves no
   * focus, because the launch has shown another record since. Its message is shown as a
   * reported failure, so that an error and a partial result of work that was done are
   * not lost, and the dialog that the launch opened returns when the message is closed.
   */
  function present(request: Partial<Request>, response: OperationResponse, isSuperseded = false) {
    if (response.outcome === Outcome.Confirmation && response.result.confirmation) {
      if (!isSuperseded)
        setDialog({ kind: 'question', request, confirmation: response.result.confirmation });
      return;
    }
    if (request.Command === 'dispose' && response.outcome === Outcome.Completed && !isSuperseded) {
      setExpandedID(undefined);
      focusRow(Number(request.ID));
    }
    const message = describeOutcome(response);
    if (!isSuperseded) setDialog(message ? { kind: 'message', message } : undefined);
    else if (message) setReportedFailure(message);
  }

  /** Closes the dialog that made the request, runs the request, and presents its response. */
  async function submit(request: Partial<Request>) {
    setDialog(undefined);
    const launchesBefore = shownLaunches.current;
    const response = await operation.run(request);
    if (response) present(request, response, shownLaunches.current !== launchesBefore);
  }

  /**
   * Shows the text of a failure that no dialog's own request produced, such as a
   * settings save or a menu command that failed. The dialog that is open stays as it is
   * and returns when the message is closed.
   */
  const reportFailure = useCallback(function reportFailure(failure: string) {
    setReportedFailure(describeOutcome({ result: {}, error: failure, outcome: Outcome.Failed }));
  }, []);

  useEffect(
    function receiveFailures() {
      return onFailure(reportFailure);
    },
    [reportFailure],
  );

  useEffect(function receiveActivations() {
    let active = true;
    let latestActivation = 0;
    let handOvers: Promise<void> = Promise.resolve();
    /**
     * Shows what a launch asked to show, in place of any dialog or reported failure that
     * is open. It reveals the named action on its page, under the filters that include
     * it, and then asks the question or shows the diagnostic that came with the launch.
     *
     * The question is asked only while every action that it decides is still pending;
     * otherwise the row shows the controls that now apply. When the named action cannot
     * be looked up, or one of the decided actions cannot be read, a message names that
     * action and the cause and says that the decision was not carried out, and nothing
     * is asked. A diagnostic is shown also when its action cannot be revealed, together
     * with the reason. An action that history no longer holds is named in a message. A
     * later launch supersedes one that is still being looked up.
     */
    async function showActivation(activation: Activation, currentActivation: number) {
      const decision = {
        Command: 'dispose',
        ID: String(activation.id),
        Decision: activation.decision,
      };
      const question = activation.result.confirmation;
      const lookupProblems: string[] = [];
      const readProblems: string[] = [];
      let location: Awaited<ReturnType<typeof locateOperation>> | undefined;
      let isAskable = false;
      const { typeFilter, statusFilter, pageSize, showPage } = currentHistory.current;
      try {
        location = await locateOperation(activation.id, typeFilter, statusFilter, pageSize);
      } catch (error) {
        lookupProblems.push(
          formatText(appstrings.unreadableOperation, { id: activation.id }),
          String(error),
        );
      }
      if (location?.exists && activation.decision && question) {
        // The ID of the action that is being read, which a failed read names.
        let readID = activation.id;
        try {
          const statusCodes = await getOperationStatuses();
          isAskable = true;
          for (const decidedID of [activation.id, question.blockerID ?? 0]) {
            if (!decidedID) continue;
            readID = decidedID;
            const viewed = await runOperation({ Command: 'view', ID: String(decidedID) });
            if (viewed.error) {
              readProblems.push(
                formatText(appstrings.unreadableOperation, { id: decidedID }),
                viewed.error,
              );
              isAskable = false;
              break;
            }
            if (viewed.result.actions?.[0]?.status !== statusCodes?.pending) isAskable = false;
          }
        } catch (error) {
          readProblems.push(
            formatText(appstrings.unreadableOperation, { id: readID }),
            String(error),
          );
          isAskable = false;
        }
      }
      const unaskedDecision =
        activation.decision && question
          ? [formatText(appstrings.decisionNotCarriedOut, { id: activation.id })]
          : [];
      if (!active || currentActivation !== latestActivation) return;
      shownLaunches.current++;
      setReportedFailure(undefined);
      if (location?.exists) {
        setSection('operations');
        showPage(location.typeFilter, location.statusFilter, location.page);
        setExpandedID(activation.id);
        focusRow(activation.id);
        setDialog(undefined);
      } else if (location) {
        lookupProblems.push(formatText(appstrings.unavailableOperation, { id: activation.id }));
      }
      if (activation.failure) {
        const failureMessage = describeOutcome({
          result: activation.result,
          error: activation.failure,
          outcome: Outcome.Failed,
        });
        setDialog({
          kind: 'message',
          message: {
            title: appstrings.requestFailed,
            paragraphs: [
              formatText(appstrings.decisionFailed, { id: activation.id }),
              ...(failureMessage?.paragraphs ?? []),
              ...lookupProblems,
            ],
            actions: failureMessage?.actions ?? [],
          },
        });
      } else if (readProblems.length > 0 || !location) {
        setDialog({
          kind: 'message',
          message: {
            title: appstrings.requestFailed,
            paragraphs: [...lookupProblems, ...readProblems, ...unaskedDecision],
            actions: [],
          },
        });
      } else if (!location.exists) {
        setDialog({
          kind: 'message',
          message: { title: appstrings.appName, paragraphs: lookupProblems, actions: [] },
        });
      } else if (isAskable && question) {
        setDialog({ kind: 'question', request: decision, confirmation: question });
      }
    }
    /**
     * Takes what the most recent launch asked to show and starts showing it. A take
     * that returns nothing leaves everything as it is.
     */
    async function takeActivation() {
      try {
        const activation = await takeReview();
        if (!active || !activation.id) return;
        void showActivation(activation, ++latestActivation);
      } catch (error) {
        if (active) reportFailure(String(error));
      }
    }
    /** Takes the launches one after another, so that they are shown in their order. */
    function receiveActivation() {
      handOvers = handOvers.then(takeActivation);
    }
    const unsubscribe = onReview(receiveActivation);
    receiveActivation();
    return function stopActivations() {
      active = false;
      unsubscribe();
    };
    // The handlers read the current history through a ref, so they are registered once.
  }, []);

  const selectedActions = (historyState.history?.actions ?? []).filter(
    function selectedAction(action) {
      return selectedIDs.includes(action.id) && canPurge(action, historyState.statuses);
    },
  );

  const isDialogHidden = Boolean(reportedFailure);

  function closeDialog() {
    if (!operation.busy) setDialog(undefined);
  }
  function select(actionID: number, selected: boolean) {
    setSelectedIDs(function updateSelection(previousIDs) {
      return selected
        ? [...previousIDs, actionID]
        : previousIDs.filter(function differentID(id) {
            return id !== actionID;
          });
    });
  }

  return (
    <div className="app-layout">
      <Sidebar
        section={section}
        onNavigate={setSection}
        onCreate={function create(operationType) {
          setDialog({ kind: operationType });
        }}
        onCleanup={function cleanup() {
          setDialog({ kind: 'cleanup' });
        }}
        busy={operation.busy}
      />
      <main className={section === 'operations' ? 'main-content list-pane' : 'main-content'}>
        {section === 'operations' ? (
          <OperationList
            historyState={historyState}
            busy={operation.busy}
            selectedIDs={selectedActions.map(function selectedID(action) {
              return action.id;
            })}
            expandedID={expandedID}
            focusRequest={focusRequest}
            onSelect={select}
            onToggleDetails={function toggleDetails(action) {
              setExpandedID(expandedID === action.id ? undefined : action.id);
            }}
            onDecision={function decide(action, decision) {
              void submit({ Command: 'dispose', ID: String(action.id), Decision: decision });
            }}
            onRestore={function restore(action) {
              setDialog({ kind: 'restore', action });
            }}
            onPurgeSelected={function purgeSelected() {
              setDialog({ kind: 'purge', actions: selectedActions });
            }}
          />
        ) : section === 'settings' ? (
          <Configuration
            revision={operation.revision}
            busy={operation.busy}
            perform={submit}
            onFailure={reportFailure}
          />
        ) : (
          <Help onFailure={reportFailure} />
        )}
      </main>
      {(dialog?.kind === 'delete' || dialog?.kind === 'move') && (
        <NewOperationDialog
          operationType={dialog.kind}
          busy={operation.busy}
          hidden={isDialogHidden}
          onClose={closeDialog}
          onSubmit={submit}
        />
      )}
      {dialog?.kind === 'restore' && (
        <RestoreOperationDialog
          action={dialog.action}
          busy={operation.busy}
          hidden={isDialogHidden}
          onClose={closeDialog}
          onSubmit={submit}
        />
      )}
      {dialog?.kind === 'purge' && (
        <PurgeOperationsDialog
          actions={dialog.actions}
          busy={operation.busy}
          hidden={isDialogHidden}
          onClose={closeDialog}
          onSubmit={submit}
        />
      )}
      {dialog?.kind === 'cleanup' && (
        <CleanupHistoryDialog
          busy={operation.busy}
          hidden={isDialogHidden}
          onClose={closeDialog}
          onSubmit={submit}
        />
      )}
      {dialog?.kind === 'question' && !isDialogHidden && (
        <ConfirmationDialog
          confirmation={dialog.confirmation}
          busy={operation.busy}
          onClose={closeDialog}
          onConfirm={function confirm() {
            void submit({
              ...dialog.request,
              Confirmed: true,
              ConfirmedOccupant: dialog.confirmation.occupant ?? null,
            });
          }}
        />
      )}
      {dialog?.kind === 'message' && !isDialogHidden && (
        <MessageDialog
          message={dialog.message}
          statuses={historyState.statuses}
          onClose={closeDialog}
        />
      )}
      {reportedFailure && (
        <MessageDialog
          message={reportedFailure}
          statuses={historyState.statuses}
          onClose={function closeReportedFailure() {
            setReportedFailure(undefined);
          }}
        />
      )}
    </div>
  );
}
