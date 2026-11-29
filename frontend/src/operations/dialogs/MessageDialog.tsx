import { Button, Group, Modal, Stack, Text } from '@mantine/core';
import type { OutcomeMessage } from '../operationOutcome';
import { statusLabel } from '../operationStatus';
import { appstrings, formatText } from '../../shared/text';

/**
 * Shows what a request left to tell: its paragraphs, then one line for each action of
 * its result with the action's ID and status. An action that history could not record
 * has no ID, so its line is followed by its source and by where its item now is: the
 * destination of a move, or the trash item and the trash directory of a delete.
 */
export function MessageDialog({
  message,
  statuses,
  onClose,
}: {
  message: OutcomeMessage;
  /** Status codes keyed by status name. */
  statuses: Record<string, number | undefined>;
  onClose: () => void;
}) {
  return (
    <Modal opened onClose={onClose} title={message.title}>
      <Stack>
        {message.paragraphs.map(function messageParagraph(paragraph, index) {
          return (
            <Text key={index} size="sm" className="recorded-errors">
              {paragraph}
            </Text>
          );
        })}
        {message.actions.length > 0 && (
          <ul className="result-actions">
            {message.actions.map(function resultAction(action, index) {
              const status = statusLabel(action.status, statuses);
              const recoveryFields: [string, string | undefined][] = [
                [appstrings.source, action.source],
                [appstrings.destination, action.destination],
                [appstrings.trashID, action.trashID],
                [appstrings.trashPath, action.trashPath],
              ];
              return action.id ? (
                <li key={index}>
                  {formatText(appstrings.resultAction, { id: action.id, status })}
                </li>
              ) : (
                <li key={index}>
                  <div>{formatText(appstrings.unrecordedAction, { status })}</div>
                  <dl className="detail-fields">
                    {recoveryFields
                      .filter(function presentField([, value]) {
                        return Boolean(value);
                      })
                      .map(function recoveryField([label, value]) {
                        return (
                          <div key={label}>
                            <dt>{label}</dt>
                            <dd>{value}</dd>
                          </div>
                        );
                      })}
                  </dl>
                </li>
              );
            })}
          </ul>
        )}
        <Group justify="flex-end" gap="xs">
          <Button onClick={onClose} data-autofocus>
            {appstrings.close}
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}
