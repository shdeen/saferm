import { Outcome, type Action, type OperationResponse } from '../bridge/operations';
import { appstrings, formatText } from '../shared/text';

/** What one dialog tells the user about a request: a title, its paragraphs, and the actions of the result. */
export type OutcomeMessage = {
  title: string;
  paragraphs: string[];
  actions: Action[];
};

const outcomeTitles: Record<string, string> = {
  [Outcome.Completed]: appstrings.appName,
  [Outcome.Pending]: appstrings.requestPending,
  [Outcome.Canceled]: appstrings.requestCanceled,
  [Outcome.Failed]: appstrings.requestFailed,
};

/**
 * Returns the message for the response of a request, or undefined when the response
 * leaves nothing to tell. The message holds the error, each problem, the notice, and the
 * number of removed history records, whichever the response has. A response with an
 * error also lists the actions of its result, so that a failure shows what it left
 * recorded. A request that finished or was saved pending without any of these has no
 * message. A question is not a message.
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
