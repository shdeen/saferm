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

/** Pixels that the arrow between the two ends of a move takes on a line, with the space around it. */
const arrowSpace = 30;

/** Pixels added to a measured form, so that a rounding difference cannot wrap its line. */
const widthMargin = 2;

/** The form that each path is printed in, and whether the destination is under the source. */
type FormChoice = { sourceIndex: number; destinationIndex: number; isStacked: boolean };

/** The choice that prints both paths whole on one line. */
const wholePaths: FormChoice = { sourceIndex: 0, destinationIndex: 0, isStacked: false };

/**
 * Returns the width in pixels of each form in the fonts of the line: the line's own weight
 * for the directories, and the weight of its `--path-name-weight` property for the name.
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
 * Prints the source path of an action and, for a move, an arrow and the destination path.
 *
 * Each path is printed once, whole when it fits the line. A path that does not fit is
 * printed as an ellipsis and the longest run of its last directories that fits, and never
 * without its entire parent and name, which wrap when they are wider than the line. A
 * shortened path can take keyboard focus, and focus or the pointer shows the whole path;
 * assistive technology reads the whole path in its place.
 *
 * The two ends of a move share one line when a pair of their forms fits it. Otherwise the
 * destination is under the source. Their shortened forms never look the same: they keep
 * the drive or share when the two ends are on different ones. On one drive or share,
 * when the parents and the names of the two ends match, they keep the nearest folder in
 * which the two ends differ, with every name after it. Until the width of the line is
 * known, both paths are printed whole.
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

  useLayoutEffect(function observeLine() {
    const observer = new ResizeObserver(function readWidth(entries) {
      setLineWidth(entries[0].contentRect.width);
    });
    observer.observe(lineElement.current!);
    return function stopObserving() {
      observer.disconnect();
    };
  }, []);

  useEffect(function measureAgainAfterFontLoads() {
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
 * Prints the form of the path at the index, or its shortest form when the index is past
 * the last one. A form that is shorter than the path shows the whole path in a tooltip
 * and holds it for assistive technology.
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
