/**
 * Draws the symbol of the Operations list: entries along a line of time, the newest at the
 * top. It is drawn on the 24-unit grid of the icon set with that set's stroke, so that it
 * sits level with the other sidebar symbols.
 */
export function OperationListSymbol({ size }: { size: number }) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M5 5v14" strokeWidth={1.5} />
      <circle cx={5} cy={5} r={2.2} fill="currentColor" stroke="none" />
      <circle cx={5} cy={12} r={2.2} fill="currentColor" stroke="none" />
      <circle cx={5} cy={19} r={2.2} fill="currentColor" stroke="none" />
      <path d="M11 5h10" />
      <path d="M11 12h6" />
      <path d="M11 19h10" />
    </svg>
  );
}
