import { useEffect, useRef, useState } from 'react';
import { Button, TextInput } from '@mantine/core';
import { chooseDirectory, directoryExists } from '../bridge/operations';
import { appstrings } from '../shared/text';

/** Sets how long a successful directory check remains visible, in milliseconds. */
const validLabelDuration = 5000;

/**
 * Renders the trash directory field and folder picker. It checks typed paths on blur, accepts
 * a directory chosen in the picker, and flags a missing initial directory.
 */
export function TrashDirectory({
  initialPath,
  disabled,
  onChange,
  onError,
  onEdit,
  onValidation,
}: {
  initialPath: string;
  disabled: boolean;
  /** Receives each accepted path. */
  onChange: (path: string) => void;
  onError: (error: string) => void;
  /** Called on every typed edit, before the typed path is checked. */
  onEdit: () => void;
  /** Receives a promise that settles when a check or a directory choice finishes. */
  onValidation: (validation: Promise<void>) => void;
}) {
  const [directoryPath, setDirectoryPath] = useState(initialPath);
  const [validation, setValidation] = useState<'valid' | 'invalid' | ''>('');
  const editedSinceFocus = useRef(false);
  const validationRequest = useRef(0);
  const mounted = useRef(true);
  const focused = useRef(false);

  useEffect(
    /**
     * Checks the supplied initial directory and reports a missing directory or lookup failure
     * while mounted.
     */
    function checkInitialDirectory() {
      mounted.current = true;
      const requestNumber = validationRequest.current;
      directoryExists(initialPath)
        .then(function showInitialValidation(exists) {
          if (mounted.current && requestNumber === validationRequest.current && !exists)
            setValidation('invalid');
        })
        .catch(function showValidationError(error: unknown) {
          if (mounted.current) onError(String(error));
        });
      return function cancelValidation() {
        mounted.current = false;
      };
    },
    [initialPath, onError],
  );

  useEffect(
    /**
     * Starts a timer for a successful validation message and returns a function that cancels
     * it.
     */
    function expireValidLabel() {
      if (validation !== 'valid') return;
      const labelTimer = window.setTimeout(function clearValidLabel() {
        setValidation('');
      }, validLabelDuration);
      return function cancelLabelTimer() {
        window.clearTimeout(labelTimer);
      };
    },
    [validation],
  );

  /**
   * Checks an edited path and reports it if the directory exists and no newer edit superseded
   * the check. Shows the result after the field loses focus and reports lookup errors.
   */
  async function validateManualEdit() {
    if (!editedSinceFocus.current) return;
    editedSinceFocus.current = false;
    const requestNumber = ++validationRequest.current;
    try {
      const exists = await directoryExists(directoryPath);
      if (requestNumber !== validationRequest.current) return;
      if (mounted.current && !focused.current) setValidation(exists ? 'valid' : 'invalid');
      if (focused.current) editedSinceFocus.current = true;
      if (exists) onChange(directoryPath);
    } catch (error) {
      onError(String(error));
    }
  }

  /**
   * Opens the directory picker using the current path as its suggested starting point, then
   * reports the selection or error. Canceling the picker starts validation of any pending
   * typed edit.
   */
  async function selectDirectory() {
    ++validationRequest.current;
    try {
      const selectedPath = await chooseDirectory(directoryPath);
      if (!selectedPath) {
        await validateManualEdit();
        return;
      }
      editedSinceFocus.current = false;
      setDirectoryPath(selectedPath);
      setValidation('');
      onChange(selectedPath);
    } catch (error) {
      onError(String(error));
    }
  }

  return (
    <div>
      <div className="settings-label">
        <label htmlFor="trash-directory">{appstrings.configuredTrashPath}</label>
        <span
          id="trash-directory-validation"
          role="status"
          className={`settings-validation ${validation}`}
        >
          {validation === 'valid'
            ? appstrings.validDirectory
            : validation === 'invalid'
              ? appstrings.invalidDirectory
              : ''}
        </span>
      </div>
      <div className="configuration-path">
        <TextInput
          id="trash-directory"
          value={directoryPath}
          disabled={disabled}
          aria-describedby="trash-directory-validation"
          aria-invalid={validation === 'invalid'}
          onChange={function editDirectory(event) {
            editedSinceFocus.current = true;
            ++validationRequest.current;
            onEdit();
            setDirectoryPath(event.currentTarget.value);
            setValidation('');
          }}
          onBlur={function leaveDirectory(event) {
            focused.current = false;
            if (
              event.relatedTarget instanceof HTMLElement &&
              event.relatedTarget.dataset.directoryPicker
            )
              return;
            onValidation(validateManualEdit());
          }}
          onFocus={function enterDirectory() {
            focused.current = true;
          }}
        />
        <Button
          variant="default"
          disabled={disabled}
          data-directory-picker="true"
          onClick={function changeDirectory() {
            onValidation(selectDirectory());
          }}
        >
          {appstrings.changeDirectory}
        </Button>
      </div>
    </div>
  );
}
