import { describe, expect, it } from 'vitest';
import { paginationPageWindow } from './pagination';

describe('paginationPageWindow', () => {
  it('always returns at least one page even for empty totals', () => {
    expect(paginationPageWindow(1, 0)).toEqual([1]);
    expect(paginationPageWindow(5, 1)).toEqual([1]);
  });

  it('shows pages 1-5 while the cursor stays in the head window', () => {
    expect(paginationPageWindow(1, 10)).toEqual([1, 2, 3, 4, 5]);
    expect(paginationPageWindow(4, 10)).toEqual([1, 2, 3, 4, 5]);
  });

  it('centers the window around the cursor in the middle', () => {
    expect(paginationPageWindow(5, 10)).toEqual([3, 4, 5, 6, 7]);
    expect(paginationPageWindow(6, 12)).toEqual([4, 5, 6, 7, 8]);
  });

  it('pins the window to the tail so it never overflows', () => {
    expect(paginationPageWindow(10, 10)).toEqual([6, 7, 8, 9, 10]);
    expect(paginationPageWindow(20, 20)).toEqual([16, 17, 18, 19, 20]);
    expect(paginationPageWindow(99, 12)).toEqual([8, 9, 10, 11, 12]);
  });

  it('returns fewer pages when the total is under five', () => {
    expect(paginationPageWindow(1, 3)).toEqual([1, 2, 3]);
  });
});
