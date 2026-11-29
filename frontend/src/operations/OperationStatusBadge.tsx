import { statusName, statusLabel } from './operationStatus';
import { appstrings } from '../shared/text';
import type { Action } from '../bridge/operations';

/**
 * Shows the status of an action as a chip, or the in-progress label while an operation
 * holds the action. The chip's colors follow the status.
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
