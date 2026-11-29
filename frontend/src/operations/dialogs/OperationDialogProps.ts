import type { Request } from '../../bridge/operations';

/** Props shared by the dialogs that submit an operation request. */
export type OperationDialogProps = {
  /** Whether an operation is running. */
  busy: boolean;
  /**
   * Whether the dialog is out of view while a reported failure is shown. A hidden dialog
   * keeps what was entered in it.
   */
  hidden: boolean;
  onClose: () => void;
  /** Hands over the request. The dialog's owner closes the dialog and shows what follows. */
  onSubmit: (request: Partial<Request>) => void;
};
