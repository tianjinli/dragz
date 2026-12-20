import { describe, expect, it } from 'vitest';
import type { VxeLeafColumn } from './types';
import {
  computeFixedEdges,
  computeStickyOffsets,
  fixedBlockEdgeClasses,
  stickyCellStyle,
} from './core/sticky';

interface Row { id: number }

function col(field: string, extra: Partial<VxeLeafColumn<Row>> = {}): VxeLeafColumn<Row> {
  return { field, ...extra } as VxeLeafColumn<Row>;
}

const columns = [
  col('a', { fixed: 'left', width: 50 }),
  col('b', { fixed: 'left', width: 80 }),
  col('c'),
  col('d', { fixed: 'right', width: 60 }),
  col('e', { fixed: 'right', width: 90 }),
];

const widths = { a: 50, b: 80, c: 100, d: 60, e: 90 };

describe('computeStickyOffsets', () => {
  it('stacks left-fixed columns from the left edge', () => {
    const { left } = computeStickyOffsets(columns, widths);
    expect(left).toEqual({ a: 0, b: 50 });
  });

  it('stacks right-fixed columns with the rightmost at offset 0', () => {
    const { right } = computeStickyOffsets(columns, widths);
    // e is the last column (nearest the right edge); d stacks on e's width.
    expect(right).toEqual({ e: 0, d: 90 });
  });

  it('falls back to the column width when the width map lacks a field', () => {
    const { left } = computeStickyOffsets(columns, {});
    expect(left).toEqual({ a: 0, b: 50 });
  });

  it('returns empty offsets without fixed columns', () => {
    const offsets = computeStickyOffsets([col('x')], { x: 10 });
    expect(offsets.left).toEqual({});
    expect(offsets.right).toEqual({});
  });
});

describe('stickyCellStyle', () => {
  const offsets = computeStickyOffsets(columns, widths);

  it('returns undefined for scrolling cells', () => {
    expect(stickyCellStyle(undefined, 'a', offsets)).toBeUndefined();
    expect(stickyCellStyle('left', undefined, offsets)).toBeUndefined();
  });

  it('pins left-fixed cells with their stacked offset', () => {
    expect(stickyCellStyle('left', 'b', offsets)).toEqual({
      position: 'sticky', left: 50, zIndex: 1,
    });
  });

  it('pins right-fixed cells with their stacked offset', () => {
    expect(stickyCellStyle('right', 'e', offsets)).toEqual({
      position: 'sticky', right: 0, zIndex: 1,
    });
    expect(stickyCellStyle('right', 'd', offsets)).toEqual({
      position: 'sticky', right: 90, zIndex: 1,
    });
  });

  it('defaults to offset 0 for unknown fields', () => {
    expect(stickyCellStyle('left', 'zz', offsets)).toEqual({
      position: 'sticky', left: 0, zIndex: 1,
    });
  });
});

describe('computeFixedEdges', () => {
  it('marks the first and last leaf of each fixed run', () => {
    expect(computeFixedEdges(columns)).toEqual({
      leftFirst: 'a', leftLast: 'b', rightFirst: 'd', rightLast: 'e',
    });
  });

  it('returns empty edges without fixed columns', () => {
    expect(computeFixedEdges([col('x')])).toEqual({});
  });
});

describe('fixedBlockEdgeClasses', () => {
  const edges = computeFixedEdges(columns);

  it('marks both edges of a middle left-fixed column', () => {
    expect(fixedBlockEdgeClasses('left', 'a', 'b', edges)).toBe(
      'is-fixed-left-first is-fixed-left-last',
    );
  });

  it('marks only the outer edge of a boundary column', () => {
    expect(fixedBlockEdgeClasses('left', 'a', 'a', edges)).toBe('is-fixed-left-first');
  });

  it('marks the right block edges', () => {
    expect(fixedBlockEdgeClasses('right', 'd', 'e', edges)).toBe(
      'is-fixed-right-first is-fixed-right-last',
    );
  });

  it('returns undefined for scrolling cells or non-edge fields', () => {
    expect(fixedBlockEdgeClasses(undefined, 'a', 'a', edges)).toBeUndefined();
    expect(fixedBlockEdgeClasses('left', 'c', 'c', edges)).toBeUndefined();
  });
});
