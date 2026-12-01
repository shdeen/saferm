import { useState, type FormEvent, type ReactNode } from 'react';
import { Modal, Textarea, TextInput } from '@mantine/core';
import { Circle, CornerDownRight, File, FolderOpen, X } from 'lucide-react';
import { chooseDirectory, chooseFile } from '../../bridge/operations';
import { IconControl } from '../../shared/IconControl';
import { appstrings } from '../../shared/text';
import { operationIcons } from '../OperationTypeIcon';
import type { OperationDialogProps } from './OperationDialogProps';

/**
 * Renders a delete or move form and submits the source, reason, and any move destination.
 * Canceling returns focus to the control that opened the form.
 */
export function NewOperationDialog({
  operationType,
  busy,
  hidden,
  onClose,
  onSubmit,
}: OperationDialogProps & { operationType: 'delete' | 'move' }) {
  const [source, setSource] = useState('');
  const [destination, setDestination] = useState('');
  const [reason, setReason] = useState('');
  const [openingControl] = useState(function readFocusedControl() {
    return document.activeElement;
  });
  const isMove = operationType === 'move';
  const SubmitIcon = operationIcons[operationType];
  const submitName = isMove ? appstrings.moveSubmit : appstrings.deleteSubmit;

  /** Prevents browser form submission and passes the delete or move request to the caller. */
  function submit(event: FormEvent) {
    event.preventDefault();
    onSubmit(
      isMove
        ? { Command: 'move', Source: source, Destination: destination, Reason: reason }
        : { Command: 'delete', Source: source, Reason: reason },
    );
  }

  /** Closes an idle form without submitting and returns focus to the control that opened it. */
  function cancel() {
    if (busy) return;
    onClose();
    if (openingControl instanceof HTMLElement) openingControl.focus();
  }

  return (
    <Modal.Root
      opened={!hidden}
      keepMounted
      onClose={cancel}
      size={560}
      closeOnClickOutside={!busy}
      closeOnEscape={!busy}
    >
      <Modal.Overlay />
      <Modal.Content aria-label={isMove ? appstrings.moveForm : appstrings.deleteForm}>
        <Modal.Body className="operation-form-body">
          <form onSubmit={submit} className="operation-form">
            <div className="form-fields">
              <PathField
                label={appstrings.source}
                path={source}
                disabled={busy}
                onChange={setSource}
                leadingMark={isMove && <Circle size={10} aria-hidden="true" />}
                autoFocus
              />
              {isMove && (
                <PathField
                  label={appstrings.destination}
                  path={destination}
                  disabled={busy}
                  onChange={setDestination}
                  leadingMark={
                    <span role="img" aria-label={appstrings.moveDirection} className="move-mark">
                      <CornerDownRight size={16} aria-hidden="true" />
                    </span>
                  }
                />
              )}
              <Textarea
                aria-label={appstrings.reason}
                placeholder={appstrings.reason}
                required
                autosize
                minRows={1}
                maxRows={4}
                value={reason}
                onChange={function reasonChanged(event) {
                  setReason(event.currentTarget.value);
                }}
                disabled={busy}
              />
            </div>
            <IconControl
              controlName={submitName}
              type="submit"
              size={36}
              className="form-submit"
              loading={busy}
              disabled={!source.trim() || !reason.trim() || (isMove && !destination.trim())}
            >
              <SubmitIcon size={18} aria-hidden="true" />
            </IconControl>
            <IconControl
              controlName={appstrings.cancel}
              size={28}
              variant="subtle"
              color="gray"
              className="form-cancel"
              disabled={busy}
              onClick={cancel}
            >
              <X size={18} aria-hidden="true" />
            </IconControl>
          </form>
        </Modal.Body>
      </Modal.Content>
    </Modal.Root>
  );
}

/**
 * Renders a path input with file and folder pickers. Typing or opening another picker clears a
 * previous picker error.
 */
function PathField({
  label,
  path,
  disabled,
  onChange,
  leadingMark,
  autoFocus,
}: {
  /** The field's programmatic label, which is also its placeholder. */
  label: string;
  path: string;
  disabled: boolean;
  onChange: (path: string) => void;
  /** What the field shows before its text, if anything. */
  leadingMark?: ReactNode;
  /** Whether the field takes focus when the form opens. */
  autoFocus?: boolean;
}) {
  const [choosing, setChoosing] = useState(false);
  const [pickerError, setPickerError] = useState('');

  /**
   * Opens the file or directory picker and reports a nonempty selection to the caller. A
   * picker failure appears beside the field.
   */
  async function choose(directory: boolean) {
    setChoosing(true);
    setPickerError('');
    try {
      const chosenPath = await (directory ? chooseDirectory(path) : chooseFile());
      if (chosenPath) onChange(chosenPath);
    } catch (error) {
      setPickerError(String(error));
    } finally {
      setChoosing(false);
    }
  }

  return (
    <TextInput
      aria-label={label}
      placeholder={label}
      value={path}
      onChange={function pathChanged(event) {
        setPickerError('');
        onChange(event.currentTarget.value);
      }}
      required
      disabled={disabled}
      error={pickerError || undefined}
      data-autofocus={autoFocus || undefined}
      leftSection={leadingMark || undefined}
      rightSectionWidth={68}
      rightSectionPointerEvents="all"
      rightSection={
        <div className="path-pickers">
          <IconControl
            controlName={`${appstrings.chooseFile}: ${label}`}
            tooltipText={appstrings.chooseFile}
            size={28}
            variant="subtle"
            color="gray"
            onClick={function chooseFilePath() {
              void choose(false);
            }}
            disabled={disabled || choosing}
          >
            <File size={16} aria-hidden="true" />
          </IconControl>
          <IconControl
            controlName={`${appstrings.chooseFolder}: ${label}`}
            tooltipText={appstrings.chooseFolder}
            size={28}
            variant="subtle"
            color="gray"
            onClick={function chooseFolderPath() {
              void choose(true);
            }}
            disabled={disabled || choosing}
          >
            <FolderOpen size={16} aria-hidden="true" />
          </IconControl>
        </div>
      }
    />
  );
}
