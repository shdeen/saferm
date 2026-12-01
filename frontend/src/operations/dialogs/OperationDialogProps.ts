import type { Request } from '../../bridge/operations';

/** Defines the state and callbacks shared by operation request dialogs. */
export type OperationDialogProps = {
  /** Whether an operation is running. */
  busy: boolean;
  /** Indicates whether a failure message temporarily covers the mounted form. */
  hidden: boolean;
  /** Dismisses the dialog. */
  onClose: () => void;
  /** Receives the operation request for submission. */
  onSubmit: (request: Partial<Request>) => void;
};
