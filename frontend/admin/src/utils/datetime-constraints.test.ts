import dayjs from 'dayjs';
import { describe, expect, it } from 'vitest';
import {
  disabledDateBefore,
  disabledTimeBefore,
  isBeforeMinFromNow,
  minDateTimeFromNow,
} from './datetime-constraints';

describe('minDateTimeFromNow', () => {
  it('keeps an exact minute boundary', () => {
    const now = dayjs('2026-11-28T10:00:00');
    expect(minDateTimeFromNow(5, now).format('YYYY-MM-DD HH:mm:ss')).toBe(
      '2026-11-28 10:05:00',
    );
  });

  it('ceils when seconds would undershoot the offset', () => {
    const now = dayjs('2026-11-28T10:00:30');
    expect(minDateTimeFromNow(5, now).format('YYYY-MM-DD HH:mm:ss')).toBe(
      '2026-11-28 10:06:00',
    );
  });

  it('with no buffer, only times after the current minute are selectable', () => {
    const now = dayjs('2026-11-28T10:00:30');
    expect(minDateTimeFromNow(0, now).format('YYYY-MM-DD HH:mm:ss')).toBe(
      '2026-11-28 10:01:00',
    );
    expect(isBeforeMinFromNow(dayjs('2026-11-28T10:00:00'), 0, now)).toBe(true);
    expect(isBeforeMinFromNow(dayjs('2026-11-28T10:01:00'), 0, now)).toBe(false);
  });
});

describe('disabledDateBefore / disabledTimeBefore', () => {
  const min = dayjs('2026-11-28T10:05:00');

  it('disables calendar days before the minimum day', () => {
    const disabledDate = disabledDateBefore(min);
    expect(disabledDate(dayjs('2026-11-27'))).toBe(true);
    expect(disabledDate(dayjs('2026-11-28'))).toBe(false);
    expect(disabledDate(dayjs('2026-11-29'))).toBe(false);
  });

  it('disables hours and minutes before the minimum on that day', () => {
    const disabledTime = disabledTimeBefore(min);
    const sameDay = disabledTime(dayjs('2026-11-28T12:00:00'));
    expect(sameDay.disabledHours?.()).toEqual([0, 1, 2, 3, 4, 5, 6, 7, 8, 9]);
    expect(sameDay.disabledMinutes?.(10)).toEqual([0, 1, 2, 3, 4]);
    expect(sameDay.disabledMinutes?.(11)).toEqual([]);
    expect(disabledTime(dayjs('2026-11-29T08:00:00'))).toEqual({});
  });
});

describe('isBeforeMinFromNow', () => {
  it('allows empty values and times at or after the minimum', () => {
    const now = dayjs('2026-11-28T10:00:00');
    expect(isBeforeMinFromNow(undefined, 5, now)).toBe(false);
    expect(isBeforeMinFromNow(dayjs('2026-11-28T10:05:00'), 5, now)).toBe(false);
    expect(isBeforeMinFromNow(dayjs('2026-11-28T10:04:00'), 5, now)).toBe(true);
  });
});
