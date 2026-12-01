import { Fragment } from 'react';
import { listPathForms, type PathForm } from '../shared/paths';

/**
 * Returns the path text with a line-break opportunity after each slash-delimited or
 * backslash-delimited segment.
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

/** Renders the directory and final name of the supplied path form with separate text styles. */
export function PathText({ pathForm }: { pathForm: PathForm }) {
  return (
    <>
      <span className="path-directory">{insertBreaks(pathForm.directory)}</span>
      <span className="path-name">{insertBreaks(pathForm.name)}</span>
    </>
  );
}

/** Displays the full path with line-break opportunities between its names. */
export function WholePath({ path }: { path: string }) {
  return (
    <span className="path-token">
      <PathText pathForm={listPathForms(path)[0]} />
    </span>
  );
}
