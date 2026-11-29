import appstrings from './appstrings.json';

/** Labels, messages, and help text of the interface. */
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

/** Formats a timestamp in the local date and time format, or returns the unset label. */
export function formatDate(timestamp?: string): string {
  if (!timestamp) return appstrings.unset;
  return new Date(timestamp).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

/** Formats the calendar date of a timestamp in the local format, as in "Nov 28, 2026". */
export function formatDay(timestamp: string): string {
  return new Date(timestamp).toLocaleDateString(undefined, { dateStyle: 'medium' });
}

/** Formats the time of day of a timestamp in the local format, as in "2:45 AM". */
export function formatTime(timestamp: string): string {
  return new Date(timestamp).toLocaleTimeString(undefined, { timeStyle: 'short' });
}
