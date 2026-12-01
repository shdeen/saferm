import { Events } from '@wailsio/runtime';
import {
  OpenDocumentation,
  TakeReview,
  Version,
} from '../../bindings/github.com/shdeen/saferm/cmd/saferm-app/windowservice';

/** Identifies the action, question, or failure that a desktop launch asks the window to show. */
export type { Activation } from '../../bindings/github.com/shdeen/saferm/cmd/saferm-app/desktop/models';

/**
 * Takes the latest desktop activation and clears it. An ID of zero means no action was
 * requested.
 */
export const takeReview = TakeReview;
/** Returns the running build’s version or the unset label when the version is unavailable. */
export const getVersion = Version;
/** Opens the SafeRM documentation in the default browser. */
export const openDocumentation = OpenDocumentation;
/**
 * Subscribes the handler to desktop review events and returns a function that removes the
 * subscription.
 */
export function onReview(handler: () => void): () => void {
  return Events.On('saferm:review', handler);
}
/**
 * Subscribes the handler to failure messages from the desktop and returns a function that
 * removes the subscription.
 */
export function onFailure(handler: (failure: string) => void): () => void {
  return Events.On('saferm:failure', function receiveFailure(event) {
    handler(String(event.data));
  });
}
