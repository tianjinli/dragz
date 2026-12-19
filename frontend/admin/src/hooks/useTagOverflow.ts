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
  const containerRef = useRef<HTMLSpanElement>(null);
  const measureRef = useRef<HTMLSpanElement>(null);

  useLayoutEffect(() => {
    const container = containerRef.current;
    if (!container || !count) return;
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
  }, [count]);

  return { visibleCount, containerRef, measureRef };
}
