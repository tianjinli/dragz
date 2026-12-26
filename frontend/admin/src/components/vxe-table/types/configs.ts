export interface VxeSortConfig {
  /** initial sort state */
  defaultSort?: { field: string; order: 'asc' | 'desc' };
}

export interface VxeColumnConfig {
  /** allow dragging header edge to resize columns (default true when width set on any column) */
  resizable?: boolean;
}

export interface VxeRowConfig<Row> {
  /** predicate for the highlight (current-row style) class */
  isCurrent?: (row: Row) => boolean;
  /** extra class names per row, aligned with vxe `row-class-name` */
  className?: string | ((params: { row: Row; rowIndex: number }) => string | undefined);
}
