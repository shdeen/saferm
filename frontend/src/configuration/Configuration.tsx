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

/** Milliseconds without a further edit before the pending changes are saved. */
const saveDelay = 250;

/**
 * Shows the settings for editing and saves each accepted edit after a short pause in
 * typing. Edits still pending when the component unmounts are saved then. It reports a
 * failure of the service through `onFailure`, also for a save that fails after the
 * component unmounted.
 */
export function Configuration({
  revision,
  busy,
  perform,
  onFailure,
}: {
  /** Counter of finished operations. The settings reload when it changes. */
  revision: number;
  busy: boolean;
  /** Submits the reset request, and resolves once its first response has been presented. */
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
   * Saves the pending changes after any save that is already running. Returns a
   * promise that settles when the saves finish; a failed save is reported.
   */
  function savePendingChanges() {
    window.clearTimeout(saveTimer.current);
    const changes = pendingChanges.current;
    pendingChanges.current = {};
    if (Object.keys(changes).length === 0) return saveInProgress.current;
    saveInProgress.current = saveInProgress.current.then(async function saveChanges() {
      try {
        const savedSettings = await updateSettings(changes);
        if (changes.requireReview) {
          latestSavedReview.current = changes.requireReview;
          setSavedReview(changes.requireReview);
        }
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

  /** Adds the changes to the pending changes and restarts the save delay. */
  function scheduleSave(changes: Partial<Settings>) {
    pendingChanges.current = { ...pendingChanges.current, ...changes };
    window.clearTimeout(saveTimer.current);
    saveTimer.current = window.setTimeout(savePendingChanges, saveDelay);
  }

  function cancelRetentionSave() {
    delete pendingChanges.current.retainPeriod;
  }
  function cancelListLimitSave() {
    delete pendingChanges.current.listLimit;
  }
  function cancelDirectorySave() {
    delete pendingChanges.current.trashPath;
  }
  function cancelReviewSave() {
    delete pendingChanges.current.requireReview;
  }

  /** Waits for every save that has started and returns the review list as last saved. */
  async function awaitSavedReview() {
    await saveInProgress.current;
    return latestSavedReview.current;
  }

  useEffect(
    function loadConfiguration() {
      let mounted = true;
      setLoading(true);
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
      return function finishEditing() {
        mounted = false;
        void Promise.all([directoryValidation.current, ruleValidation.current]).then(
          savePendingChanges,
        );
      };
    },
    [revision],
  );

  /** Requests a reset to the default configuration once the checks and saving finish. */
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

/**
 * Shows the error for a value in the configuration file that could not be applied,
 * which the built-in value replaces.
 */
function InvalidValueMessage({ invalidValue }: { invalidValue: string }) {
  return (
    <Text size="sm" c="red" role="alert">
      {formatText(appstrings.invalidConfigValue, { value: invalidValue })}
    </Text>
  );
}

/**
 * Edits one setting that holds a whole number of 0 or more. Reports each whole number
 * as it is typed, and marks other text as invalid once focus leaves the field.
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
