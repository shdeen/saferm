import { Events } from '@wailsio/runtime';
import {
  OpenDocumentation,
  TakeReview,
  Version,
} from '../../bindings/github.com/shdeen/saferm/cmd/saferm-app/windowservice';

/** What a launch of the application asks the interface to show, generated from Go. */
export type { Activation } from '../../bindings/github.com/shdeen/saferm/cmd/saferm-app/desktop/models';

/**
 * Returns what the most recent launch of the application asked the interface to show: an
 * action to reveal, with the question or the diagnostic that a notification's decision
 * left. Its ID is zero when there is nothing to show. Each activation is returned once.
 */
export const takeReview = TakeReview;
/** Returns the version of the running build. */
export const getVersion = Version;
/** Opens the SafeRM documentation in the default browser. */
export const openDocumentation = OpenDocumentation;
/**
 * Calls the handler each time another launch activates the running application.
 * Returns the function that unsubscribes the handler.
 */
export function onReview(handler: () => void): () => void {
  return Events.On('saferm:review', handler);
}
/**
 * Calls the handler with the text of each failure that the application reports outside
 * of a request, as a menu command that failed does. Returns the function that
 * unsubscribes the handler.
 */
export function onFailure(handler: (failure: string) => void): () => void {
  return Events.On('saferm:failure', function receiveFailure(event) {
    handler(String(event.data));
  });
}
