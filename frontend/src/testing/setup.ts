import '@testing-library/jest-dom/vitest';
import { vi } from 'vitest';

/** Supplies media queries that initially report no match in the test window. */
Object.defineProperty(window, 'matchMedia', {
  value: vi.fn().mockImplementation(function matchMedia(query: string) {
    return {
      matches: false,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    };
  }),
});
/** Provides a resize observer that accepts subscriptions without issuing layout notifications. */
globalThis.ResizeObserver = class ResizeObserver {
  /** Accepts an observation request in the test document. */
  observe() {}
  /** Accepts a request to stop observing an element in the test document. */
  unobserve() {}
  /** Accepts a request to end resize observation in the test document. */
  disconnect() {}
};
/** Records scroll requests made by components in the test document. */
Element.prototype.scrollIntoView = vi.fn();
