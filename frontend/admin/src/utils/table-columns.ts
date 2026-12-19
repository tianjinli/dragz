import { createElement, type ReactNode } from 'react';
import type { TableColumnGroupType, TableColumnType, TableColumnsType } from 'antd';
import { TableEllipsisTip } from '@/components/TableEllipsisTip';
import i18n from '@/i18n';
import { displayText, EMPTY_CELL } from '@/utils/display';
import { formatDateTime, isDateTimeField } from '@/utils/format-time';

function ellipsisTextCell(text: string): ReactNode {
  return createElement(TableEllipsisTip, { title: text }, text);
}

/** Same truncated-only tip as cells, for string/number column headers. */
function ellipsisHeaderTitle<T>(
  title: TableColumnType<T>['title'],
): TableColumnType<T>['title'] {
  if (typeof title !== 'string' && typeof title !== 'number') return title;
  const text = String(title);
  return createElement(TableEllipsisTip, { title: text }, text);
}

type AnyColumn<T> = TableColumnGroupType<T> | TableColumnType<T>;

export const MIN_LIST_COLUMN_WIDTH = 128;

/** Map antd Table `column.fixed` aliases (`left`/`right`) onto v6 `start`/`end`. */
export function toAntdColumnFixed(fixed: TableColumnType<unknown>['fixed']): 'end' | 'start' | undefined {
  if (fixed === true || fixed === 'left' || fixed === 'start') return 'start';
  if (fixed === 'right' || fixed === 'end') return 'end';
  return undefined;
}

/** True for the row-actions column (not a data field titled 操作). */
export function isActionsColumn<T>(column: TableColumnType<T>): boolean {
  if (column.key === 'actions') return true;
  // Title match is only a fallback for keyless columns (a few inline tables
  // declare 操作 without a key); keyed columns are identified structurally.
  return (
    column.key == null &&
    column.title === i18n.t('common.actions') &&
    (column.dataIndex == null || column.dataIndex === '')
  );
}

function isGroupColumn<T>(column: AnyColumn<T>): column is TableColumnGroupType<T> {
  return 'children' in column && Array.isArray(column.children);
}

/** True when a cell render produced nothing worth showing. */
function isBlankRender(output: unknown): boolean {
  return output == null || output === '';
}

/**
 * Wrap a custom render so an empty result still shows the em dash.
 *
 * Lists must never render a hole: a column with its own render (a name with an
 * icon, `row.departmentName || null`, a conditional tag) otherwise leaves the
 * cell blank when the value is missing, which reads as a loading glitch.
 */
function withEmptyFallback<T>(
  render: NonNullable<TableColumnType<T>['render']>,
): NonNullable<TableColumnType<T>['render']> {
  return ((value: unknown, record: T, index: number) => {
    const output = render(value, record, index);
    return isBlankRender(output) ? EMPTY_CELL : output;
  }) as NonNullable<TableColumnType<T>['render']>;
}

/** Stable key for column order / width / drag identity. */
export function getColumnKey<T>(column: AnyColumn<T>, index = 0): string {
  if (column.key != null && column.key !== '') return String(column.key);
  if (!isGroupColumn(column)) {
    const dataIndex = column.dataIndex;
    if (dataIndex != null && dataIndex !== '') {
      return Array.isArray(dataIndex) ? dataIndex.map(String).join('.') : String(dataIndex);
    }
  }
  if (typeof column.title === 'string' || typeof column.title === 'number') return String(column.title);
  return `col-${index}`;
}

/** Ensure every column has a stable `key` (and recurse into groups). */
export function withStableColumnKeys<T>(columns: TableColumnsType<T>): TableColumnsType<T> {
  return columns.map((col, index) => {
    if (!col || typeof col !== 'object') return col;
    if (isGroupColumn(col)) {
      const group = col as TableColumnGroupType<T>;
      return {
        ...group,
        key: group.key ?? getColumnKey(group, index),
        children: withStableColumnKeys(group.children) as TableColumnGroupType<T>['children'],
      };
    }
    const column = col as TableColumnType<T>;
    return { ...column, key: column.key ?? getColumnKey(column, index) };
  });
}

/**
 * Normalize list-table columns: center headers and cells, including actions,
 * ellipsis+tooltip for text fields, and pin the 操作 column to `fixed: 'end'`.
 * Pair with `scroll.x` + `sticky` on Table (antd sticky / fixed-columns demo).
 *
 * An explicit column width is an explicit overflow boundary, so it also
 * enables ellipsis for rendered columns. Callers can opt out with
 * `ellipsis: false` for controls that must remain fully visible.
 */
export function normalizeListColumns<T>(columns: TableColumnsType<T>): TableColumnsType<T> {
  return withStableColumnKeys(
    columns.map((col, index) => {
      if (!col || typeof col !== 'object') return col;
      if (isGroupColumn(col)) {
        const group = col as TableColumnGroupType<T>;
        return { ...group, children: normalizeListColumns(group.children) as TableColumnGroupType<T>['children'] };
      }
      const column = { ...(col as TableColumnType<T>) };
      // Detect actions before key/title mutation (title match needs a string title).
      const actions = isActionsColumn(column);
      // Resolve key while title is still a string; header tip wrap follows below.
      column.key = column.key ?? (actions ? 'actions' : getColumnKey(column, index));
      if (actions) {
        column.fixed = toAntdColumnFixed(column.fixed) ?? 'end';
        column.width = column.width ?? 140;
        column.align = column.align ?? 'center';
        column.ellipsis = column.ellipsis ?? false;
        // Attach stable classes so CSS can force-center header + cells
        // even if a caller overrides `align` elsewhere.
        const prevOnHeaderCell = column.onHeaderCell;
        const prevOnCell = column.onCell;
        column.onHeaderCell = ((cell: unknown) => {
          const extra =
            typeof prevOnHeaderCell === 'function'
              ? (prevOnHeaderCell(cell as never) as Record<string, unknown> | undefined)
              : undefined;
          const prevClass = extra?.className as string | undefined;
          return {
            ...extra,
            className: prevClass
              ? `${prevClass} list-table-actions-header`
              : 'list-table-actions-header',
          };
        }) as TableColumnType<T>['onHeaderCell'];
        column.onCell = ((record: unknown, index?: number) => {
          const extra =
            typeof prevOnCell === 'function'
              ? (prevOnCell(record as never, index as never) as Record<string, unknown> | undefined)
              : undefined;
          const prevClass = extra?.className as string | undefined;
          return {
            ...extra,
            className: prevClass ? `${prevClass} list-table-actions-cell` : 'list-table-actions-cell',
          };
        }) as TableColumnType<T>['onCell'];
      } else {
        column.align = column.align ?? 'center';
        const mappedFixed = toAntdColumnFixed(column.fixed);
        if (mappedFixed) column.fixed = mappedFixed;
        const dataKey = Array.isArray(column.dataIndex)
          ? column.dataIndex.map(String).join('.')
          : String(column.dataIndex ?? '');
        // Status cells usually render Switch/Tag; never clip them into "...".
        const statusControl =
          (dataKey === 'enabled' || dataKey === 'status') &&
          column.render != null;
        if (column.ellipsis === true) {
          // Boolean true would use the native cell `title`; force the same
          // truncated-only Ant tip used by 部门名称.
          column.ellipsis = { showTitle: false };
        } else if (
          column.ellipsis === undefined &&
          !statusControl &&
          (column.render == null || column.width != null)
        ) {
          // Layout ellipsis only; tip UI is TableEllipsisTip (truncated-only).
          column.ellipsis = { showTitle: false };
        } else if (
          column.ellipsis &&
          typeof column.ellipsis === 'object' &&
          (column.ellipsis as { showTitle?: boolean }).showTitle !== false
        ) {
          column.ellipsis = { ...column.ellipsis, showTitle: false };
        }
        const render = column.render;
        if (render == null) {
          column.render = isDateTimeField(column.dataIndex)
            ? // Uniform time display via system.dateTimeFormat (default: yyyy-MM-dd HH:mm:ss).
              (value: unknown) => {
                const text =
                  value == null || value === ''
                    ? EMPTY_CELL
                    : formatDateTime(value as string | number | Date);
                return ellipsisTextCell(text);
              }
            : // Missing scalar values show an em dash in every list table.
              (value: unknown) => ellipsisTextCell(displayText(value));
        } else if (!statusControl && column.ellipsis !== false) {
          // Custom renders: wrap plain text/number so truncated cells get the
          // same tip; leave React elements (Switch, Tag, NameTags, …) alone.
          const inner = withEmptyFallback(render);
          column.render = (value, record, index) => {
            const content = inner(value, record, index);
            if (typeof content === 'string' || typeof content === 'number') {
              return ellipsisTextCell(displayText(content));
            }
            return content;
          };
        } else {
          // Custom renders fall back to the em dash too, never to an empty cell.
          column.render = withEmptyFallback(render);
        }
      }
      // Headers match cells: tip only when the title is horizontally truncated.
      column.title = ellipsisHeaderTitle(column.title);
      return column as AnyColumn<T>;
    }),
  );
}

/** Row class for a disabled entity in a list (see docs/DISABLED_STATES.md). */
export const LIST_ROW_DISABLED_CLASS = 'list-row-disabled';

/**
 * A row is disabled when its `enabled` field is exactly `false`. Missing counts
 * as enabled, the same rule as `isEnabled` in ResourceCrudPage: legacy rows that
 * predate the flag must not be greyed out.
 */
export function isDisabledRow(record: unknown): boolean {
  if (!record || typeof record !== 'object') return false;
  return (record as { enabled?: unknown }).enabled === false;
}

/** `rowClassName` for list tables: de-emphasise without hiding. */
export function listRowClassName(record: unknown): string | undefined {
  return isDisabledRow(record) ? LIST_ROW_DISABLED_CLASS : undefined;
}

/**
 * Checkbox props that block a disabled row from being batch-selected, mirroring
 * the locked-session pattern in `pages/system/security.tsx`: `disabled` alone
 * still lets shift-range click the cell, so the pointer is turned off as well,
 * and the tooltip explains why the box cannot be ticked.
 */
export function disabledRowCheckboxProps(
  record: unknown,
  hint: string,
): { disabled: true; style: { pointerEvents: 'none' }; title: string } | undefined {
  if (!isDisabledRow(record)) return undefined;
  return { disabled: true, style: { pointerEvents: 'none' }, title: hint };
}
