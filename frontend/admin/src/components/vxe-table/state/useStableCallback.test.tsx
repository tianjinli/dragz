import { act, renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { useStableCallback } from './useStableCallback';

describe('useStableCallback', () => {
  it('keeps one identity across renders even when the fn changes', () => {
    const first = vi.fn(() => 'first');
    const { result, rerender } = renderHook(({ fn }) => useStableCallback(fn), {
      initialProps: { fn: first },
    });
    const stable = result.current;
    rerender({ fn: vi.fn(() => 'second') });

    expect(result.current).toBe(stable);
  });

  it('always invokes the latest function', () => {
    const { result, rerender } = renderHook(({ fn }) => useStableCallback(fn), {
      initialProps: { fn: vi.fn(() => 'first') },
    });
    const stable = result.current;
    const latest = vi.fn(() => 'second');
    rerender({ fn: latest });

    expect(stable()).toBe('second');
    expect(latest).toHaveBeenCalledTimes(1);
  });

  it('forwards the arguments', () => {
    const fn = vi.fn((a: number, b: number) => a + b);
    const { result } = renderHook(() => useStableCallback(fn));

    expect(result.current(2, 3)).toBe(5);
    expect(fn).toHaveBeenCalledWith(2, 3);
  });

  it('returns undefined when no fn was ever provided', () => {
    const { result } = renderHook(() => useStableCallback(undefined));

    expect(result.current()).toBeUndefined();
  });

  it('invokes through act without warnings', () => {
    const fn = vi.fn();
    const { result } = renderHook(() => useStableCallback(fn));
    act(() => { result.current(); });
    expect(fn).toHaveBeenCalledTimes(1);
  });
});
