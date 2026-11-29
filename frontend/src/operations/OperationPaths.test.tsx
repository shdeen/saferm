import { MantineProvider } from '@mantine/core';
import { act, cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { OperationPaths } from './OperationPaths';
import { theme } from '../app/theme';
import { appstrings } from '../shared/text';

/** Pixels that the stand-in text measurement gives each character. */
const characterWidth = 8;

type ObservedSize = { target: Element; report: ResizeObserverCallback };

/** The elements whose size the rendered component observes, with the function that reports a size to it. */
let observedSizes: ObservedSize[] = [];

/** Gives every observed element the width, as a layout of that width does. */
function layOut(lineWidth: number) {
  act(function reportWidth() {
    for (const { target, report } of observedSizes) {
      Object.defineProperty(target, 'clientWidth', { value: lineWidth, configurable: true });
      report(
        [
          {
            target,
            contentRect: { width: lineWidth },
            contentBoxSize: [{ inlineSize: lineWidth }],
          } as unknown as ResizeObserverEntry,
        ],
        {} as ResizeObserver,
      );
    }
  });
}

function renderPaths(source: string, destination?: string) {
  return render(
    <MantineProvider env="test" theme={theme}>
      <OperationPaths source={source} destination={destination} />
    </MantineProvider>,
  );
}

beforeEach(function prepareLayout() {
  observedSizes = [];
  vi.stubGlobal(
    'ResizeObserver',
    class ReportingResizeObserver {
      report: ResizeObserverCallback;
      constructor(report: ResizeObserverCallback) {
        this.report = report;
      }
      observe(target: Element) {
        observedSizes.push({ target, report: this.report });
      }
      unobserve() {}
      disconnect() {}
    },
  );
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({
    font: '',
    measureText: function measureText(measuredText: string) {
      return { width: measuredText.length * characterWidth };
    },
  } as unknown as CanvasRenderingContext2D);
});

afterEach(function restoreLayout() {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('One path', function onePathTests() {
  const path = '/Users/dana/work/drafts/brief.txt';

  // Kind: permanent. A path is printed whole until the width of its space is known, and whole when it fits.
  it.each([undefined, 400])(
    'prints the whole path in a space of %s',
    async function wholePath(lineWidth) {
      const user = userEvent.setup();
      const { container } = renderPaths(path);
      if (lineWidth) layOut(lineWidth);
      expect(container).toHaveTextContent(path);
      expect(container.textContent).not.toContain('…');
      await user.tab();
      expect(document.body).toHaveFocus();
    },
  );

  // Kind: permanent. A path wider than its space is printed in its longest form that fits, and keyboard focus on it shows the whole path.
  it('prints the longest form that fits and shows the whole path on keyboard focus', async function fittedPath() {
    const user = userEvent.setup();
    renderPaths(path);
    layOut(200);
    expect(screen.getByText('…/work/drafts/')).toBeVisible();
    expect(screen.getByText('brief.txt')).toBeVisible();
    expect(screen.queryByText('…/dana/work/drafts/')).toBeNull();
    await user.tab();
    expect(document.body).not.toHaveFocus();
    expect(await screen.findByRole('tooltip')).toHaveTextContent(path);
  });

  // Kind: permanent. When the parent and the name alone are wider than the space, both stay entire.
  it('keeps the entire parent and name in a space narrower than both', function narrowSpace() {
    renderPaths(path);
    layOut(80);
    expect(screen.getByText('…/drafts/')).toBeVisible();
    expect(screen.getByText('brief.txt')).toBeVisible();
  });

  // Kind: permanent. A path that widens again is printed whole again.
  it('prints the whole path again when its space grows', function grownSpace() {
    const { container } = renderPaths(path);
    layOut(200);
    expect(screen.getByText('…/work/drafts/')).toBeVisible();
    layOut(400);
    expect(container.textContent).not.toContain('…');
    expect(container).toHaveTextContent(path);
  });
});

describe('The two paths of a move', function movePathTests() {
  /** Reports whether the first element comes before the second in the document. */
  function precedes(earlier: Element, later: Element) {
    return Boolean(earlier.compareDocumentPosition(later) & Node.DOCUMENT_POSITION_FOLLOWING);
  }

  // Kind: permanent. A move prints its source, then an arrow named for the destination, then its destination.
  it('prints the source before the destination with a named arrow between them', function moveOrder() {
    renderPaths('/Users/dana/drafts/brief.txt', '/Users/dana/sent/report.txt');
    const moveArrow = screen.getByRole('img', { name: appstrings.destination });
    expect(precedes(screen.getByText('brief.txt'), moveArrow)).toBe(true);
    expect(precedes(moveArrow, screen.getByText('report.txt'))).toBe(true);
  });

  // Kind: permanent. Two ends that differ only in a folder above their parents keep that folder when they are shortened, however narrow their space is.
  it.each([330, 200, 80])(
    'keeps the folder that tells the two ends apart in a space of %i',
    function distinctEnds(lineWidth) {
      renderPaths(
        '/Users/dana/archive/2025/reports/drafts/tax.txt',
        '/Users/dana/archive/2026/reports/drafts/tax.txt',
      );
      layOut(lineWidth);
      expect(screen.getByText(/^….*\/2025\/reports\/drafts\/$/)).toBeVisible();
      expect(screen.getByText(/^….*\/2026\/reports\/drafts\/$/)).toBeVisible();
    },
  );

  // Kind: permanent. Two ends in the same folders on different drives are shortened like any other path: the drives tell them apart, so no further folder has to stay.
  it('shortens two ends that differ only in their drive', function sameFoldersOnTwoDrives() {
    renderPaths(
      'C:\\Users\\dana\\2026\\drafts\\brief.txt',
      'D:\\Users\\dana\\2026\\drafts\\brief.txt',
    );
    layOut(230);
    const [sourceName, destinationName] = screen.getAllByText('brief.txt');
    expect(sourceName.previousSibling?.textContent).toMatch(/^C:\\…\\.*drafts\\$/);
    expect(destinationName.previousSibling?.textContent).toMatch(/^D:\\…\\.*drafts\\$/);
  });

  // Kind: permanent. Shortened ends on different drives keep their drives; shortened ends on one drive do not.
  it.each([
    ['D:\\archive\\2026\\drafts\\report.txt', /^C:\\…\\.*drafts\\$/, /^D:\\…\\.*drafts\\$/],
    ['C:\\Users\\dana\\2026\\sent\\report.txt', /^…\\.*drafts\\$/, /^…\\.*sent\\$/],
  ])(
    'shortens a move to %s with the drives that tell its ends apart',
    function driveKept(destination, sourceDirectory, destinationDirectory) {
      renderPaths('C:\\Users\\dana\\2026\\drafts\\brief.txt', destination);
      layOut(230);
      expect(screen.getByText('brief.txt').previousSibling?.textContent).toMatch(sourceDirectory);
      expect(screen.getByText('report.txt').previousSibling?.textContent).toMatch(
        destinationDirectory,
      );
    },
  );
});
