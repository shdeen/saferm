/** One way to print a path: the text of its directories, and the name of the file or folder. */
export type PathForm = { directory: string; name: string };

/** The character that stands for the directories that a shortened path leaves out. */
const ellipsis = '…';

/**
 * Matches the root of a Windows path: an extended-length share (`\\?\UNC\server\share\`),
 * an extended-length drive (`\\?\C:\`), a share (`\\server\share\`), or a drive (`C:\`).
 * After the leading backslashes, either slash separates.
 */
const windowsRootPattern =
  /^(?:\\\\\?\\UNC\\[^\\/]+[\\/][^\\/]+[\\/]?|\\\\\?\\[A-Za-z]:[\\/]?|\\\\[^\\/?]+[\\/][^\\/]+[\\/]?|[A-Za-z]:[\\/]?)/;

/**
 * Returns the root that the path starts with: `/` for a Unix path, or the drive or the
 * share of a Windows path with its separator. Returns an empty string for a relative path.
 */
export function findPathRoot(path: string): string {
  const windowsMatch = windowsRootPattern.exec(path);
  if (windowsMatch) return windowsMatch[0];
  return path.startsWith('/') ? '/' : '';
}

/** The fewest of its last names that a shorter form of a path keeps: the parent and the name. */
const parentAndName = 2;

/**
 * Returns the position in the path at which each of its names starts, after the root.
 * Only a forward slash separates the names of a Unix path. A backslash and a forward
 * slash both separate the names of a Windows path.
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
 * Returns the ways to print the path, from the whole path to the shortest form.
 *
 * The first form is the whole path. Each later form replaces one more leading directory
 * with an ellipsis, and the last form holds the ellipsis and the last names that every
 * form keeps: the kept name count of them, and never fewer than the parent and the name.
 * A form that would be no shorter than the one before it is left out, so a path in a
 * root, or in a folder directly under a root, has one form.
 *
 * A shorter form drops the root as well, unless `keepsRoot` is true: then the root stays
 * and the ellipsis follows it, as in `C:\…\drafts\`.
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
 * Returns how many names the two paths share at their ends, counted back from the last
 * name to the first pair of names that differ. The separators and the roots of the two
 * paths do not count.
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
 * Returns the index of the form to print for one path: the first of the form widths that
 * is no wider than the width limit. The form widths run from the whole path to the
 * shortest form. When every form is wider than the limit, the index is that of the
 * shortest form.
 */
export function pickPathForm(formWidths: number[], widthLimit: number): number {
  const fittingFormIndex = formWidths.findIndex(function fitsLimit(formWidth) {
    return formWidth <= widthLimit;
  });
  return fittingFormIndex < 0 ? formWidths.length - 1 : fittingFormIndex;
}

/**
 * Returns the indexes of the forms to print for the two ends of a move on one line of the
 * given width, with a gap of the given width between them. It starts from the two whole
 * paths and shortens the wider end by one form at a time until the line fits. It returns
 * undefined when the two shortest forms do not fit the line together.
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
