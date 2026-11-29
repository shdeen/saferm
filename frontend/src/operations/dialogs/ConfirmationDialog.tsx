import { Fragment } from 'react';
import { Button, Group, Modal, Stack, Text } from '@mantine/core';
import { appstrings } from '../../shared/text';
import type { Confirmation } from '../../bridge/operations';
import { WholePath } from '../PathText';

/** The placeholder that a question's template holds where the path belongs. */
const pathPlaceholder = '{{.Path}}';

/**
 * Asks the question of a confirmation and waits for the user to confirm or cancel. It
 * substitutes the IDs in the question's template and sets the literal path in the place
 * that the template gives it, as an element of its own that wraps between the path's
 * names. A question whose template names no path shows the path below it, so that the
 * path appears once. Cancel has the focus when the question opens.
 */
export function ConfirmationDialog({
  confirmation,
  busy,
  onConfirm,
  onClose,
}: {
  confirmation: Confirmation;
  busy: boolean;
  onConfirm: () => void;
  onClose: () => void;
}) {
  const identifiers = {
    MoveID: String(confirmation.moveID ?? 0),
    BlockerID: String(confirmation.blockerID ?? 0),
  };
  const sentenceParts = confirmation.prompt
    .replace(
      /\{\{\.(MoveID|BlockerID)\}\}/g,
      function substituteID(_match, key: keyof typeof identifiers) {
        return identifiers[key];
      },
    )
    .split(pathPlaceholder);
  return (
    <Modal
      opened
      onClose={onClose}
      title={appstrings.confirmationTitle}
      closeOnClickOutside={!busy}
      closeOnEscape={!busy}
    >
      <Stack gap="md">
        <Text size="sm" className="question-text">
          {sentenceParts.map(function sentencePart(partText, partIndex) {
            return (
              <Fragment key={partIndex}>
                {partIndex > 0 && <WholePath path={confirmation.path} />}
                {partText}
              </Fragment>
            );
          })}
        </Text>
        {sentenceParts.length === 1 && confirmation.path && (
          <Text size="sm" className="path-block">
            <WholePath path={confirmation.path} />
          </Text>
        )}
        <Group justify="flex-end" gap="xs">
          <Button variant="default" onClick={onClose} disabled={busy} data-autofocus>
            {appstrings.cancel}
          </Button>
          <Button onClick={onConfirm} loading={busy}>
            {appstrings.confirm}
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}
