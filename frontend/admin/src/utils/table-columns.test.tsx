import { render } from '@testing-library/react';
import type { ReactNode } from 'react';
import { describe, expect, it } from 'vitest';
import {
  LIST_ROW_DISABLED_CLASS,
  disabledRowCheckboxProps,
  getColumnKey,
  isActionsColumn,
  isDisabledRow,
  listRowClassName,
  normalizeListColumns,
  toAntdColumnFixed,
  withStableColumnKeys,
} from './table-columns';

function cellText(node: unknown): string {
  if (typeof node === 'string' || typeof node === 'number') return String(node);
  const { container } = render(<>{node as ReactNode}</>);
  return container.textContent ?? '';
}

describe('isActionsColumn', () => {
  it('matches key actions or title 操作 without dataIndex', () => {
    expect(isActionsColumn({ key: 'actions', title: '操作' })).toBe(true);
    expect(isActionsColumn({ title: '操作', render: () => null })).toBe(true);
  });

  it('ignores data columns that happen to be titled 操作', () => {
    expect(isActionsColumn({ title: '操作', dataIndex: 'action' })).toBe(false);
  });
});

function headerText(node: unknown): string {
  if (typeof node === 'string' || typeof node === 'number') return String(node);
  const { container } = render(<>{node as ReactNode}</>);
  return container.querySelector('.table-panel-ellipsis-tip')?.textContent
    ?? container.textContent
    ?? '';
}

describe('normalizeListColumns', () => {
  it('pins the actions column to the end with a default width', () => {
    const columns = normalizeListColumns([
      { title: '名称', dataIndex: 'name' },
      { title: '操作', render: () => null },
    ]);
    expect(columns[1]).toMatchObject({ fixed: 'end', width: 140, align: 'center' });
    expect(headerText(columns[1].title)).toBe('操作');
  });

  it('preserves an existing fixed/width on actions and maps right to end', () => {
    const columns = normalizeListColumns([
      { title: '操作', key: 'actions', fixed: 'right', width: 220, render: () => null },
    ]);
    expect(columns[0]).toMatchObject({ fixed: 'end', width: 220 });
  });

  it('does not pin analytics-style 操作 data columns', () => {
    const columns = normalizeListColumns([
      { title: '用户', dataIndex: 'user' },
      { title: '操作', dataIndex: 'action' },
    ]);
    expect(columns[1]).not.toHaveProperty('fixed');
  });

  it('assigns stable keys from dataIndex', () => {
    const columns = normalizeListColumns([{ title: '名称', dataIndex: 'name' }]);
    expect(columns[0]).toMatchObject({ key: 'name' });
  });

  it('centers data cells and uses truncated-only tips (no native title)', () => {
    const columns = normalizeListColumns([{ title: '名称', dataIndex: 'name' }]);
    expect(columns[0]).toMatchObject({
      align: 'center',
      ellipsis: { showTitle: false },
    });
    const { container } = render(<>{columns[0].render?.('Acme', {}, 0)}</>);
    expect(container.querySelector('.table-panel-ellipsis-tip')).toHaveTextContent('Acme');
  });

  it('wraps string headers with the same truncated-only tip as cells', () => {
    const columns = normalizeListColumns([{ title: '部门名称', dataIndex: 'name' }]);
    const { container } = render(<>{columns[0].title as ReactNode}</>);
    expect(container.querySelector('.table-panel-ellipsis-tip')).toHaveTextContent('部门名称');
  });

  it('defaults ellipsis.showTitle false for text and width-constrained rendered columns', () => {
    const columns = normalizeListColumns([
      { title: '名称', dataIndex: 'name' },
      { title: '编码', dataIndex: 'code', width: 60, render: () => null },
      { title: '操作', key: 'actions', render: () => null },
    ]);
    expect(columns[0]).toMatchObject({
      align: 'center',
      ellipsis: { showTitle: false },
    });
    expect(columns[1]).toMatchObject({
      align: 'center',
      width: 60,
      ellipsis: { showTitle: false },
    });
    expect(columns[2]).toMatchObject({
      align: 'center',
      ellipsis: false,
      fixed: 'end',
    });
  });

  it('does not ellipsize status columns that already have a render (Switch/Tag)', () => {
    const columns = normalizeListColumns([
      { title: '状态', dataIndex: 'enabled', width: 80, render: () => null },
    ]);
    expect(columns[0]).toMatchObject({ align: 'center', width: 80 });
    expect(columns[0].ellipsis).toBeUndefined();
  });

  it('preserves explicit alignment and ellipsis overrides', () => {
    const columns = normalizeListColumns([
      { title: '名称', dataIndex: 'name', align: 'left', ellipsis: false },
    ]);
    expect(columns[0]).toMatchObject({ align: 'left', ellipsis: false });
  });

  it('lets width-constrained controls opt out of ellipsis', () => {
    const columns = normalizeListColumns([
      { title: '状态', dataIndex: 'enabled', width: 60, ellipsis: false, render: () => null },
    ]);
    expect(columns[0]).toMatchObject({ width: 60, ellipsis: false });
  });

  it('formats timestamp columns as yyyy-MM-dd HH:mm:ss', () => {
    const columns = normalizeListColumns([{ title: '时间', dataIndex: 'createdAt' }]);
    const render = columns[0].render as (value: unknown) => unknown;
    expect(cellText(render('2026-09-01T10:00:00+08:00'))).toMatch(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/);
    expect(cellText(render(null))).toBe('—');
  });

  it('shows an em dash for empty non-timestamp cells', () => {
    const columns = normalizeListColumns([{ title: '名称', dataIndex: 'name' }]);
    const render = columns[0].render as (value: unknown) => unknown;
    expect(cellText(render(null))).toBe('—');
    expect(cellText(render(''))).toBe('—');
    expect(cellText(render('Acme'))).toBe('Acme');
  });

  it('keeps an explicit render on timestamp columns', () => {
    const render = () => 'custom';
    const columns = normalizeListColumns([{ title: '时间', dataIndex: 'createdAt', render }]);
    const normalized = columns[0].render as (value: unknown) => unknown;
    expect(cellText(normalized('2026-09-01T10:00:00+08:00'))).toBe('custom');
  });

  it('shows an em dash when a custom render yields nothing', () => {
    const columns = normalizeListColumns([
      { title: '部门', dataIndex: 'departmentName', render: (_: unknown, row: Record<string, unknown>) => row.departmentName || null },
      { title: '编码', dataIndex: 'code', render: (value: unknown) => String(value ?? '') },
      { title: '备注', dataIndex: 'remark', render: (value: unknown) => value },
    ]);
    const department = columns[0].render as (value: unknown, row: unknown) => unknown;
    const code = columns[1].render as (value: unknown) => unknown;
    const remark = columns[2].render as (value: unknown) => unknown;
    expect(cellText(department(undefined, { departmentName: '' }))).toBe('—');
    expect(cellText(code(''))).toBe('—');
    expect(cellText(remark(null))).toBe('—');
  });

  it('wraps plain-text custom renders with the truncated-only tip', () => {
    const columns = normalizeListColumns([
      { title: '状态', dataIndex: 'state', render: (value: unknown) => `[${String(value)}]` },
    ]);
    const cellRender = columns[0].render as (value: unknown) => unknown;
    const { container } = render(<>{cellRender('on')}</>);
    expect(container.querySelector('.table-panel-ellipsis-tip')).toHaveTextContent('[on]');
  });
});

describe('getColumnKey / withStableColumnKeys', () => {
  it('prefers key, then dataIndex, then title', () => {
    expect(getColumnKey({ key: 'k', dataIndex: 'd', title: 't' })).toBe('k');
    expect(getColumnKey({ dataIndex: 'd', title: 't' })).toBe('d');
    expect(getColumnKey({ title: '标题' })).toBe('标题');
  });

  it('fills missing keys', () => {
    const columns = withStableColumnKeys([{ title: 'A', dataIndex: 'a' }, { title: 'B' }]);
    expect(columns.map((col) => col.key)).toEqual(['a', 'B']);
  });
});

describe('toAntdColumnFixed', () => {
  it('maps left/right aliases onto start/end', () => {
    expect(toAntdColumnFixed('left')).toBe('start');
    expect(toAntdColumnFixed('right')).toBe('end');
    expect(toAntdColumnFixed(true)).toBe('start');
  });
});

describe('disabled rows', () => {
  it('treats only enabled === false as disabled', () => {
    expect(isDisabledRow({ enabled: false })).toBe(true);
    expect(isDisabledRow({ enabled: true })).toBe(false);
    // Legacy rows predate the flag; missing must not grey them out.
    expect(isDisabledRow({ id: 1 })).toBe(false);
    expect(isDisabledRow({ enabled: null })).toBe(false);
    expect(isDisabledRow(null)).toBe(false);
    expect(isDisabledRow('row')).toBe(false);
  });

  it('adds the row class only for disabled rows', () => {
    expect(listRowClassName({ enabled: false })).toBe(LIST_ROW_DISABLED_CLASS);
    expect(listRowClassName({ enabled: true })).toBeUndefined();
  });

  it('blocks the checkbox and keeps the reason in the title', () => {
    expect(disabledRowCheckboxProps({ enabled: true }, '已停用')).toBeUndefined();
    expect(disabledRowCheckboxProps({ enabled: false }, '已停用，不可批量操作')).toEqual({
      disabled: true,
      // `disabled` alone still lets a shift-range click toggle the cell.
      style: { pointerEvents: 'none' },
      title: '已停用，不可批量操作',
    });
  });
});
