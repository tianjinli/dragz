/** Placeholder for missing list/detail values. */
export const EMPTY_CELL = "—";

/** Render null, undefined, or blank strings as `—`; otherwise stringify. */
export function displayText(value: unknown): string {
  if (value == null) return EMPTY_CELL;
  const text = String(value);
  return text === "" ? EMPTY_CELL : text;
}
