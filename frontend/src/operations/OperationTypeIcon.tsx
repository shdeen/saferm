import { Tooltip } from '@mantine/core';
import { FolderInput, Trash2 } from 'lucide-react';
import { appstrings } from '../shared/text';

/** The symbol of each operation type, which the history list, the sidebar, and the forms share. */
export const operationIcons = { delete: Trash2, move: FolderInput };

/** An operation type that has a symbol. */
export type OperationType = keyof typeof operationIcons;

/**
 * Shows the symbol of an operation type, with the type's name as its accessible name and
 * its tooltip. A type without a symbol is shown by its name.
 */
export function OperationTypeIcon({ operationType }: { operationType: string }) {
  const TypeIcon = operationIcons[operationType as OperationType];
  const typeName = appstrings.type[operationType as OperationType] ?? operationType;
  if (!TypeIcon) return <span>{typeName}</span>;
  return (
    <Tooltip label={typeName}>
      <span role="img" aria-label={typeName} className={`type-icon ${operationType}`}>
        <TypeIcon size={18} aria-hidden="true" />
      </span>
    </Tooltip>
  );
}
