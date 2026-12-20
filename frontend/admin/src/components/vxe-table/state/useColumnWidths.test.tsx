import { act, renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { VxeLeafColumn } from '../types';
import { DEFAULT_MIN_COLUMN_WIDTH, useColumnWidths } from './useColumnWidths';

interface Row { id: number }

const columns = [
  { field: 'a', width: 120 },
  { field: 'b', width: 80, minWidth: 60 },
  { field: 'c' },
] as Array<VxeLeafColumn<Row>>;

function mouseEvent(clientX: number) {
  return {
    clientX,
    preventDefault: vi.fn(),
    stopPropagation: vi.fn(),
  } as unknown as React.MouseEvent;
}

function dragTo(toX: number) {
  window.dispatchEvent(new MouseEvent('mousemove', { clientX: toX }));
}

describe('useColumnWidths', () => {
  it('defaults to the column width (or 0 when unset)', () => {
    const { result } = renderHook(() =>
      useColumnWidths<Row>({ columns, resizable: true, resetKey: 'v1' }),
    );

    expect(result.current.widths).toEqual({ a: 120, b: 80, c: 0 });
  });

  it('does nothing when resizing is disabled', () => {
    const onColumnWidthChange = vi.fn();
    const { result } = renderHook(() =>
      useColumnWidths<Row>({ columns, resizable: false, resetKey: 'v1', onColumnWidthChange }),
    );

    act(() => result.current.startResize(mouseEvent(100), columns[0]));

    expect(result.current.resizingField).toBeNull();
    expect(onColumnWidthChange).not.toHaveBeenCalled();
  });

  it('tracks a drag from the column width and reports changes', () => {
    const onColumnWidthChange = vi.fn();
    const { result } = renderHook(() =>
      useColumnWidths<Row>({ columns, resizable: true, resetKey: 'v1', onColumnWidthChange }),
    );

    act(() => {
      result.current.startResize(mouseEvent(100), columns[0]);
    });
    expect(result.current.resizingField).toBe('a');
    expect(result.current.widths.a).toBe(120);

    act(() => dragTo(160));
    expect(result.current.widths.a).toBe(180);
    expect(onColumnWidthChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ a: 180 }),
    );

    act(() => {
      window.dispatchEvent(new MouseEvent('mouseup'));
    });
    expect(result.current.resizingField).toBeNull();
  });

  it('clamps the dragged width to the column minimum (default 40)', () => {
    const { result } = renderHook(() =>
      useColumnWidths<Row>({ columns, resizable: true, resetKey: 'v1' }),
    );

    act(() => result.current.startResize(mouseEvent(100), columns[0]));
    act(() => dragTo(-500));
    expect(result.current.widths.a).toBe(DEFAULT_MIN_COLUMN_WIDTH);

    act(() => {
      window.dispatchEvent(new MouseEvent('mouseup'));
    });

    // b declares minWidth 60.
    act(() => result.current.startResize(mouseEvent(100), columns[1]));
    act(() => dragTo(0));
    expect(result.current.widths.b).toBe(60);
  });

  it('drops local overrides when resetKey changes', () => {
    const { result, rerender } = renderHook(
      ({ resetKey }) => useColumnWidths<Row>({ columns, resizable: true, resetKey }),
      { initialProps: { resetKey: 'v1' } },
    );

    act(() => result.current.startResize(mouseEvent(100), columns[0]));
    act(() => dragTo(160));
    expect(result.current.widths.a).toBe(180);

    rerender({ resetKey: 'v2' });
    expect(result.current.widths).toEqual({ a: 120, b: 80, c: 0 });
  });

  it('keeps prior overrides for untouched columns while dragging', () => {
    const { result } = renderHook(() =>
      useColumnWidths<Row>({ columns, resizable: true, resetKey: 'v1' }),
    );

    act(() => result.current.startResize(mouseEvent(100), columns[0]));
    act(() => dragTo(120));
    act(() => { window.dispatchEvent(new MouseEvent('mouseup')); });

    act(() => result.current.startResize(mouseEvent(100), columns[2]));
    act(() => dragTo(130));
    // The drag wants 30px but the default minimum clamps it to 40.
    expect(result.current.widths.a).toBe(140);
    expect(result.current.widths.c).toBe(40);
  });
});
