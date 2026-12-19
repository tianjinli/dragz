import { useMemo, type ReactNode } from "react";
import { Tag, Tooltip } from "antd";

import { useTagOverflow } from "@/hooks/useTagOverflow";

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
  const { visibleCount, containerRef, measureRef } = useTagOverflow(
    names.length,
  );

  if (!names.length) return "—";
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
