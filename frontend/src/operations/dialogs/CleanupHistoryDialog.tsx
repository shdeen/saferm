import { useState } from 'react';
import { Button, Checkbox, Group, Modal, Stack, Text } from '@mantine/core';
import { appstrings } from '../../shared/text';
import type { OperationDialogProps } from './OperationDialogProps';

/** Displays the history cleanup options and submits the chosen orphan setting. */
export function CleanupHistoryDialog({ busy, hidden, onSubmit, onClose }: OperationDialogProps) {
  const [orphans, setOrphans] = useState(false);
  return (
    <Modal
      opened={!hidden}
      keepMounted
      onClose={onClose}
      title={appstrings.maintenance}
      closeOnClickOutside={!busy}
      closeOnEscape={!busy}
    >
      <Stack>
        <Text size="sm">{appstrings.cleanupDescription}</Text>
        <Checkbox
          label={appstrings.cleanupOrphans}
          description={appstrings.cleanupOrphansDescription}
          checked={orphans}
          onChange={function changeOrphans(event) {
            setOrphans(event.currentTarget.checked);
          }}
          disabled={busy}
        />
        <Group justify="flex-end" gap="xs">
          <Button variant="default" onClick={onClose} disabled={busy}>
            {appstrings.cancel}
          </Button>
          <Button
            onClick={function cleanup() {
              onSubmit({ Command: 'cleanup', Orphans: orphans });
            }}
            loading={busy}
          >
            {appstrings.cleanupSubmit}
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}
