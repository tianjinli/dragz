import dayjs from 'dayjs';
import { describe, expect, it } from 'vitest';
import { resolveSearchDateRangeValue } from './searchDateRange';

describe('resolveSearchDateRangeValue', () => {
  it('derives a controlled range from ISO from/to keys in auto mode', () => {
    const from = dayjs('2026-01-01').startOf('day').toISOString();
    const to = dayjs('2026-01-31').endOf('day').toISOString();

    const value = resolveSearchDateRangeValue({
      isStagedSearch: false,
      filterKey: 'createdAt',
      fromKey: 'createdFrom',
      toKey: 'createdTo',
      filterValues: { createdFrom: from, createdTo: to },
      searchFilterValues: {},
    });

    expect(value).not.toBeNull();
    expect(value![0].format('YYYY-MM-DD')).toBe('2026-01-01');
    expect(value![1].format('YYYY-MM-DD')).toBe('2026-01-31');
  });

  it('returns null after reset clears filter values (auto mode)', () => {
    // Regression: reading filterValues[filterKey] was always undefined in auto
    // mode (only from/to ISO keys are stored), so the RangePicker went
    // uncontrolled and kept showing the old range after reset.
    const value = resolveSearchDateRangeValue({
      isStagedSearch: false,
      filterKey: 'createdAt',
      fromKey: 'createdFrom',
      toKey: 'createdTo',
      filterValues: {},
      searchFilterValues: {},
    });

    expect(value).toBeNull();
  });

  it('uses staged Dayjs values and clears to null when staged state is empty', () => {
    const start = dayjs('2026-02-01');
    const end = dayjs('2026-02-10');

    expect(
      resolveSearchDateRangeValue({
        isStagedSearch: true,
        filterKey: 'createdAt',
        fromKey: 'createdFrom',
        toKey: 'createdTo',
        filterValues: {},
        searchFilterValues: { createdAt: [start, end] },
      }),
    ).toEqual([start, end]);

    expect(
      resolveSearchDateRangeValue({
        isStagedSearch: true,
        filterKey: 'createdAt',
        fromKey: 'createdFrom',
        toKey: 'createdTo',
        filterValues: { createdFrom: '2026-01-01', createdTo: '2026-01-31' },
        searchFilterValues: {},
      }),
    ).toBeNull();
  });
});
