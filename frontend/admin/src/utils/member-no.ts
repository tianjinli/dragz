import { EMPTY_CELL } from "./display";

/**
 * Display the 12-digit member number. Once the backend introduces a dedicated
 * `memberNo` column, pass it first; until then zero-pad the global member id so
 * every member-related list shows a stable 12-digit number.
 */
export function memberNoOf(memberNo: unknown, id?: unknown): string {
  const candidate = String(memberNo ?? "").trim();
  if (/^\d{12}$/.test(candidate)) return candidate;
  const rawId = String(id ?? candidate).trim();
  if (/^\d+$/.test(rawId)) return rawId.padStart(12, "0");
  return rawId || EMPTY_CELL;
}
