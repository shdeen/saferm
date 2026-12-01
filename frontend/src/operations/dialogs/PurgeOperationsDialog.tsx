import { Button, Group, Modal, Stack, Text } from '@mantine/core';
import type { Action } from '../../bridge/operations';
import { appstrings } from '../../shared/text';
import { WholePath } from '../PathText';
import type { OperationDialogProps } from './OperationDialogProps';

/**
 * Lists the selected actions by ID and source path and submits their IDs for permanent
 * deletion of the trash items.
 */
export function PurgeOperationsDialog({
  actions,
  busy,
  hidden,
  onSubmit,
  onClose,
}: OperationDialogProps & { actions: Action[] }) {
  return (
    <Modal
      opened={!hidden}
      keepMounted
      onClose={onClose}
      title={appstrings.purgeTitle}
      closeOnClickOutside={!busy}
      closeOnEscape={!busy}
    >
      <Stack>
        <Text size="sm">{appstrings.purgeDescription}</Text>
        <div className="purge-paths">
          {actions.map(function purgePath(action) {
            return (
              <Text key={action.id} size="sm" className="path-block">
                <span className="operation-id">#{action.id}</span>{' '}
                <WholePath path={action.source} />
              </Text>
            );
          })}
        </div>
        <Group justify="flex-end" gap="xs">
          <Button variant="default" onClick={onClose} disabled={busy}>
            {appstrings.cancel}
          </Button>
          <Button
            color="red"
            onClick={function purge() {
              onSubmit({
                Command: 'purge',
                IDs: actions.map(function actionID(action) {
                  return String(action.id);
                }),
              });
            }}
            loading={busy}
          >
            {appstrings.purge}
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}
