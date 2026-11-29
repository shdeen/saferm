import { Fragment } from 'react';
import { listPathForms, type PathForm } from '../shared/paths';

/**
 * Returns the text with a line-break opportunity after each path separator, so that a
 * long path wraps between its names before it wraps inside one.
 */
function insertBreaks(pathText: string) {
  const pathPieces = pathText.match(/[^\\/]*[\\/]?/g) ?? [];
  return pathPieces.filter(Boolean).map(function breakAfter(pathPiece, pieceIndex) {
    return (
      <Fragment key={pieceIndex}>
        {pathPiece}
        <wbr />
      </Fragment>
    );
  });
}

/** Prints one form of a path: its directories in a quieter color, then its name in a heavier weight. */
export function PathText({ pathForm }: { pathForm: PathForm }) {
  return (
    <>
      <span className="path-directory">{insertBreaks(pathForm.directory)}</span>
      <span className="path-name">{insertBreaks(pathForm.name)}</span>
    </>
  );
}

/** Prints a whole path as one unit that wraps between its names. */
export function WholePath({ path }: { path: string }) {
  return (
    <span className="path-token">
      <PathText pathForm={listPathForms(path)[0]} />
    </span>
  );
}
