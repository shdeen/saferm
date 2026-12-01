import { Tooltip } from '@mantine/core';
import { FolderInput, Trash2 } from 'lucide-react';
import { appstrings } from '../shared/text';

/** Maps the delete and move operation types to their icons. */
export const operationIcons = { delete: Trash2, move: FolderInput };

/** Identifies an operation with an assigned icon. */
export type OperationType = keyof typeof operationIcons;

/**
 * Renders the operation icon with an accessible name and tooltip, or the type name alone when
 * no icon is available.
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
