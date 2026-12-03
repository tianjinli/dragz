import {
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { Tag, Tooltip } from "antd";

// Deterministic palette so a given value keeps the same colour across rows and
// reloads. antd preset colours read well on both light surfaces.
const NAME_TAG_COLORS = [
  "blue",
  "green",
  "gold",
  "purple",
  "cyan",
  "magenta",
  "volcano",
  "geekblue",
  "lime",
  "orange",
];

function nameTagColor(name: string): string {
  let hash = 0;
  for (let index = 0; index < name.length; index += 1)
    hash = (hash * 31 + name.charCodeAt(index)) >>> 0;
  return NAME_TAG_COLORS[hash % NAME_TAG_COLORS.length];
}

function NameTag({ name }: { name: string }) {
  return <Tag color={nameTagColor(name)}>{name}</Tag>;
}

/**
 * Responsive tag cell: show as many values as fit on one line, then a `+N`
 * tag whose tooltip lists the rest. `value` accepts either a comma-separated
 * string or an array of names. Used by list columns that must keep a fixed
 * row height (user roles/positions, tenant domains, ...).
 */
export function NameTags({ value }: { value: unknown }): ReactNode {
  const names = useMemo(() => {
    if (Array.isArray(value)) {
      return value.map((item) => String(item ?? "").trim()).filter(Boolean);
    }
    const text = String(value ?? "").trim();
    return text
      .split(/,\s*/)
      .map((name) => name.trim())
      .filter(Boolean);
  }, [value]);
  const [visibleCount, setVisibleCount] = useState(names.length);
  const containerRef = useRef<HTMLSpanElement>(null);
  const measureRef = useRef<HTMLSpanElement>(null);

  useLayoutEffect(() => {
    const container = containerRef.current;
    if (!container || !names.length) return;
    const update = () => {
      const availableWidth = container.clientWidth;
      if (availableWidth <= 0) return;
      const measured = Array.from(
        measureRef.current?.children ?? [],
      ) as HTMLElement[];
      const gap = Number.parseFloat(getComputedStyle(container).columnGap) || 0;
      const widths = names.map(
        (_, index) => measured[index]?.getBoundingClientRect().width ?? 0,
      );
      const fullWidth =
        widths.reduce((total, width) => total + width, 0) +
        gap * (names.length - 1);
      if (fullWidth <= availableWidth) {
        setVisibleCount(names.length);
        return;
      }
      let usedWidth = 0;
      let count = 0;
      for (const width of widths) {
        const overflowWidth =
          measured[names.length + count]?.getBoundingClientRect().width ?? 0;
        const nextWidth =
          usedWidth +
          (count > 0 ? gap : 0) +
          width +
          gap +
          overflowWidth;
        if (nextWidth > availableWidth) break;
        usedWidth += (count > 0 ? gap : 0) + width;
        count += 1;
      }
      setVisibleCount(count);
    };
    update();
    const observer = new ResizeObserver(update);
    observer.observe(container);
    return () => observer.disconnect();
  }, [names]);

  if (!names.length) return null;
  const shownCount = Math.min(visibleCount, names.length);
  const hiddenNames = names.slice(shownCount);
  return (
    <span className="list-tag-cell" ref={containerRef}>
      <span aria-hidden className="list-tag-measure" ref={measureRef}>
        {names.map((name, index) => (
          <NameTag key={`${name}-${index}`} name={name} />
        ))}
        {names.slice(0, -1).map((_, index) => (
          <Tag key={`overflow-${index}`}>+{names.length - index - 1}</Tag>
        ))}
      </span>
      {names.slice(0, shownCount).map((name, index) => (
        <NameTag key={`${name}-${index}`} name={name} />
      ))}
      {hiddenNames.length > 0 && (
        <Tooltip
          placement="top"
          title={
            <span className="list-tag-tooltip">
              {hiddenNames.map((name, index) => (
                <NameTag key={`${name}-${index}`} name={name} />
              ))}
            </span>
          }
        >
          <Tag className="list-tag-overflow">+{hiddenNames.length}</Tag>
        </Tooltip>
      )}
    </span>
  );
}
