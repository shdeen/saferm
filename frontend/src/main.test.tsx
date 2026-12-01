import { cleanup, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';

vi.mock('./bridge/operations', async function mockBridge() {
  const models = await import('../bindings/github.com/shdeen/saferm/cmd/saferm-app/models');
  return {
    Outcome: models.Outcome,
    getOperationPage: vi.fn().mockResolvedValue({ actions: [], total: 0, pending: 0 }),
    getOperationStatuses: vi.fn().mockResolvedValue({}),
    locateOperation: vi.fn(),
    runOperation: vi.fn(),
    chooseFile: vi.fn(),
    chooseDirectory: vi.fn(),
  };
});

vi.mock('./bridge/desktop', function mockDesktop() {
  return {
    takeReview: vi.fn().mockResolvedValue({ id: 0, decision: '', failure: '', result: {} }),
    onReview: vi.fn().mockReturnValue(function unsubscribe() {}),
    onFailure: vi.fn().mockReturnValue(function unsubscribe() {}),
    getVersion: vi.fn(),
    openDocumentation: vi.fn(),
  };
});

/** Clears the rendered app, stored color scheme, and document contents between startup tests. */
afterEach(function resetDocument() {
  cleanup();
  window.localStorage.clear();
  document.documentElement.removeAttribute('data-mantine-color-scheme');
  document.body.replaceChildren();
});

// Permanent: with no stored choice, the interface starts in the operating system's scheme.
it('starts in the dark scheme when the operating system is dark', async function systemScheme() {
  vi.mocked(window.matchMedia).mockImplementation(function darkSystem(query: string) {
    return {
      matches: query.includes('prefers-color-scheme: dark'),
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    } as unknown as MediaQueryList;
  });
  const root = document.createElement('div');
  root.id = 'root';
  document.body.append(root);
  await import('./main');
  await waitFor(function schemeApplied() {
    expect(document.documentElement.getAttribute('data-mantine-color-scheme')).toBe('dark');
  });
});
