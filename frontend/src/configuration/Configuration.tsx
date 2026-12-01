import { useEffect, useRef, useState } from 'react';
import { Button, Checkbox, Group, Loader, Stack, Text, TextInput, Title } from '@mantine/core';
import {
  openConfiguration,
  runOperation,
  updateSettings,
  type Settings,
  type Request,
} from '../bridge/operations';
import { appstrings, formatText } from '../shared/text';
import { TrashDirectory } from './TrashDirectory';
import { ReviewPaths } from './ReviewPaths';

/** Sets the delay in milliseconds between the last accepted edit and the automatic save. */
const saveDelay = 250;

/**
 * Renders the current settings and queues accepted edits for saving. A revision change reloads
 * the settings. Leaving the editor finishes pending checks and saves, with any failures
 * reported to the caller.
 */
export function Configuration({
  revision,
  busy,
  perform,
  onFailure,
}: {
  /** Triggers a settings reload when the operation revision changes. */
  revision: number;
  busy: boolean;
  /** Submits a configuration request and resolves after its response is presented. */
  perform: (request: Partial<Request>) => Promise<void>;
  /** Shows the text of a service failure to the user. */
  onFailure: (failure: string) => void;
}) {
  const [settings, setSettings] = useState<Settings>();
  const [savedReview, setSavedReview] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);
  const [resetting, setResetting] = useState(false);
  const pendingChanges = useRef<Partial<Settings>>({});
  const saveTimer = useRef<number | undefined>(undefined);
  const saveInProgress = useRef<Promise<unknown>>(Promise.resolve());
  const directoryValidation = useRef<Promise<void>>(Promise.resolve());
  const ruleValidation = useRef<Promise<void>>(Promise.resolve());
  const latestSavedReview = useRef<string[]>([]);

  /**
   * Clears the save timer and queues pending edits after any current save. Returns the promise
   * for all saves queued so far and reports save errors to the caller.
   */
  function savePendingChanges() {
    window.clearTimeout(saveTimer.current);
    const changes = pendingChanges.current;
    pendingChanges.current = {};
    if (Object.keys(changes).length === 0) return saveInProgress.current;
    /**
     * Sends the pending edits and updates the displayed configuration source and validation
     * messages. Reports any save error.
     */
    saveInProgress.current = saveInProgress.current.then(async function saveChanges() {
      try {
        const savedSettings = await updateSettings(changes);
        if (changes.requireReview) {
          latestSavedReview.current = changes.requireReview;
          setSavedReview(changes.requireReview);
        }
        /**
         * Returns settings with the saved source and validation fields, preserving edits in the
         * other fields.
         */
        setSettings(function updateSource(previousSettings) {
          return previousSettings
            ? {
                ...previousSettings,
                path: savedSettings.path,
                external: savedSettings.external,
                invalidTrashPath: savedSettings.invalidTrashPath,
                invalidRetainPeriod: savedSettings.invalidRetainPeriod,
                invalidListLimit: savedSettings.invalidListLimit,
                invalidCliNoNotify: savedSettings.invalidCliNoNotify,
              }
            : savedSettings;
        });
      } catch (saveError) {
        onFailure(String(saveError));
      }
    });
    return saveInProgress.current;
  }

  /** Merges the edits into the pending settings and restarts the save timer. */
  function scheduleSave(changes: Partial<Settings>) {
    pendingChanges.current = { ...pendingChanges.current, ...changes };
    window.clearTimeout(saveTimer.current);
    saveTimer.current = window.setTimeout(savePendingChanges, saveDelay);
  }

  /** Removes the unsaved retention period from the pending edits. */
  function cancelRetentionSave() {
    delete pendingChanges.current.retainPeriod;
  }
  /** Removes the unsaved CLI list limit from the pending edits. */
  function cancelListLimitSave() {
    delete pendingChanges.current.listLimit;
  }
  /** Removes the unsaved trash directory from the pending edits. */
  function cancelDirectorySave() {
    delete pendingChanges.current.trashPath;
  }
  /** Removes the unsaved review rules from the pending edits. */
  function cancelReviewSave() {
    delete pendingChanges.current.requireReview;
  }

  /** Waits for the currently queued saves and returns the last saved review rules. */
  async function awaitSavedReview() {
    await saveInProgress.current;
    return latestSavedReview.current;
  }

  useEffect(
    /**
     * Reloads the editor for this revision and returns the cleanup that finishes outstanding
     * edits.
     */
    function loadConfiguration() {
      let mounted = true;
      setLoading(true);
      /**
       * Waits for pending checks and saves, then reads the settings. Updates the editor or
       * reports a read failure while it is still mounted.
       */
      async function loadSettings() {
        await directoryValidation.current;
        await ruleValidation.current;
        await saveInProgress.current;
        try {
          const response = await runOperation({ Command: 'config' });
          if (!mounted) return;
          // Settings that arrive with an error hold a malformed review rule, which the
          // rule list reports beside the rule.
          if (!response.result.config && response.error) onFailure(response.error);
          setSettings(response.result.config ?? undefined);
          latestSavedReview.current = response.result.config?.requireReview ?? [];
          setSavedReview(latestSavedReview.current);
        } catch (loadError) {
          if (mounted) onFailure(String(loadError));
        } finally {
          if (mounted) setLoading(false);
        }
      }
      void loadSettings();
      /**
       * Stops the current load from updating the editor and schedules a save after validation
       * finishes.
       */
      return function finishEditing() {
        mounted = false;
        void Promise.all([directoryValidation.current, ruleValidation.current]).then(
          savePendingChanges,
        );
      };
    },
    [revision],
  );

  /**
   * Waits for validation and saving, then submits a request to restore the default
   * configuration.
   */
  async function resetConfiguration() {
    setResetting(true);
    try {
      await directoryValidation.current;
      await ruleValidation.current;
      await savePendingChanges();
      await perform({ Command: 'config', Setup: true, Reset: true });
    } finally {
      setResetting(false);
    }
  }

  return (
    <section className="configuration-panel">
      <Stack gap="xl">
        <Title order={2}>{appstrings.settings}</Title>
        {loading ? (
          <Loader size="sm" />
        ) : (
          settings && (
            <form
              className="configuration-fields"
              onSubmit={function preventSubmit(event) {
                event.preventDefault();
              }}
            >
              <div>
                <div id="configuration-source-label" className="settings-label">
                  {appstrings.configSource}
                </div>
                <div className="configuration-path">
                  <div
                    className="configuration-source"
                    aria-labelledby="configuration-source-label"
                    title={settings.external ? settings.path : appstrings.embedded}
                  >
                    {settings.external ? settings.path : appstrings.embedded}
                  </div>
                  <Button
                    variant="default"
                    disabled={!settings.external || busy}
                    onClick={async function openFile() {
                      try {
                        await openConfiguration();
                      } catch (openError) {
                        onFailure(String(openError));
                      }
                    }}
                  >
                    {appstrings.openConfig}
                  </Button>
                </div>
                {settings.path && !settings.external && (
                  <Text size="xs" c="dimmed" mt={6}>
                    {appstrings.configPath}: {settings.path}
                  </Text>
                )}
              </div>
              <TrashDirectory
                initialPath={settings.trashPath ?? ''}
                disabled={busy || resetting}
                onError={onFailure}
                onEdit={cancelDirectorySave}
                onValidation={function trackValidation(validation) {
                  directoryValidation.current = validation;
                }}
                onChange={function saveDirectory(trashPath) {
                  scheduleSave({ trashPath });
                }}
              />
              {settings.invalidTrashPath && (
                <InvalidValueMessage invalidValue={settings.invalidTrashPath} />
              )}
              <WholeNumberField
                fieldID="history-retention"
                label={appstrings.retention}
                initialValue={settings.retainPeriod}
                disabled={busy || resetting}
                onChange={function saveRetention(retainPeriod) {
                  scheduleSave({ retainPeriod });
                }}
                onInvalid={cancelRetentionSave}
              />
              {settings.invalidRetainPeriod && (
                <InvalidValueMessage invalidValue={settings.invalidRetainPeriod} />
              )}
              <WholeNumberField
                fieldID="list-limit"
                label={appstrings.listLimit}
                initialValue={settings.listLimit}
                disabled={busy || resetting}
                onChange={function saveListLimit(listLimit) {
                  scheduleSave({ listLimit });
                }}
                onInvalid={cancelListLimitSave}
              />
              {settings.invalidListLimit && (
                <InvalidValueMessage invalidValue={settings.invalidListLimit} />
              )}
              <Checkbox
                label={appstrings.cliNoNotify}
                defaultChecked={settings.cliNoNotify ?? false}
                disabled={busy || resetting}
                onChange={function saveNotificationSetting(event) {
                  scheduleSave({ cliNoNotify: event.currentTarget.checked });
                }}
              />
              {settings.invalidCliNoNotify && (
                <InvalidValueMessage invalidValue={settings.invalidCliNoNotify} />
              )}
              <ReviewPaths
                initialPaths={settings.requireReview ?? []}
                savedPaths={savedReview}
                awaitSavedPaths={awaitSavedReview}
                disabled={busy || resetting}
                onError={onFailure}
                onEdit={cancelReviewSave}
                onValidation={function trackRuleValidation(validation) {
                  ruleValidation.current = validation;
                }}
                onChange={function saveReviewPaths(requireReview) {
                  scheduleSave({ requireReview });
                }}
              />
            </form>
          )
        )}
        <Group>
          <Button
            variant="default"
            disabled={busy || loading || resetting}
            onClick={function reset() {
              void resetConfiguration();
            }}
          >
            {appstrings.resetConfig}
          </Button>
        </Group>
      </Stack>
    </section>
  );
}

/** Shows the value from the configuration file that SafeRM replaced with a default. */
function InvalidValueMessage({ invalidValue }: { invalidValue: string }) {
  return (
    <Text size="sm" c="red" role="alert">
      {formatText(appstrings.invalidConfigValue, { value: invalidValue })}
    </Text>
  );
}

/**
 * Renders a setting for a nonnegative whole number. Reports each valid edit immediately and
 * marks invalid text when the edited field loses focus.
 */
function WholeNumberField({
  fieldID,
  label,
  initialValue,
  disabled,
  onChange,
  onInvalid,
}: {
  /** The element ID of the field, which also names its validation message. */
  fieldID: string;
  label: string;
  initialValue: number | null;
  disabled: boolean;
  onChange: (wholeNumber: number) => void;
  /** Called when an edit leaves text that is not a whole number. */
  onInvalid: () => void;
}) {
  const [numberText, setNumberText] = useState(initialValue?.toString() ?? '');
  const [invalid, setInvalid] = useState(false);
  const editedSinceFocus = useRef(false);
  const validNumber = /^\d+$/.test(numberText) && Number.isSafeInteger(Number(numberText));
  const validationID = `${fieldID}-validation`;

  return (
    <div>
      <div className="settings-label">
        <label htmlFor={fieldID}>{label}</label>
        <span id={validationID} className="settings-validation invalid" role="status">
          {invalid ? appstrings.invalidNumber : ''}
        </span>
      </div>
      <TextInput
        id={fieldID}
        className="retention-input"
        inputMode="numeric"
        value={numberText}
        disabled={disabled}
        aria-invalid={invalid}
        aria-describedby={validationID}
        onChange={function editNumber(event) {
          const editedText = event.currentTarget.value;
          setNumberText(editedText);
          setInvalid(false);
          editedSinceFocus.current = true;
          const wholeNumber = Number(editedText);
          if (/^\d+$/.test(editedText) && Number.isSafeInteger(wholeNumber)) onChange(wholeNumber);
          else onInvalid();
        }}
        onBlur={function validateNumber() {
          if (editedSinceFocus.current) setInvalid(!validNumber);
          editedSinceFocus.current = false;
        }}
      />
    </div>
  );
}
