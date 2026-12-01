import { Outcome, type Action, type OperationResponse } from '../bridge/operations';
import { appstrings, formatText } from '../shared/text';

/** Contains the title, paragraphs, and actions displayed in an operation message. */
export type OutcomeMessage = {
  title: string;
  paragraphs: string[];
  actions: Action[];
};

/** Maps operation outcomes to titles for the message dialog. */
const outcomeTitles: Record<string, string> = {
  [Outcome.Completed]: appstrings.appName,
  [Outcome.Pending]: appstrings.requestPending,
  [Outcome.Canceled]: appstrings.requestCanceled,
  [Outcome.Failed]: appstrings.requestFailed,
};

/**
 * Builds a message from the response’s error, problems, notice, and count of removed records.
 * Includes returned actions when there is an error. Returns undefined for a confirmation or a
 * response with no message text.
 */
export function describeOutcome(response: OperationResponse): OutcomeMessage | undefined {
  const { result, error, outcome } = response;
  const paragraphs = [error, ...(result.problems ?? []), result.notice ?? ''].filter(Boolean);
  if (result.removed)
    paragraphs.push(formatText(appstrings.removedCount, { count: result.removed.length }));
  if (outcome === Outcome.Confirmation || paragraphs.length === 0) return undefined;
  return {
    title: outcomeTitles[outcome] ?? appstrings.requestFailed,
    paragraphs,
    actions: error ? (result.actions ?? []) : [],
  };
}
