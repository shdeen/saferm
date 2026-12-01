import { Tooltip, VisuallyHidden } from '@mantine/core';
import { ArrowRight } from 'lucide-react';
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import {
  countSharedEndingNames,
  findPathRoot,
  listPathForms,
  pickMoveForms,
  pickPathForm,
  type PathForm,
} from '../shared/paths';
import { appstrings } from '../shared/text';
import { PathText } from './PathText';

/** Reserves space in pixels for a move’s arrow and its surrounding gap. */
const arrowSpace = 30;

/** Adds a rounding allowance in pixels to each measured path width. */
const widthMargin = 2;

/**
 * Identifies the selected source and destination forms and whether they appear on separate
 * lines.
 */
type FormChoice = { sourceIndex: number; destinationIndex: number; isStacked: boolean };

/** Selects the full paths on one line before the available width is known. */
const wholePaths: FormChoice = { sourceIndex: 0, destinationIndex: 0, isStacked: false };

/**
 * Returns the widths of the path forms in pixels, including the rounding allowance. It sets
 * the supplied canvas context’s font to the element’s directory and item fonts while
 * measuring.
 */
function measureForms(
  canvasContext: CanvasRenderingContext2D,
  lineElement: HTMLElement,
  pathForms: PathForm[],
) {
  const lineStyle = getComputedStyle(lineElement);
  const sizeAndFamily = `${lineStyle.fontSize} ${lineStyle.fontFamily}`;
  const nameWeight =
    lineStyle.getPropertyValue('--path-name-weight').trim() || lineStyle.fontWeight;
  return pathForms.map(function measureForm(pathForm) {
    canvasContext.font = `${lineStyle.fontWeight} ${sizeAndFamily}`;
    const directoryWidth = canvasContext.measureText(pathForm.directory).width;
    canvasContext.font = `${nameWeight} ${sizeAndFamily}`;
    return directoryWidth + canvasContext.measureText(pathForm.name).width + widthMargin;
  });
}

/**
 * Displays the source and optional destination within the available width. When shortening a
 * move’s paths, it retains different roots or the first differing directory above a shared
 * suffix. Shortened paths show their full text on focus or hover.
 */
export function OperationPaths({ source, destination }: { source: string; destination?: string }) {
  const lineElement = useRef<HTMLDivElement>(null);
  const canvasContext = useRef<CanvasRenderingContext2D | null>(null);
  const [lineWidth, setLineWidth] = useState(0);
  const [fontLoads, setFontLoads] = useState(0);
  const [formChoice, setFormChoice] = useState(wholePaths);
  const keepsRoot =
    destination !== undefined &&
    findPathRoot(source).toLowerCase() !== findPathRoot(destination).toLowerCase();
  // On one drive or share, one name more than the two ends share at their ends is the first
  // name that tells them apart. On different ones, the kept roots tell them apart.
  const keptNameCount =
    destination === undefined || keepsRoot
      ? undefined
      : countSharedEndingNames(source, destination) + 1;
  const sourceForms = useMemo(
    function listSourceForms() {
      return listPathForms(source, keepsRoot, keptNameCount);
    },
    [source, keepsRoot, keptNameCount],
  );
  const destinationForms = useMemo(
    function listDestinationForms() {
      return destination === undefined
        ? undefined
        : listPathForms(destination, keepsRoot, keptNameCount);
    },
    [destination, keepsRoot, keptNameCount],
  );

  /**
   * Observes the space available for path text and returns a function that disconnects the
   * observer.
   */
  useLayoutEffect(function observeLine() {
    const observer = new ResizeObserver(function readWidth(entries) {
      setLineWidth(entries[0].contentRect.width);
    });
    observer.observe(lineElement.current!);
    return function stopObserving() {
      observer.disconnect();
    };
  }, []);

  /** Subscribes to completed font loads and returns a function that removes the listener. */
  useEffect(function measureAgainAfterFontLoads() {
    /** Records a completed font load so the displayed paths can be measured again. */
    function countFontLoad() {
      setFontLoads(function nextCount(previousCount) {
        return previousCount + 1;
      });
    }
    document.fonts?.addEventListener('loadingdone', countFontLoad);
    return function stopCounting() {
      document.fonts?.removeEventListener('loadingdone', countFontLoad);
    };
  }, []);

  useLayoutEffect(
    /**
     * Selects path abbreviations for the current width and fonts and stacks move paths when
     * they cannot share a line.
     */
    function chooseForms() {
      if (lineWidth > 0)
        canvasContext.current ??= document.createElement('canvas').getContext('2d');
      const measuringContext = canvasContext.current;
      if (lineWidth <= 0 || !measuringContext) {
        setFormChoice(wholePaths);
        return;
      }
      const sourceWidths = measureForms(measuringContext, lineElement.current!, sourceForms);
      if (!destinationForms) {
        setFormChoice({ ...wholePaths, sourceIndex: pickPathForm(sourceWidths, lineWidth) });
        return;
      }
      const destinationWidths = measureForms(
        measuringContext,
        lineElement.current!,
        destinationForms,
      );
      const sharedLineForms = pickMoveForms(sourceWidths, destinationWidths, lineWidth, arrowSpace);
      setFormChoice(
        sharedLineForms
          ? { ...sharedLineForms, isStacked: false }
          : {
              sourceIndex: pickPathForm(sourceWidths, lineWidth),
              destinationIndex: pickPathForm(destinationWidths, lineWidth - arrowSpace),
              isStacked: true,
            },
      );
    },
    // A font that finishes loading changes the widths, so its count starts a new measurement.
    [lineWidth, fontLoads, sourceForms, destinationForms],
  );

  return (
    <div
      ref={lineElement}
      className={formChoice.isStacked ? 'operation-paths stacked-paths' : 'operation-paths'}
    >
      <FittedPath path={source} pathForms={sourceForms} formIndex={formChoice.sourceIndex} />
      {destination !== undefined && destinationForms && (
        <span className="destination-path">
          <span
            role="img"
            aria-label={appstrings.destination}
            className="path-arrow"
            style={{ width: arrowSpace }}
          >
            <ArrowRight size={14} aria-hidden="true" />
          </span>
          <FittedPath
            path={destination}
            pathForms={destinationForms}
            formIndex={formChoice.destinationIndex}
          />
        </span>
      )}
    </div>
  );
}

/**
 * Renders the requested path form, using the shortest one for an index beyond the list. A
 * shortened form exposes the full path to assistive technology and in a tooltip.
 */
function FittedPath({
  path,
  pathForms,
  formIndex,
}: {
  path: string;
  pathForms: PathForm[];
  formIndex: number;
}) {
  const shownForm = pathForms[Math.min(formIndex, pathForms.length - 1)];
  if (shownForm.directory + shownForm.name === path)
    return (
      <span className="path-text">
        <PathText pathForm={shownForm} />
      </span>
    );
  return (
    <Tooltip
      label={path}
      multiline
      position="bottom-start"
      classNames={{ tooltip: 'path-tooltip' }}
    >
      <span className="path-text shortened-path" tabIndex={0}>
        <span aria-hidden="true">
          <PathText pathForm={shownForm} />
        </span>
        <VisuallyHidden>{path}</VisuallyHidden>
      </span>
    </Tooltip>
  );
}
