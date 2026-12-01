/** Contains the directory text and final item name for one display form of a path. */
export type PathForm = { directory: string; name: string };

/** Marks the directories omitted from a shortened path. */
const ellipsis = '…';

/** Matches ordinary and extended Windows drive and network share prefixes. */
const windowsRootPattern =
  /^(?:\\\\\?\\UNC\\[^\\/]+[\\/][^\\/]+[\\/]?|\\\\\?\\[A-Za-z]:[\\/]?|\\\\[^\\/?]+[\\/][^\\/]+[\\/]?|[A-Za-z]:[\\/]?)/;

/**
 * Returns the Unix root, Windows drive prefix, or Windows share prefix, including a following
 * separator when present. Returns an empty string for a path without one of these prefixes.
 */
export function findPathRoot(path: string): string {
  const windowsMatch = windowsRootPattern.exec(path);
  if (windowsMatch) return windowsMatch[0];
  return path.startsWith('/') ? '/' : '';
}

/** Sets the minimum number of trailing path components to retain when shortening a path. */
const parentAndName = 2;

/**
 * Returns the starting offsets of path components after the root. A backslash separates
 * components only in a path with a Windows drive or share prefix.
 */
function listNameStarts(path: string): number[] {
  const pathRoot = findPathRoot(path);
  const hasWindowsRoot = pathRoot !== '' && pathRoot !== '/';
  const nameStarts = [pathRoot.length];
  for (let characterIndex = pathRoot.length; characterIndex < path.length - 1; characterIndex++) {
    if (path[characterIndex] === '/' || (hasWindowsRoot && path[characterIndex] === '\\'))
      nameStarts.push(characterIndex + 1);
  }
  return nameStarts;
}

/**
 * Returns the full path followed by successively shorter forms that replace leading
 * directories with an ellipsis. Each abbreviation retains at least the parent and item name,
 * or the requested number of trailing names if larger. The root can optionally be retained.
 */
export function listPathForms(
  path: string,
  keepsRoot = false,
  keptNameCount = parentAndName,
): PathForm[] {
  const nameStarts = listNameStarts(path);
  const itemStart = nameStarts[nameStarts.length - 1];
  const itemName = path.slice(itemStart);
  const pathForms = [{ directory: path.slice(0, itemStart), name: itemName }];
  const keptRoot = keepsRoot ? findPathRoot(path) : '';
  const droppableNameCount = nameStarts.length - Math.max(parentAndName, keptNameCount);
  for (const ancestorStart of nameStarts.slice(1, Math.max(1, droppableNameCount + 1))) {
    const directory = keptRoot + ellipsis + path.slice(ancestorStart - 1, itemStart);
    if (directory.length < pathForms[pathForms.length - 1].directory.length)
      pathForms.push({ directory, name: itemName });
  }
  return pathForms;
}

/**
 * Counts matching trailing path components, comparing their text exactly and excluding the
 * roots.
 */
export function countSharedEndingNames(firstPath: string, secondPath: string): number {
  const firstStarts = listNameStarts(firstPath);
  const secondStarts = listNameStarts(secondPath);
  let firstEnd = firstPath.length;
  let secondEnd = secondPath.length;
  let sharedCount = 0;
  while (sharedCount < firstStarts.length && sharedCount < secondStarts.length) {
    const firstStart = firstStarts[firstStarts.length - 1 - sharedCount];
    const secondStart = secondStarts[secondStarts.length - 1 - sharedCount];
    if (firstPath.slice(firstStart, firstEnd) !== secondPath.slice(secondStart, secondEnd)) break;
    firstEnd = firstStart - 1;
    secondEnd = secondStart - 1;
    sharedCount++;
  }
  return sharedCount;
}

/**
 * Returns the first index whose measured width fits the limit, or the last index when none
 * fits. Widths are ordered from the full path to its shortest form.
 */
export function pickPathForm(formWidths: number[], widthLimit: number): number {
  const fittingFormIndex = formWidths.findIndex(function fitsLimit(formWidth) {
    return formWidth <= widthLimit;
  });
  return fittingFormIndex < 0 ? formWidths.length - 1 : fittingFormIndex;
}

/**
 * Returns source and destination form indexes that fit the line with the specified gap. It
 * starts with both full paths and shortens the wider path first when possible. Returns
 * undefined if even the shortest pair exceeds the available width.
 */
export function pickMoveForms(
  sourceWidths: number[],
  destinationWidths: number[],
  lineWidth: number,
  gapWidth: number,
): { sourceIndex: number; destinationIndex: number } | undefined {
  let sourceIndex = 0;
  let destinationIndex = 0;
  while (sourceWidths[sourceIndex] + destinationWidths[destinationIndex] + gapWidth > lineWidth) {
    const isSourceShortest = sourceIndex === sourceWidths.length - 1;
    const isDestinationShortest = destinationIndex === destinationWidths.length - 1;
    if (isSourceShortest && isDestinationShortest) return undefined;
    if (
      !isSourceShortest &&
      (isDestinationShortest || sourceWidths[sourceIndex] >= destinationWidths[destinationIndex])
    )
      sourceIndex++;
    else destinationIndex++;
  }
  return { sourceIndex, destinationIndex };
}
