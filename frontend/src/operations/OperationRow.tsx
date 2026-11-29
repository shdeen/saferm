import { Alert, Checkbox, Table } from '@mantine/core';
import { Check, Info, Undo2, X } from 'lucide-react';
import type { ReactNode } from 'react';
import type { Action } from '../bridge/operations';
import { OperationPaths } from './OperationPaths';
import { OperationStatusBadge } from './OperationStatusBadge';
import { OperationTypeIcon } from './OperationTypeIcon';
import { canPurge, canRestore } from './operationStatus';
import { IconControl } from '../shared/IconControl';
import { appstrings, formatDate, formatDay, formatText, formatTime } from '../shared/text';

/** Pixels of the icon inside a row control. */
const controlIconSize = 16;

type OperationRowProps = {
  action: Action;
  /** Status codes keyed by status name. */
  statuses: Record<string, number | undefined>;
  busy: boolean;
  /** Whether the action is selected for permanent deletion. */
  selected: boolean;
  /** Whether the action's details are asked for. They are shown when the action has any. */
  expanded: boolean;
  onSelect: (actionID: number, selected: boolean) => void;
  /** Discloses the details of the action, or hides them when they are disclosed. */
  onToggleDetails: (action: Action) => void;
  onDecision: (action: Action, decision: string) => void;
  onRestore: (action: Action) => void;
};

/** Returns the element ID of the history row of an action. */
export function formatRowID(actionID: number) {
  return `operation-${actionID}`;
}

/**
 * Returns the label and value of each detail that the action has: the review rule, the
 * blocker, the description, the recorded errors, the decision, the last operation, and
 * the time of the resolution. While an operation on the action is in progress or was
 * interrupted, the recorded trash directory and trash item are among them.
 */
function listDetailFields(action: Action): [string, string][] {
  const detailFields: [string, string | undefined][] = [
    [appstrings.reviewRule, action.reviewRule],
    [appstrings.blocker, action.blockerID ? `#${action.blockerID}` : undefined],
    [appstrings.description, action.description],
    [appstrings.failure, action.failure],
    [appstrings.trashPath, action.inProgress ? action.trashPath : undefined],
    [appstrings.trashID, action.inProgress ? action.trashID : undefined],
    [appstrings.decision, action.decision],
    [appstrings.lastOperation, action.operation],
    [appstrings.resolved, action.resolvedAt ? formatDate(action.resolvedAt) : undefined],
  ];
  return detailFields.filter(function hasValue(detailField): detailField is [string, string] {
    return Boolean(detailField[1]);
  });
}

/**
 * Shows one action as a row of the history list: the ID, the request date over the time,
 * the checkbox that selects a purgeable action, the type's symbol, the paths over the
 * reason, the requester, the status, and the controls that the status permits. An
 * action that has details has a control that discloses them in a row of their own
 * directly beneath, which spans from the paths to the right edge of the list.
 */
export function OperationRow(props: OperationRowProps) {
  const { action, statuses } = props;
  const isPending = action.status === statuses.pending && !action.inProgress;
  const detailFields = listDetailFields(action);
  const hasDetails = action.inProgress || detailFields.length > 0;
  const isDisclosed = hasDetails && props.expanded;
  const detailsID = `operation-details-${action.id}`;
  return (
    <>
      <Table.Tr
        id={formatRowID(action.id)}
        tabIndex={-1}
        className={[
          'operation-row',
          isPending ? 'pending-operation' : '',
          isDisclosed ? 'disclosed-operation' : '',
        ].join(' ')}
      >
        <Table.Td className="id-cell">{action.id}</Table.Td>
        <Table.Td className="date-cell">
          <time dateTime={action.createdAt}>
            <span className="request-date">{formatDay(action.createdAt)}</span>
            <span className="request-time">{formatTime(action.createdAt)}</span>
          </time>
        </Table.Td>
        <Table.Td className="selection-cell">
          {canPurge(action, statuses) && (
            <Checkbox
              size="xs"
              radius="sm"
              aria-label={formatText(appstrings.selectOperation, { id: action.id })}
              checked={props.selected}
              disabled={props.busy}
              onChange={function toggleSelection(event) {
                props.onSelect(action.id, event.currentTarget.checked);
              }}
            />
          )}
        </Table.Td>
        <Table.Td className="type-cell">
          <OperationTypeIcon operationType={action.type} />
        </Table.Td>
        <Table.Td className="item-cell">
          <div className="item-content">
            <OperationPaths source={action.source} destination={action.destination || undefined} />
            <div className="reason-line">
              <span className="operation-reason">{action.reason}</span>
            </div>
          </div>
        </Table.Td>
        <Table.Td>
          {action.requester && <span className="requester-name">{action.requester}</span>}
        </Table.Td>
        <Table.Td>
          <OperationStatusBadge action={action} statuses={statuses} />
        </Table.Td>
        <Table.Td className="control-cell">
          <RowControls
            {...props}
            isPending={isPending}
            detailsID={hasDetails ? detailsID : undefined}
            isDisclosed={isDisclosed}
          />
        </Table.Td>
      </Table.Tr>
      {isDisclosed && (
        <Table.Tr className="details-row">
          <Table.Td colSpan={4} />
          <Table.Td colSpan={4} id={detailsID} className="details-cell">
            {action.inProgress && <Alert color="orange">{appstrings.busyDescription}</Alert>}
            <dl className="detail-fields">
              {detailFields.map(function detailField([label, value]) {
                return (
                  <div key={label}>
                    <dt>{label}</dt>
                    <dd>{value}</dd>
                  </div>
                );
              })}
            </dl>
          </Table.Td>
        </Table.Tr>
      )}
    </>
  );
}

/**
 * Shows the controls of a row in their fixed order: Approve and then Deny for a pending
 * action, Restore for an action that can be restored, and last the control that discloses
 * the details, when the row has a details ID.
 */
function RowControls({
  action,
  statuses,
  busy,
  isPending,
  detailsID,
  isDisclosed,
  onDecision,
  onRestore,
  onToggleDetails,
}: OperationRowProps & {
  isPending: boolean;
  /** The element ID of the action's details, when the action has details. */
  detailsID: string | undefined;
  isDisclosed: boolean;
}) {
  return (
    <div className="row-controls">
      {isPending && (
        <>
          <RowControl
            controlName={appstrings.approve}
            variant="filled"
            disabled={busy}
            onClick={function approve() {
              onDecision(action, 'approve');
            }}
          >
            <Check size={controlIconSize} strokeWidth={2.5} aria-hidden="true" />
          </RowControl>
          <RowControl
            controlName={appstrings.deny}
            variant="default"
            disabled={busy}
            onClick={function deny() {
              onDecision(action, 'deny');
            }}
          >
            <X size={controlIconSize} aria-hidden="true" />
          </RowControl>
        </>
      )}
      {canRestore(action, statuses) && (
        <RowControl
          controlName={appstrings.restore}
          variant="default"
          disabled={busy}
          onClick={function restore() {
            onRestore(action);
          }}
        >
          <Undo2 size={controlIconSize} aria-hidden="true" />
        </RowControl>
      )}
      {detailsID && (
        <RowControl
          controlName={`${appstrings.details} #${action.id}`}
          variant="subtle"
          aria-expanded={isDisclosed}
          aria-controls={detailsID}
          onClick={function toggleDetails() {
            onToggleDetails(action);
          }}
        >
          <Info size={controlIconSize} aria-hidden="true" />
        </RowControl>
      )}
    </div>
  );
}

/**
 * Shows one control of a row as a round icon button of the size that all row controls
 * share. The control name is the button's accessible name and its tooltip.
 */
function RowControl({
  variant,
  ...controlProps
}: {
  controlName: string;
  variant: 'filled' | 'default' | 'subtle';
  disabled?: boolean;
  onClick: () => void;
  children: ReactNode;
  'aria-expanded'?: boolean;
  'aria-controls'?: string;
}) {
  return (
    <IconControl
      size={28}
      radius="xl"
      variant={variant}
      color={variant === 'subtle' ? 'gray' : undefined}
      {...controlProps}
    />
  );
}
