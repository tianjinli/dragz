import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { initAutohideScrollbar } from './scrollbar-autohide';

/** Dispatch a scroll event as if `element` scrolled (capture phase reaches document). */
function fireScroll(element: Element) {
  element.dispatchEvent(new Event('scroll'));
}

describe('initAutohideScrollbar', () => {
  beforeEach(() => {
    document.documentElement.classList.remove('is-scrolling');
    document.body.innerHTML = '';
    vi.useFakeTimers();
  });

  afterEach(() => {
    // Restore real timers before the global setup afterEach waits 50ms,
    // which would never fire under fake timers.
    vi.useRealTimers();
  });

  it('marks the scrolling element and clears the flag after 900ms', () => {
    const cleanup = initAutohideScrollbar();
    const scroller = document.createElement('div');
    document.body.appendChild(scroller);

    fireScroll(scroller);
    expect(scroller.classList.contains('is-scrolling')).toBe(true);

    vi.advanceTimersByTime(900);
    expect(scroller.classList.contains('is-scrolling')).toBe(false);

    cleanup();
    document.body.removeChild(scroller);
  });

  it('keeps the flag alive while scrolling continues', () => {
    const cleanup = initAutohideScrollbar();
    const scroller = document.createElement('div');
    document.body.appendChild(scroller);

    fireScroll(scroller);
    vi.advanceTimersByTime(800);
    fireScroll(scroller);
    vi.advanceTimersByTime(800);
    expect(scroller.classList.contains('is-scrolling')).toBe(true);

    vi.advanceTimersByTime(100);
    expect(scroller.classList.contains('is-scrolling')).toBe(false);

    cleanup();
    document.body.removeChild(scroller);
  });

  it('routes page-level scroll targets onto the document element', () => {
    const cleanup = initAutohideScrollbar();

    fireScroll(document.body);
    expect(document.documentElement.classList.contains('is-scrolling')).toBe(true);

    vi.advanceTimersByTime(900);
    expect(document.documentElement.classList.contains('is-scrolling')).toBe(false);

    cleanup();
  });

  it('stops reacting after the returned cleanup runs', () => {
    const cleanup = initAutohideScrollbar();
    cleanup();

    const scroller = document.createElement('div');
    document.body.appendChild(scroller);
    fireScroll(scroller);
    expect(scroller.classList.contains('is-scrolling')).toBe(false);

    document.body.removeChild(scroller);
  });
});
