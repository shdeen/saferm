import { MantineProvider } from '@mantine/core';
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Configuration } from './Configuration';
import {
  runOperation,
  updateSettings,
  directoryExists,
  ruleMalformed,
  chooseDirectory,
  openConfiguration,
} from '../bridge/operations';
import { Outcome } from '../../bindings/github.com/shdeen/saferm/cmd/saferm-app/models';
import { appstrings, formatText } from '../shared/text';

vi.mock('../bridge/operations', function mockSettingsBridge() {
  return {
    runOperation: vi.fn(),
    updateSettings: vi.fn(),
    directoryExists: vi.fn(),
    ruleMalformed: vi.fn(),
    chooseDirectory: vi.fn(),
    openConfiguration: vi.fn(),
  };
});

/** Provides the configuration returned by the default settings stub. */
const storedSettings = {
  trashPath: '/trash',
  retainPeriod: 30,
  listLimit: 20,
  cliNoNotify: false,
  requireReview: ['~/.*'],
  path: '/config.toml',
  external: true,
};
/** Records reset requests from the settings form. */
const perform = vi.fn();
/** Records the errors that the settings page reports. */
const onFailure = vi.fn();

/** Starts the simulated clock and supplies responses for reading, validating, and saving settings. */
beforeEach(function prepareSettings() {
  vi.useFakeTimers();
  onFailure.mockReset();
  vi.mocked(runOperation).mockResolvedValue({
    result: { config: storedSettings },
    error: '',
    outcome: Outcome.Completed,
  });
  vi.mocked(directoryExists).mockImplementation(async function existingDirectory(path) {
    return path !== '/missing';
  });
  vi.mocked(ruleMalformed).mockImplementation(async function unclosedSet(pattern) {
    return pattern.includes('[') && !pattern.includes(']');
  });
  vi.mocked(updateSettings).mockImplementation(async function persistSettings(changes) {
    return { ...storedSettings, ...changes };
  });
  vi.mocked(chooseDirectory).mockResolvedValue('/selected');
  vi.mocked(openConfiguration).mockResolvedValue(undefined);
});

/** Unmounts the settings editor and restores real timers. */
afterEach(function restoreTimers() {
  cleanup();
  vi.useRealTimers();
});

/** Mounts the settings editor and waits for its initial updates. */
async function renderSettings() {
  await act(async function mountSettings() {
    render(
      <MantineProvider env="test">
        <Configuration revision={0} busy={false} perform={perform} onFailure={onFailure} />
      </MantineProvider>,
    );
  });
}

/** Advances the simulated clock by the supplied milliseconds and flushes resulting updates. */
async function advanceTime(milliseconds: number) {
  await act(async function advanceTimers() {
    await vi.advanceTimersByTimeAsync(milliseconds);
  });
}

describe('Settings editing', function settingsTests() {
  it('saves the final valid integer after 250 ms and flags invalid input only after blur', async function retentionEditing() {
    await renderSettings();
    const retentionField = screen.getByLabelText(appstrings.retention);
    fireEvent.change(retentionField, { target: { value: '4' } });
    await advanceTime(200);
    fireEvent.change(retentionField, { target: { value: '42' } });
    await advanceTime(249);
    expect(updateSettings).not.toHaveBeenCalled();
    await advanceTime(1);
    expect(updateSettings).toHaveBeenLastCalledWith({ retainPeriod: 42 });
    fireEvent.change(retentionField, { target: { value: '4.2' } });
    await advanceTime(250);
    expect(screen.queryByText(appstrings.invalidNumber)).not.toBeInTheDocument();
    fireEvent.blur(retentionField);
    expect(screen.getByText(appstrings.invalidNumber)).toBeVisible();
    expect(updateSettings).toHaveBeenCalledTimes(1);
  });

  it('shows an error for each value that the configuration file could not apply until a save replaces it', async function replacedValues() {
    vi.mocked(runOperation).mockResolvedValue({
      result: { config: { ...storedSettings, invalidRetainPeriod: '-5' } },
      error: '',
      outcome: Outcome.Completed,
    });
    await renderSettings();
    const errorStart = appstrings.invalidConfigValue.split('{value}')[0];
    expect(
      screen.getByText(formatText(appstrings.invalidConfigValue, { value: '-5' })),
    ).toBeVisible();
    expect(
      screen.getAllByText(function replacedValueError(text) {
        return text.startsWith(errorStart);
      }),
    ).toHaveLength(1);

    vi.mocked(runOperation).mockResolvedValue({
      result: { config: { ...storedSettings, invalidTrashPath: '/blocked' } },
      error: '',
      outcome: Outcome.Completed,
    });
    cleanup();
    await renderSettings();
    expect(
      screen.getByText(formatText(appstrings.invalidConfigValue, { value: '/blocked' })),
    ).toBeVisible();
    fireEvent.change(screen.getByLabelText(appstrings.retention), { target: { value: '42' } });
    await advanceTime(250);
    expect(updateSettings).toHaveBeenLastCalledWith({ retainPeriod: 42 });
    expect(
      screen.queryByText(function replacedValueError(text) {
        return text.startsWith(errorStart);
      }),
    ).not.toBeInTheDocument();
  });

  it('validates typed directories on blur and clears valid feedback after five seconds', async function directoryEditing() {
    await renderSettings();
    const directoryField = screen.getByLabelText(appstrings.configuredTrashPath);
    fireEvent.focus(directoryField);
    fireEvent.change(directoryField, { target: { value: '/missing' } });
    await advanceTime(300);
    expect(screen.queryByText('directory does not exist')).not.toBeInTheDocument();
    await act(async function blurMissingDirectory() {
      fireEvent.blur(directoryField);
    });
    expect(screen.getByText('directory does not exist')).toBeVisible();
    await advanceTime(6000);
    expect(screen.getByText('directory does not exist')).toBeVisible();
    expect(updateSettings).not.toHaveBeenCalled();
    fireEvent.focus(directoryField);
    fireEvent.change(directoryField, { target: { value: '/valid' } });
    await act(async function blurValidDirectory() {
      fireEvent.blur(directoryField);
    });
    expect(screen.getByText('valid')).toBeVisible();
    await advanceTime(250);
    expect(updateSettings).toHaveBeenLastCalledWith({ trashPath: '/valid' });
    await advanceTime(4750);
    expect(screen.queryByText('valid')).not.toBeInTheDocument();
  });

  it('flags an invalid directory loaded from configuration', async function invalidSavedDirectory() {
    vi.mocked(runOperation).mockResolvedValue({
      result: { config: { ...storedSettings, trashPath: '/missing' } },
      error: '',
      outcome: Outcome.Completed,
    });
    await renderSettings();
    expect(screen.getByText('directory does not exist')).toBeVisible();
    expect(updateSettings).not.toHaveBeenCalled();
  });

  it('uses a selected directory without showing validation feedback', async function selectedDirectory() {
    await renderSettings();
    await act(async function selectDirectory() {
      fireEvent.click(screen.getByRole('button', { name: 'Change' }));
    });
    expect(screen.getByLabelText(appstrings.configuredTrashPath)).toHaveValue('/selected');
    await advanceTime(250);
    expect(updateSettings).toHaveBeenLastCalledWith({ trashPath: '/selected' });
    expect(screen.queryByText('valid')).not.toBeInTheDocument();
    expect(screen.queryByText('directory does not exist')).not.toBeInTheDocument();
  });

  it('opens the configuration through the desktop and preserves reset behavior', async function configurationActions() {
    await renderSettings();
    await act(async function openFile() {
      fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    });
    expect(openConfiguration).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole('button', { name: appstrings.resetConfig }));
    await advanceTime(0);
    expect(perform).toHaveBeenCalledWith({ Command: 'config', Setup: true, Reset: true });
  });

  it('adds, edits and removes arbitrary review paths', async function reviewPathEditing() {
    await renderSettings();
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    const reviewList = screen.getByRole('group', { name: appstrings.reviewRules });
    const reviewInputs = within(reviewList).getAllByRole('textbox');
    fireEvent.change(reviewInputs[1], { target: { value: 'any value' } });
    await advanceTime(250);
    expect(updateSettings).toHaveBeenLastCalledWith({ requireReview: ['~/.*', 'any value'] });
    fireEvent.click(screen.getByRole('button', { name: 'Remove' }));
    await advanceTime(250);
    expect(updateSettings).toHaveBeenLastCalledWith({ requireReview: ['~/.*'] });
  });

  // Kind: permanent. A malformed rule typed into a row is not saved, and its row says so.
  it('keeps a malformed review rule unsaved and flags its row after blur', async function malformedRuleEditing() {
    await renderSettings();
    const ruleField = screen.getByLabelText(`${appstrings.reviewRule} 1`);
    fireEvent.focus(ruleField);
    fireEvent.change(ruleField, { target: { value: '[abc' } });
    await advanceTime(300);
    expect(updateSettings).not.toHaveBeenCalled();
    expect(screen.queryByText(appstrings.invalidRule)).not.toBeInTheDocument();
    fireEvent.blur(ruleField);
    expect(screen.getByText(appstrings.invalidRule)).toBeVisible();
    expect(ruleField).toHaveValue('[abc');
    expect(screen.queryByText(appstrings.malformedRule)).not.toBeInTheDocument();
    fireEvent.focus(ruleField);
    fireEvent.change(ruleField, { target: { value: '[abc]' } });
    await advanceTime(250);
    expect(updateSettings).toHaveBeenLastCalledWith({ requireReview: ['[abc]'] });
    fireEvent.blur(ruleField);
    expect(screen.queryByText(appstrings.invalidRule)).not.toBeInTheDocument();
  });

  // Kind: permanent. A malformed rule that is already saved is flagged beside its row and on the page.
  it('flags a malformed review rule loaded from configuration', async function malformedSavedRule() {
    const serviceError = 'review rule error from the service';
    vi.mocked(runOperation).mockResolvedValue({
      result: { config: { ...storedSettings, requireReview: ['~/.*', '[abc'] } },
      error: serviceError,
      outcome: Outcome.Completed,
    });
    await renderSettings();
    expect(screen.getByText(appstrings.invalidRule)).toBeVisible();
    expect(screen.getByText(appstrings.malformedRule)).toBeVisible();
    expect(screen.queryByText(serviceError)).not.toBeInTheDocument();
    expect(updateSettings).not.toHaveBeenCalled();
    const ruleField = screen.getByLabelText(`${appstrings.reviewRule} 2`);
    fireEvent.focus(ruleField);
    fireEvent.change(ruleField, { target: { value: '[abc]' } });
    await advanceTime(250);
    expect(updateSettings).toHaveBeenLastCalledWith({ requireReview: ['~/.*', '[abc]'] });
    expect(screen.queryByText(appstrings.malformedRule)).not.toBeInTheDocument();
  });

  // Kind: permanent. A valid rule text that a malformed edit replaces before it is saved is never saved.
  it('does not save an earlier valid rule after the row becomes malformed', async function cancelSupersededRule() {
    await renderSettings();
    const ruleField = screen.getByLabelText(`${appstrings.reviewRule} 1`);
    fireEvent.change(ruleField, { target: { value: 'notes' } });
    await advanceTime(100);
    fireEvent.change(ruleField, { target: { value: 'notes[' } });
    await advanceTime(300);
    expect(updateSettings).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    fireEvent.change(screen.getByLabelText(`${appstrings.reviewRule} 2`), {
      target: { value: 'other' },
    });
    await advanceTime(250);
    expect(updateSettings).toHaveBeenLastCalledWith({ requireReview: ['~/.*', 'other'] });
  });

  // Kind: permanent. A rule counts as saved only once it is written, also when another field delays the write.
  it('keeps the written rule when a malformed edit follows a delayed save', async function delayedRuleSave() {
    for (const correctsRule of [false, true]) {
      vi.mocked(updateSettings).mockClear();
      await renderSettings();
      const ruleField = screen.getByLabelText(`${appstrings.reviewRule} 1`);
      fireEvent.change(ruleField, { target: { value: 'notes' } });
      await advanceTime(100);
      fireEvent.change(screen.getByLabelText(appstrings.retention), { target: { value: '42' } });
      await advanceTime(200);
      fireEvent.change(ruleField, { target: { value: 'notes[' } });
      await advanceTime(300);
      expect(updateSettings).toHaveBeenCalledTimes(1);
      expect(updateSettings).toHaveBeenLastCalledWith({ retainPeriod: 42 });
      if (correctsRule) {
        fireEvent.change(ruleField, { target: { value: 'notes' } });
        await advanceTime(250);
        expect(updateSettings).toHaveBeenLastCalledWith({ requireReview: ['notes'] });
      } else {
        fireEvent.click(screen.getByRole('button', { name: 'Add' }));
        fireEvent.change(screen.getByLabelText(`${appstrings.reviewRule} 2`), {
          target: { value: 'other' },
        });
        await advanceTime(250);
        expect(updateSettings).toHaveBeenLastCalledWith({ requireReview: ['~/.*', 'other'] });
      }
      cleanup();
    }
  });

  // Kind: permanent. A rule restored while an earlier edit is being written is written afterwards.
  it('writes a rule that is restored while an earlier edit is being written', async function restoreDuringWrite() {
    await renderSettings();
    let finishWrite!: () => void;
    const slowWrite = new Promise<typeof storedSettings>(function waitForWrite(resolve) {
      finishWrite = function resolveWrite() {
        resolve({ ...storedSettings, requireReview: ['notes'] });
      };
    });
    vi.mocked(updateSettings).mockReturnValueOnce(slowWrite);
    const ruleField = screen.getByLabelText(`${appstrings.reviewRule} 1`);
    fireEvent.change(ruleField, { target: { value: 'notes' } });
    await advanceTime(250);
    expect(updateSettings).toHaveBeenLastCalledWith({ requireReview: ['notes'] });
    fireEvent.change(ruleField, { target: { value: '~/.*' } });
    await advanceTime(100);
    await act(async function completeWrite() {
      finishWrite();
    });
    await advanceTime(300);
    expect(updateSettings).toHaveBeenLastCalledWith({ requireReview: ['~/.*'] });
    expect(ruleField).toHaveValue('~/.*');
  });

  // Kind: permanent. A row with malformed text keeps its last successfully saved rule when another row is saved.
  it('keeps the saved rule of a malformed row whether the write before it fails or succeeds', async function rowEditAfterWrite() {
    for (const firstWriteFails of [true, false]) {
      vi.mocked(updateSettings).mockClear();
      vi.mocked(runOperation).mockResolvedValue({
        result: { config: { ...storedSettings, requireReview: ['annual', 'monthly'] } },
        error: '',
        outcome: Outcome.Completed,
      });
      await renderSettings();
      let settleWrite!: () => void;
      const slowWrite = new Promise<typeof storedSettings>(function waitForWrite(resolve, reject) {
        settleWrite = function finishWrite() {
          if (firstWriteFails) reject(new Error('write failed'));
          else resolve({ ...storedSettings, requireReview: ['quarterly', 'monthly'] });
        };
      });
      vi.mocked(updateSettings).mockReturnValueOnce(slowWrite);
      const firstField = screen.getByLabelText(`${appstrings.reviewRule} 1`);
      fireEvent.change(firstField, { target: { value: 'quarterly' } });
      await advanceTime(250);
      expect(updateSettings).toHaveBeenLastCalledWith({ requireReview: ['quarterly', 'monthly'] });
      fireEvent.change(firstField, { target: { value: 'quarterly[' } });
      fireEvent.change(screen.getByLabelText(`${appstrings.reviewRule} 2`), {
        target: { value: 'weekly' },
      });
      await advanceTime(100);
      await act(async function finishFirstWrite() {
        settleWrite();
      });
      await advanceTime(300);
      expect(updateSettings).toHaveBeenLastCalledWith({
        requireReview: [firstWriteFails ? 'annual' : 'quarterly', 'weekly'],
      });
      cleanup();
    }
  });

  // Kind: permanent. A rule edit that is still being checked when the page closes is saved only when well formed.
  it('saves a well-formed rule edit when navigation occurs during its check', async function navigateDuringRuleCheck() {
    for (const checkedAsMalformed of [false, true]) {
      vi.mocked(updateSettings).mockClear();
      await renderSettings();
      let resolveCheck!: (malformed: boolean) => void;
      const checkPromise = new Promise<boolean>(function waitForCheck(resolve) {
        resolveCheck = resolve;
      });
      vi.mocked(ruleMalformed).mockReturnValueOnce(checkPromise);
      fireEvent.change(screen.getByLabelText(`${appstrings.reviewRule} 1`), {
        target: { value: 'notes' },
      });
      cleanup();
      await act(async function completeCheck() {
        resolveCheck(checkedAsMalformed);
      });
      if (checkedAsMalformed) expect(updateSettings).not.toHaveBeenCalled();
      else expect(updateSettings).toHaveBeenCalledWith({ requireReview: ['notes'] });
    }
  });

  // Kind: permanent. The two command-line settings show the values in effect.
  it('shows the list limit and the command-line notification setting in effect', async function commandLineSettings() {
    await renderSettings();
    expect(screen.getByLabelText(appstrings.listLimit)).toHaveValue('20');
    expect(screen.getByRole('checkbox', { name: appstrings.cliNoNotify })).not.toBeChecked();
  });

  // Kind: permanent. A list limit is saved alone, zero included; other text is not saved and is marked after blur.
  it('saves a whole-number list limit, including zero, and marks other text after blur', async function listLimitEditing() {
    await renderSettings();
    const limitField = screen.getByLabelText(appstrings.listLimit);
    fireEvent.change(limitField, { target: { value: '0' } });
    await advanceTime(250);
    expect(updateSettings).toHaveBeenLastCalledWith({ listLimit: 0 });
    fireEvent.change(limitField, { target: { value: '-1' } });
    await advanceTime(250);
    expect(updateSettings).toHaveBeenCalledTimes(1);
    expect(screen.queryByText(appstrings.invalidNumber)).not.toBeInTheDocument();
    fireEvent.blur(limitField);
    expect(screen.getByText(appstrings.invalidNumber)).toBeVisible();
    fireEvent.change(limitField, { target: { value: '7' } });
    await advanceTime(250);
    expect(updateSettings).toHaveBeenLastCalledWith({ listLimit: 7 });
  });

  // Kind: permanent. The notification setting is saved alone when it is switched on and when it is switched off.
  it('saves the command-line notification setting on and off', async function notificationSetting() {
    await renderSettings();
    const notificationSetting = screen.getByRole('checkbox', { name: appstrings.cliNoNotify });
    fireEvent.click(notificationSetting);
    await advanceTime(250);
    expect(updateSettings).toHaveBeenLastCalledWith({ cliNoNotify: true });
    fireEvent.click(notificationSetting);
    await advanceTime(250);
    expect(updateSettings).toHaveBeenLastCalledWith({ cliNoNotify: false });
    expect(updateSettings).toHaveBeenCalledTimes(2);
  });

  // Kind: permanent. Quick changes to both settings are saved, also when the page closes first, and a later edit elsewhere leaves them out.
  it('saves quick changes to both command-line settings and keeps them out of later saves', async function quickCommandLineChanges() {
    for (const leavesPage of [false, true]) {
      vi.mocked(updateSettings).mockClear();
      await renderSettings();
      fireEvent.change(screen.getByLabelText(appstrings.listLimit), { target: { value: '5' } });
      await advanceTime(100);
      fireEvent.click(screen.getByRole('checkbox', { name: appstrings.cliNoNotify }));
      if (leavesPage) {
        cleanup();
        await advanceTime(0);
      } else {
        await advanceTime(250);
      }
      expect(updateSettings).toHaveBeenCalledTimes(1);
      expect(updateSettings).toHaveBeenLastCalledWith({ listLimit: 5, cliNoNotify: true });
      if (!leavesPage) {
        fireEvent.change(screen.getByLabelText(appstrings.retention), { target: { value: '42' } });
        await advanceTime(250);
        expect(updateSettings).toHaveBeenLastCalledWith({ retainPeriod: 42 });
        expect(screen.getByLabelText(appstrings.listLimit)).toHaveValue('5');
        expect(screen.getByRole('checkbox', { name: appstrings.cliNoNotify })).toBeChecked();
      }
      cleanup();
    }
  });

  // Kind: permanent. A file value that could not be applied for either setting is named until a save replaces it.
  it('names an unusable list limit and notification setting from the file until a save', async function unusableCommandLineValues() {
    vi.mocked(runOperation).mockResolvedValue({
      result: {
        config: { ...storedSettings, invalidListLimit: '-3', invalidCliNoNotify: 'maybe' },
      },
      error: '',
      outcome: Outcome.Completed,
    });
    await renderSettings();
    expect(
      screen.getByText(formatText(appstrings.invalidConfigValue, { value: '-3' })),
    ).toBeVisible();
    expect(
      screen.getByText(formatText(appstrings.invalidConfigValue, { value: 'maybe' })),
    ).toBeVisible();
    fireEvent.click(screen.getByRole('checkbox', { name: appstrings.cliNoNotify }));
    await advanceTime(250);
    expect(
      screen.queryByText(formatText(appstrings.invalidConfigValue, { value: '-3' })),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByText(formatText(appstrings.invalidConfigValue, { value: 'maybe' })),
    ).not.toBeInTheDocument();
  });

  it('does not save an earlier valid number after the field becomes invalid', async function cancelSupersededNumber() {
    await renderSettings();
    const retentionField = screen.getByLabelText(appstrings.retention);
    fireEvent.change(retentionField, { target: { value: '42' } });
    await advanceTime(100);
    fireEvent.change(retentionField, { target: { value: '42x' } });
    await advanceTime(300);
    expect(updateSettings).not.toHaveBeenCalled();
  });

  it('finishes directory validation and saving before resetting', async function resetDuringValidation() {
    await renderSettings();
    let resolveValidation!: (exists: boolean) => void;
    const validationPromise = new Promise<boolean>(function waitForValidation(resolve) {
      resolveValidation = resolve;
    });
    vi.mocked(directoryExists).mockReturnValueOnce(validationPromise);
    const directoryField = screen.getByLabelText(appstrings.configuredTrashPath);
    fireEvent.change(directoryField, { target: { value: '/valid' } });
    fireEvent.blur(directoryField);
    fireEvent.click(screen.getByRole('button', { name: appstrings.resetConfig }));
    await advanceTime(0);
    expect(perform).not.toHaveBeenCalled();
    await act(async function completeValidation() {
      resolveValidation(true);
    });
    expect(updateSettings).toHaveBeenCalledWith({ trashPath: '/valid' });
    expect(perform).toHaveBeenCalledWith({ Command: 'config', Setup: true, Reset: true });
    await advanceTime(500);
    expect(updateSettings).toHaveBeenCalledTimes(1);
  });

  it('saves a directory edit when navigation occurs during validation', async function navigateDuringValidation() {
    await renderSettings();
    let resolveValidation!: (exists: boolean) => void;
    const validationPromise = new Promise<boolean>(function waitForValidation(resolve) {
      resolveValidation = resolve;
    });
    vi.mocked(directoryExists).mockReturnValueOnce(validationPromise);
    const directoryField = screen.getByLabelText(appstrings.configuredTrashPath);
    fireEvent.change(directoryField, { target: { value: '/valid' } });
    fireEvent.blur(directoryField);
    cleanup();
    await act(async function completeValidation() {
      resolveValidation(true);
    });
    expect(updateSettings).toHaveBeenCalledWith({ trashPath: '/valid' });
  });

  it('displays reloaded settings after reset', async function displayResetValues() {
    const mountedSettings = render(
      <MantineProvider env="test">
        <Configuration revision={0} busy={false} perform={perform} onFailure={onFailure} />
      </MantineProvider>,
    );
    await advanceTime(0);
    fireEvent.change(screen.getByLabelText(appstrings.retention), { target: { value: '42' } });
    await advanceTime(250);
    vi.mocked(runOperation).mockResolvedValue({
      result: {
        config: {
          ...storedSettings,
          trashPath: '/reset',
          retainPeriod: 7,
          requireReview: ['reset rule'],
        },
      },
      error: '',
      outcome: Outcome.Completed,
    });
    mountedSettings.rerender(
      <MantineProvider env="test">
        <Configuration revision={1} busy={false} perform={perform} onFailure={onFailure} />
      </MantineProvider>,
    );
    await advanceTime(0);
    expect(screen.getByLabelText(appstrings.retention)).toHaveValue('7');
    expect(screen.getByLabelText(appstrings.configuredTrashPath)).toHaveValue('/reset');
    expect(screen.getByLabelText(`${appstrings.reviewRule} 1`)).toHaveValue('reset rule');
  });

  // Kind: permanent. A failure of the service is reported to the app and not shown inside Settings.
  it('reports a settings load, save, and file opening that fail', async function reportedFailures() {
    vi.mocked(updateSettings).mockRejectedValue(
      new Error('the configuration could not be written'),
    );
    vi.mocked(openConfiguration).mockRejectedValue(new Error('the file could not be opened'));
    await renderSettings();
    expect(onFailure).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('checkbox', { name: appstrings.cliNoNotify }));
    await advanceTime(250);
    expect(onFailure).toHaveBeenCalledWith(
      expect.stringMatching(/the configuration could not be written/),
    );
    fireEvent.click(screen.getByRole('button', { name: appstrings.openConfig }));
    await advanceTime(0);
    expect(onFailure).toHaveBeenCalledWith(expect.stringMatching(/the file could not be opened/));
    expect(screen.queryByText(/could not be/)).not.toBeInTheDocument();
    cleanup();
    onFailure.mockReset();
    vi.mocked(runOperation).mockResolvedValue({
      result: {},
      error: 'the configuration could not be read',
      outcome: Outcome.Failed,
    });
    await renderSettings();
    expect(onFailure).toHaveBeenCalledWith('the configuration could not be read');
  });
});
