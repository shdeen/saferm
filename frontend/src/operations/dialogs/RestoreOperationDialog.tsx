import { Button, Group, Modal, Stack, Text } from '@mantine/core';
import type { Action } from '../../bridge/operations';
import { appstrings } from '../../shared/text';
import { WholePath } from '../PathText';
import type { OperationDialogProps } from './OperationDialogProps';

/** Displays the action’s original path and submits its ID for restoration. */
export function RestoreOperationDialog({
  action,
  busy,
  hidden,
  onSubmit,
  onClose,
}: OperationDialogProps & { action: Action }) {
  return (
    <Modal
      opened={!hidden}
      keepMounted
      onClose={onClose}
      title={appstrings.restoreTitle}
      closeOnClickOutside={!busy}
      closeOnEscape={!busy}
    >
      <Stack>
        <Text size="sm">{appstrings.restoreDescription}</Text>
        <Text size="sm" className="path-block">
          <WholePath path={action.source} />
        </Text>
        <Group justify="flex-end" gap="xs">
          <Button variant="default" onClick={onClose} disabled={busy}>
            {appstrings.cancel}
          </Button>
          <Button
            onClick={function restore() {
              onSubmit({ Command: 'restore', ID: String(action.id) });
            }}
            loading={busy}
          >
            {appstrings.restore}
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}
