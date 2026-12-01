import { statusName, statusLabel } from './operationStatus';
import { appstrings } from '../shared/text';
import type { Action } from '../bridge/operations';

/**
 * Displays the action’s status. An action marked in progress receives the label for an ongoing
 * or interrupted operation.
 */
export function OperationStatusBadge({
  action,
  statuses,
}: {
  action: Action;
  statuses: Record<string, number | undefined>;
}) {
  const statusKey = action.inProgress ? 'busy' : statusName(action.status, statuses);
  return (
    <span className={`status-chip status-${statusKey}`}>
      {action.inProgress ? appstrings.inProgress : statusLabel(action.status, statuses)}
    </span>
  );
}
