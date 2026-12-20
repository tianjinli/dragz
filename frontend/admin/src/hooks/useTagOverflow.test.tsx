import { cleanup, render } from '@testing-library/react';
import { useEffect } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useTagOverflow } from './useTagOverflow';

/**
 * jsdom has no layout engine, so the harness stubs every width the hook reads:
 * container clientWidth, per-tag getBoundingClientRect widths and columnGap.
 * The ResizeObserver stub captures the update callback so tests can re-run the
 * measurement after patching geometry. Mirror children carry data-harness-index:
 * 0..99 are real tags, 100+ are the `+N` overflow candidates.
 */
let observerCallback: (() => void) | null = null;
let containerClientWidth = 100;
let columnGap = 0;
let tagWidths: number[] = [];
let overflowWidths: number[] = [];
/** Simulate a content-sized cell: `+N` alone is narrow, all tags make it wide. */
let dynamicWidth = false;

class ResizeObserverCapture {
  constructor(callback: () => void) { observerCallback = callback; }
  observe() { /* geometry is driven manually */ }
  disconnect() { observerCallback = null; }
}

function stubElementWidths() {
  const rect = (value: number) => (
    { width: value, x: 0, y: 0, top: 0, left: 0, right: value, bottom: 0, height: 10 } as DOMRect
  );
  vi.stubGlobal('ResizeObserver', ResizeObserverCapture);
  Object.defineProperty(HTMLElement.prototype, 'clientWidth', {
    configurable: true,
    get(this: HTMLElement) {
      if (this.dataset.harness !== 'container') return 0;
      // Content-driven cell: width follows the currently rendered tags. A
      // collapsed `+N` cell is narrow (30); an expanded one is roomy (200).
      // This reproduces the profile-facts deadlock when data loads late.
      if (dynamicWidth) {
        return this.dataset.expanded === 'true' ? 200 : 30;
      }
      return containerClientWidth;
    },
  });
  vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
    const index = Number(this.dataset.harnessIndex);
    if (Number.isNaN(index)) return rect(0);
    return index < 100 ? rect(tagWidths[index] ?? 10) : rect(overflowWidths[index - 100] ?? 6);
  });
  const originalGetComputedStyle = window.getComputedStyle.bind(window);
  vi.spyOn(window, 'getComputedStyle').mockImplementation(((element: Element) => {
    const declared = originalGetComputedStyle(element);
    if ((element as HTMLElement).dataset?.harness === 'container') {
      Object.defineProperty(declared, 'columnGap', { configurable: true, get: () => `${columnGap}px` });
    }
    return declared;
  }) as typeof window.getComputedStyle);
}

function Harness({ count }: { count: number }) {
  const { visibleCount, containerRef, measureRef } = useTagOverflow(count);
  const tags = Array.from({ length: count }, (_, index) => index);
  return (
    <span ref={containerRef} data-harness="container" data-testid="container">
      <span ref={measureRef} hidden>
        {tags.map((index) => (
          <span key={`tag-${index}`} data-harness-index={index}>{`tag-${index}`}</span>
        ))}
        {tags.slice(0, Math.max(count - 1, 0)).map((index) => (
          <span key={`more-${index}`} data-harness-index={100 + index}>{`+${index + 1}`}</span>
        ))}
      </span>
      <span data-testid="visible">{visibleCount}</span>
    </span>
  );
}

function visibleCount() {
  return document.querySelector('[data-testid="visible"]')?.textContent ?? '';
}

describe('useTagOverflow', () => {
  beforeEach(() => {
    observerCallback = null;
    containerClientWidth = 100;
    columnGap = 0;
    tagWidths = [];
    overflowWidths = [];
    dynamicWidth = false;
    stubElementWidths();
  });

  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
    delete (HTMLElement.prototype as unknown as Record<string, unknown>).clientWidth;
  });

  it('shows everything when all tags fit the cell', () => {
    tagWidths = [20, 20, 20];

    render(<Harness count={3} />);
    observerCallback?.();

    expect(visibleCount()).toBe('3');
  });

  it('trims to the tags that fit and reserves room for the +N overflow tag', () => {
    // Three 30px tags and two 10px +N candidates in an 80px cell.
    tagWidths = [30, 30, 30];
    overflowWidths = [10, 10];
    containerClientWidth = 80;

    render(<Harness count={3} />);
    observerCallback?.();

    // tag0 + tag1 + overflow(+1) = 70 <= 80 fits; tag2 would overflow → 2 shown.
    expect(visibleCount()).toBe('2');
  });

  it('accounts for the column gap between tags', () => {
    tagWidths = [30, 30];
    overflowWidths = [10];
    containerClientWidth = 60;
    columnGap = 10;

    render(<Harness count={2} />);
    observerCallback?.();

    // tag0 + gap + tag1 + gap + +1 = 90 > 60, but tag0 alone + its overflow fits.
    expect(visibleCount()).toBe('1');
  });

  it('keeps the initial count when the container reports zero width', () => {
    tagWidths = [30, 30, 30];
    containerClientWidth = 0;

    render(<Harness count={3} />);
    observerCallback?.();

    expect(visibleCount()).toBe('3');
  });

  it('does not start measuring for an empty tag list', () => {
    render(<Harness count={0} />);

    // The layout effect returns before creating the ResizeObserver.
    expect(observerCallback).toBeNull();
    expect(visibleCount()).toBe('0');
  });
});

describe('useTagOverflow late-arriving references', () => {
  beforeEach(() => {
    observerCallback = null;
    containerClientWidth = 100;
    columnGap = 0;
    tagWidths = [];
    overflowWidths = [];
    dynamicWidth = false;
    stubElementWidths();
  });

  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
    delete (HTMLElement.prototype as unknown as Record<string, unknown>).clientWidth;
  });

  /**
   * Mirrors the profile facts: the cell has no fixed width, so it is only as
   * wide as what is currently rendered. With `+N` showing it is narrow; once
   * every tag renders it is roomy. `count` starts at 0 and grows when the
   * async user payload (positions/roles) lands.
   */
  function GrowingHarness({ count }: { count: number }) {
    const { visibleCount, containerRef, measureRef } = useTagOverflow(count);
    const tags = Array.from({ length: count }, (_, index) => index);
    const shown = Math.min(visibleCount, count);
    return (
      <span
        ref={containerRef}
        data-harness="container"
        data-expanded={shown === count ? 'true' : 'false'}
        data-testid="container"
      >
        <span ref={measureRef} hidden>
          {tags.map((index) => (
            <span key={`tag-${index}`} data-harness-index={index}>tag</span>
          ))}
          {tags.slice(0, Math.max(count - 1, 0)).map((index) => (
            <span key={`more-${index}`} data-harness-index={100 + index}>+N</span>
          ))}
        </span>
        <span data-testid="visible">{visibleCount}</span>
      </span>
    );
  }

  it('recovers from +N when tags arrive after the first render', () => {
    dynamicWidth = true;
    columnGap = 0;
    tagWidths = [20, 20];
    overflowWidths = [10];

    const { rerender } = render(<GrowingHarness count={0} />);
    expect(visibleCount()).toBe('0');

    // Async data lands. The cell first paints as `+2` (narrow), but the hook
    // must expand to all tags before measuring, then keep them all since they
    // fit the now-roomy cell — never stuck at `+1`/`+2`.
    rerender(<GrowingHarness count={2} />);
    observerCallback?.();

    expect(visibleCount()).toBe('2');
  });

  it('recovers when the same count is reloaded after being cleared', () => {
    dynamicWidth = true;
    columnGap = 0;
    tagWidths = [20, 20];
    overflowWidths = [10];

    const { rerender } = render(<GrowingHarness count={2} />);
    observerCallback?.();
    expect(visibleCount()).toBe('2');

    // Data cleared then reloaded with the same N. Without resetting the
    // baseline the cell would re-measure while still collapsed into `+N`.
    rerender(<GrowingHarness count={0} />);
    rerender(<GrowingHarness count={2} />);
    observerCallback?.();

    expect(visibleCount()).toBe('2');
  });
});

describe('useTagOverflow refs', () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('exposes the container and measure refs for the caller to attach', () => {
    vi.stubGlobal('ResizeObserver', ResizeObserverCapture);
    let captured: { container: Element | null; measure: Element | null } | null = null;

    function RefProbe() {
      const { containerRef, measureRef } = useTagOverflow(2);
      useEffect(() => {
        captured = { container: containerRef.current, measure: measureRef.current };
      });
      return (
        <span ref={containerRef}>
          <span ref={measureRef} hidden />
        </span>
      );
    }

    render(<RefProbe />);

    expect(captured?.container).toBeInstanceOf(HTMLSpanElement);
    expect(captured?.measure).toBeInstanceOf(HTMLSpanElement);
    expect(captured?.measure?.parentElement).toBe(captured?.container);
  });
});
