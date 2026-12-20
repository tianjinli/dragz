import { useLayoutEffect, useRef, useState } from "react";

/**
 * How many tags fit on a single line inside a fixed-height cell.
 *
 * The measure element must render, in order, every tag and then the `+N`
 * candidates (`+1` … `+{count-1}`), so the hook can reserve room for the
 * overflow tag itself. Returns the visible count plus the two refs the caller
 * has to attach (`containerRef` on the real cell, `measureRef` on the hidden
 * mirror).
 */
export function useTagOverflow(count: number) {
  const [visibleCount, setVisibleCount] = useState(count);
  // The count a measurement was last taken for. Reference data (positions,
  // roles) arrives asynchronously: the first render has count=0, so the
  // visible count starts at 0 and the cell first paints as `+N`. In a
  // content-sized cell (the profile facts) that narrow `+N` width is then
  // what gets measured, so the cell can never expand back — `+1` sticks even
  // when the lone tag fits. Remembering the measured count lets us re-render
  // at full width once the real data lands, before measuring again.
  const [measuredCount, setMeasuredCount] = useState(count);
  const containerRef = useRef<HTMLSpanElement>(null);
  const measureRef = useRef<HTMLSpanElement>(null);

  useLayoutEffect(() => {
    if (!count) {
      // Data cleared (user switch / reload): reset the baseline so the next
      // payload expands before measuring, even if it has the same count as
      // the previous one.
      if (measuredCount !== 0) {
        setMeasuredCount(0);
        setVisibleCount(0);
      }
      return;
    }
    const container = containerRef.current;
    if (!container) return;
    if (measuredCount !== count) {
      // Show every tag first so the cell reaches its true available width,
      // then measure on the next pass. Doing both in one layout effect would
      // measure the still-collapsed cell and keep the overflow stuck.
      setVisibleCount(count);
      setMeasuredCount(count);
      return;
    }
    const update = () => {
      const availableWidth = container.clientWidth;
      if (availableWidth <= 0) return;
      const measured = Array.from(
        measureRef.current?.children ?? [],
      ) as HTMLElement[];
      const gap = Number.parseFloat(getComputedStyle(container).columnGap) || 0;
      const widths = measured
        .slice(0, count)
        .map((node) => node.getBoundingClientRect().width);
      const fullWidth =
        widths.reduce((total, width) => total + width, 0) + gap * (count - 1);
      if (fullWidth <= availableWidth) {
        setVisibleCount(count);
        return;
      }
      let usedWidth = 0;
      let shown = 0;
      for (const width of widths) {
        const overflowWidth =
          measured[count + shown]?.getBoundingClientRect().width ?? 0;
        const nextWidth =
          usedWidth +
          (shown > 0 ? gap : 0) +
          width +
          gap +
          overflowWidth;
        if (nextWidth > availableWidth) break;
        usedWidth += (shown > 0 ? gap : 0) + width;
        shown += 1;
      }
      setVisibleCount(shown);
    };
    update();
    const observer = new ResizeObserver(update);
    observer.observe(container);
    return () => observer.disconnect();
  }, [count, measuredCount]);

  return { visibleCount, containerRef, measureRef };
}
