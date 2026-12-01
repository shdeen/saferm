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

/** Identifies the current operation dialog and the action, request, or message that it displays. */
type AppDialog =
  | { kind: 'delete' | 'move' | 'cleanup' }
  | { kind: 'restore'; action: Action }
  | { kind: 'purge'; actions: Action[] }
  | { kind: 'question'; request: Partial<Request>; confirmation: Confirmation }
  | { kind: 'message'; message: OutcomeMessage };

/**
 * Renders the current desktop section and operation dialog. It listens for desktop launches
 * and failures, and presents responses to operation requests.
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
  /**
   * Counts displayed activations so a request can detect a newer launch before presenting its
   * response.
   */
  const shownLaunches = useRef(0);
  useEffect(
    /**
     * Makes the latest history filters and paging controls available to the desktop launch
     * handler.
     */
    function rememberHistory() {
      currentHistory.current = historyState;
    },
    [historyState],
  );

  /** Requests keyboard focus for the history row with the given action ID. */
  function focusRow(actionID: number) {
    setFocusRequest(function nextRequest(previousRequest) {
      return { actionID, sequence: (previousRequest?.sequence ?? 0) + 1 };
    });
  }

  /**
   * Displays a confirmation or message for the request. A completed review decision closes the
   * details and focuses its action. If a later launch has taken precedence, only the response
   * message is shown over the current dialog.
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

  /**
   * Closes the dialog and submits the operation request. It presents the response when the
   * request finishes.
   */
  async function submit(request: Partial<Request>) {
    setDialog(undefined);
    const launchesBefore = shownLaunches.current;
    const response = await operation.run(request);
    if (response) present(request, response, shownLaunches.current !== launchesBefore);
  }

  /** Displays the failure message over the current dialog until dismissed. */
  const reportFailure = useCallback(function reportFailure(failure: string) {
    setReportedFailure(describeOutcome({ result: {}, error: failure, outcome: Outcome.Failed }));
  }, []);

  useEffect(
    /**
     * Subscribes to failures reported by the desktop and returns the function that
     * unsubscribes.
     */
    function receiveFailures() {
      return onFailure(reportFailure);
    },
    [reportFailure],
  );

  /** Reads the initial review request and subscribes to later desktop launches until unmount. */
  useEffect(function receiveActivations() {
    let active = true;
    let latestActivation = 0;
    let handOvers: Promise<void> = Promise.resolve();
    /**
     * Looks up the action named by a desktop launch and reveals it in history when available.
     * It reports lookup or decision failures and shows a confirmation only if the actions
     * still await a decision. A newer activation takes precedence.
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
     * Reads the latest desktop activation and starts displaying it if it names an action.
     * Reports a failed read while the app is mounted.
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
    /** Queues a read of the latest desktop activation after earlier reads finish. */
    function receiveActivation() {
      handOvers = handOvers.then(takeActivation);
    }
    const unsubscribe = onReview(receiveActivation);
    receiveActivation();
    /** Ignores any outstanding lookups and removes the desktop launch subscription. */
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

  /** Dismisses the current dialog when no operation request is running. */
  function closeDialog() {
    if (!operation.busy) setDialog(undefined);
  }
  /** Adds or removes the action ID from the selection for permanent deletion. */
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
