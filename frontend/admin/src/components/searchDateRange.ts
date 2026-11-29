import dayjs, { type Dayjs } from "dayjs";

export type SearchDateRangeValue = [Dayjs, Dayjs] | null;

function asDayjs(value: unknown): Dayjs | undefined {
  if (value == null || value === "") return undefined;
  if (dayjs.isDayjs(value)) return value;
  const parsed = dayjs(value as string | number | Date);
  return parsed.isValid() ? parsed : undefined;
}

/**
 * Controlled value for list-search RangePickers.
 * Staged search keeps Dayjs on `filterKey`. Immediate/auto mode only stores ISO
 * `fromKey`/`toKey` for the API — derive Dayjs from those so the picker stays
 * controlled and reset can clear it with `null` (undefined would leave an
 * uncontrolled leftover display).
 */
export function resolveSearchDateRangeValue(options: {
  isStagedSearch: boolean;
  filterKey: string;
  fromKey: string;
  toKey: string;
  filterValues: Record<string, unknown>;
  searchFilterValues: Record<string, unknown>;
}): SearchDateRangeValue {
  const {
    isStagedSearch,
    filterKey,
    fromKey,
    toKey,
    filterValues,
    searchFilterValues,
  } = options;
  if (isStagedSearch) {
    const staged = searchFilterValues[filterKey] as
      | [Dayjs | null, Dayjs | null]
      | null
      | undefined;
    if (staged?.[0] && staged?.[1]) return [staged[0], staged[1]];
    return null;
  }
  const from = asDayjs(filterValues[fromKey]);
  const to = asDayjs(filterValues[toKey]);
  if (from && to) return [from, to];
  return null;
}
