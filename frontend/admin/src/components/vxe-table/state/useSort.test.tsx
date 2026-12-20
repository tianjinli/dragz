import { act, renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { VxeLeafColumn } from '../types';
import { useSort, type SortState } from './useSort';

interface Row { name: string; age: number | null }

const columns = [
  { field: 'name', sortable: true },
  { field: 'age', sortable: true },
  { field: 'note' },
] as Array<VxeLeafColumn<Row>>;

const data: Row[] = [
  { name: '张三', age: 30 },
  { name: '李四', age: null },
  { name: 'Alice', age: 25 },
];

function hook(props: Partial<Parameters<typeof useSort<Row>>[0]> = {}) {
  return renderHook(
    ({ options }) => useSort<Row>(options),
    {
      initialProps: {
        options: { columns, data, resetKey: 'v1', ...props } as Parameters<typeof useSort<Row>>[0],
      },
    },
  );
}

describe('useSort uncontrolled', () => {
  it('cycles asc -> desc -> none on repeated clicks', () => {
    const onSortChange = vi.fn();
    const { result, rerender } = hook({ onSortChange });

    act(() => result.current.cycleSort(columns[0]));
    expect(result.current.sortState).toEqual({ field: 'name', order: 'asc' });

    rerender({ options: { columns, data, resetKey: 'v1', onSortChange } });
    act(() => result.current.cycleSort(columns[0]));
    expect(result.current.sortState).toEqual({ field: 'name', order: 'desc' });

    rerender({ options: { columns, data, resetKey: 'v1', onSortChange } });
    act(() => result.current.cycleSort(columns[0]));
    expect(result.current.sortState).toEqual({ field: 'name', order: null });
  });

  it('emits sort-change with the single-entry sortList', () => {
    const onSortChange = vi.fn();
    const { result } = hook({ onSortChange });

    act(() => result.current.cycleSort(columns[1]));
    expect(onSortChange).toHaveBeenCalledWith({
      field: 'age', order: 'asc', sortList: [{ field: 'age', order: 'asc' }],
    });
  });

  it('emits an empty sortList when the cycle returns to none', () => {
    const onSortChange = vi.fn();
    const { result, rerender } = hook({ onSortChange });

    act(() => result.current.cycleSort(columns[0]));
    rerender({ options: { columns, data, resetKey: 'v1', onSortChange } });
    act(() => result.current.cycleSort(columns[0]));
    rerender({ options: { columns, data, resetKey: 'v1', onSortChange } });
    onSortChange.mockClear();
    act(() => result.current.cycleSort(columns[0]));

    expect(onSortChange).toHaveBeenCalledWith({
      field: 'name', order: null, sortList: [],
    });
  });

  it('ignores clicks on non-sortable columns', () => {
    const onSortChange = vi.fn();
    const { result } = hook({ onSortChange });

    act(() => result.current.cycleSort(columns[2]));

    expect(onSortChange).not.toHaveBeenCalled();
    expect(result.current.sortState).toEqual({ field: '', order: null });
  });

  it('resets the sort on every resetKey change, even from defaultSort', () => {
    const { result, rerender } = hook({ defaultSort: { field: 'age', order: 'desc' } });
    // Quirk: the resetKey effect also fires on mount, so defaultSort never
    // survives the first render — the reset always wins immediately.
    expect(result.current.sortState).toEqual({ field: '', order: null });

    rerender({ options: { columns, data, resetKey: 'v2', defaultSort: { field: 'age', order: 'desc' } } });
    expect(result.current.sortState).toEqual({ field: '', order: null });
  });
});

describe('useSort data ordering', () => {
  it('sorts nulls first ascending with the default sorter', () => {
    const { result } = hook();

    act(() => result.current.cycleSort(columns[1]));

    expect(result.current.sortedData.map((row) => row.age)).toEqual([null, 25, 30]);
  });

  it('reverses the order for desc', () => {
    const { result } = hook();

    act(() => result.current.cycleSort(columns[1]));
    act(() => result.current.cycleSort(columns[1]));

    expect(result.current.sortedData.map((row) => row.age)).toEqual([30, 25, null]);
  });

  it('sorts numerically aware under the zh collation', () => {
    const numeric: Row[] = [
      { name: '第2章', age: 0 },
      { name: '第10章', age: 0 },
      { name: 'Alice', age: 0 },
    ];
    const { result } = hook({ data: numeric });

    act(() => result.current.cycleSort(columns[0]));

    // Node's zh-Hans-CN collation orders CJK before latin; numeric:true still
    // keeps 第2章 before 第10章 instead of the raw string order (第10章 first).
    expect(result.current.sortedData.map((row) => row.name)).toEqual([
      '第2章', '第10章', 'Alice',
    ]);
  });

  it('uses the custom sorter when provided', () => {
    const custom = [
      { field: 'name', sortable: true, sorter: (a: Row, b: Row) => (a.age ?? 0) - (b.age ?? 0) },
    ] as unknown as Array<VxeLeafColumn<Row>>;
    const { result } = hook({ columns: custom });

    act(() => result.current.cycleSort(custom[0]));

    // The custom sorter maps the null age to 0, so it sorts first.
    expect(result.current.sortedData.map((row) => row.age)).toEqual([null, 25, 30]);
  });

  it('returns data untouched when no sort is active or the field is unknown', () => {
    const { result } = hook();
    expect(result.current.sortedData).toBe(data);

    const ghost = [{ field: 'ghost', sortable: true }] as Array<VxeLeafColumn<Row>>;
    const { result: ghostResult } = hook({ columns: ghost });
    act(() => ghostResult.current.cycleSort(ghost[0]));
    // sortState points at a column that does not exist in the local list used
    // for lookup? It does (the ghost column), so sort with missing values:
    expect(ghostResult.current.sortedData.map((row) => row.name)).toEqual([
      '张三', '李四', 'Alice',
    ]);
  });
});

describe('useSort controlled', () => {
  it('never mutates a controlled sort and still emits events', () => {
    const onSortChange = vi.fn();
    const controlled: SortState = { field: 'age', order: 'asc' };
    const { result, rerender } = hook({ sort: controlled, onSortChange });

    act(() => result.current.cycleSort(columns[0]));

    expect(controlled).toEqual({ field: 'age', order: 'asc' });
    expect(result.current.sortState).toBe(controlled);
    expect(onSortChange).toHaveBeenCalledWith({
      field: 'name', order: 'asc', sortList: [{ field: 'name', order: 'asc' }],
    });

    // The controlled order drives the data ordering.
    expect(result.current.sortedData.map((row) => row.age)).toEqual([null, 25, 30]);

    rerender({ options: { columns, data, resetKey: 'v1', sort: controlled, onSortChange } });
  });
});
