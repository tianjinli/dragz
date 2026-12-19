import dayjs, { type Dayjs } from 'dayjs';

function range(start: number, end: number): number[] {
  const values: number[] = [];
  for (let value = start; value < end; value += 1) values.push(value);
  return values;
}

/**
 * Earliest minute-precision datetime that is still at least `minutes` after
 * `now`. Seconds are rounded up so a picker without seconds cannot undershoot.
 */
export function minDateTimeFromNow(minutes: number, now: Dayjs = dayjs()): Dayjs {
  const target = now.add(minutes, 'minute');
  const floored = target.startOf('minute');
  return floored.isBefore(target) ? floored.add(1, 'minute') : floored;
}

export function disabledDateBefore(min: Dayjs) {
  return (current: Dayjs | null) => {
    if (!current) return false;
    return current.endOf('day').isBefore(min);
  };
}

export function disabledTimeBefore(min: Dayjs) {
  return (current: Dayjs | null) => {
    if (!current || !current.isSame(min, 'day')) return {};
    const minHour = min.hour();
    const minMinute = min.minute();
    return {
      disabledHours: () => range(0, minHour),
      disabledMinutes: (hour: number) => {
        if (hour < minHour) return range(0, 60);
        if (hour > minHour) return [];
        return range(0, minMinute);
      },
    };
  };
}

/** True when a selected value is earlier than now + minutes (empty is allowed). */
export function isBeforeMinFromNow(
  value: Dayjs | null | undefined,
  minutes: number,
  now: Dayjs = dayjs(),
): boolean {
  if (value == null || !value.isValid()) return false;
  return value.isBefore(minDateTimeFromNow(minutes, now));
}
