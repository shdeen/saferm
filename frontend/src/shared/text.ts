import appstrings from './appstrings.json';

/** Supplies labels, messages, and help text for the desktop interface. */
export { appstrings };

/** Replaces each `{name}` placeholder that has a supplied value and leaves the others intact. */
export function formatText(
  template: string,
  replacements: Record<string, string | number>,
): string {
  return template.replace(
    /\{(\w+)\}/g,
    function replaceToken(token: string, placeholderName: string) {
      return String(replacements[placeholderName] ?? token);
    },
  );
}

/** Formats a timestamp in local time, or returns the unset label for an empty timestamp. */
export function formatDate(timestamp?: string): string {
  if (!timestamp) return appstrings.unset;
  return new Date(timestamp).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

/** Returns the calendar date of the timestamp in the local time zone and locale. */
export function formatDay(timestamp: string): string {
  return new Date(timestamp).toLocaleDateString(undefined, { dateStyle: 'medium' });
}

/** Returns the time of the timestamp in the local time zone and locale. */
export function formatTime(timestamp: string): string {
  return new Date(timestamp).toLocaleTimeString(undefined, { timeStyle: 'short' });
}
