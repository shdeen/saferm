import { MantineProvider } from '@mantine/core';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { Help } from './Help';
import { getVersion, openDocumentation } from '../bridge/desktop';
import { appstrings, formatText } from '../shared/text';

vi.mock('../bridge/desktop', function mockDesktop() {
  return { getVersion: vi.fn(), openDocumentation: vi.fn() };
});

/** Records failures reported by the Help component. */
const onFailure = vi.fn();

afterEach(cleanup);

// Kind: permanent. Help shows the version that the service reports.
it('shows the version of the running build', async function buildVersion() {
  vi.mocked(getVersion).mockResolvedValue('0.1.1');
  render(
    <MantineProvider env="test">
      <Help onFailure={onFailure} />
    </MantineProvider>,
  );
  expect(
    await screen.findByText(formatText(appstrings.helpVersion, { version: '0.1.1' })),
  ).toBeVisible();
});

// Kind: permanent. Learn More asks the service to open the documentation, and a failure to open it is reported.
it('opens the documentation from Learn More and reports a failure to open it', async function learnMore() {
  vi.mocked(getVersion).mockResolvedValue('0.1.1');
  vi.mocked(openDocumentation)
    .mockResolvedValueOnce(undefined)
    .mockRejectedValueOnce(new Error('no browser'));
  const user = userEvent.setup();
  render(
    <MantineProvider env="test">
      <Help onFailure={onFailure} />
    </MantineProvider>,
  );
  await user.click(screen.getByRole('button', { name: appstrings.learnMore }));
  expect(openDocumentation).toHaveBeenCalledTimes(1);
  expect(onFailure).not.toHaveBeenCalled();
  await user.click(screen.getByRole('button', { name: appstrings.learnMore }));
  await waitFor(function failureReported() {
    expect(onFailure).toHaveBeenCalledWith(expect.stringMatching(/no browser/));
  });
  expect(screen.queryByText(/no browser/)).toBeNull();
});
