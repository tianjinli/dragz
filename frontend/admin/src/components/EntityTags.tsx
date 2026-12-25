import { useMemo } from "react";
import { Tag, Tooltip } from "antd";
import { useTranslation } from "react-i18next";

import { useTagOverflow } from "@/hooks/useTagOverflow";
import { EMPTY_CELL } from "@/utils/display";

/** Anything that can be shown as one tag: a position, a role, a group name… */
export type EntityTagRef = {
  id?: number | string | null;
  name?: string | null;
  /** Only `false` counts as disabled; a missing flag means "no state". */
  enabled?: boolean;
};

type TagItem = { key: string; label: string; inactive: boolean };

function toItems(
  items: EntityTagRef[] | undefined,
  disabledLabel: string,
): TagItem[] {
  const list = (items ?? []).filter((ref) => String(ref.name ?? "").trim());
  const toItem = (ref: EntityTagRef, index: number): TagItem => {
    const name = String(ref.name).trim();
    const inactive = ref.enabled === false;
    return {
      key: `${ref.id ?? name}-${index}`,
      label: inactive ? `${name} · ${disabledLabel}` : name,
      inactive,
    };
  };
  const active = list.filter((ref) => ref.enabled !== false);
  const inactive = list.filter((ref) => ref.enabled === false);
  return [...active, ...inactive].map(toItem);
}

function EntityTag({ item }: { item: TagItem }) {
  // One tag for both states: the suffix carries the state, the neutral colour
  // only supports it. No badge, no icon, no dashed border (spec §4.2).
  return (
    <Tag className={item.inactive ? "tag-inactive" : undefined}>
      {item.label}
    </Tag>
  );
}

/**
 * The one way positions, roles and similar references are shown outside a form:
 * a row of filled tags, active ones first, disabled ones last with a `· 已停用`
 * suffix in a neutral colour.
 *
 * A fixed-height cell (table row, profile fact) cannot wrap, so it shows as many
 * tags as fit plus `+N`; the tooltip still lists every hidden name and state, so
 * a `+N` never hides which entity it stands for (spec §4.2). Cells that can grow
 * (e.g. a detail panel) pass `expand` to show every tag wrapped, with no `+N`.
 */
export function EntityTags({
  align = "start",
  expand = false,
  items,
}: {
  /** `start` for table cells, `center` for centred tag columns, `end` for the right-aligned profile facts. */
  align?: "start" | "center" | "end";
  /** Show all tags on wrapped lines instead of collapsing into `+N`. */
  expand?: boolean;
  items?: EntityTagRef[];
}) {
  const { t } = useTranslation();
  const disabledLabel = t("common.disabledOption");
  const tags = useMemo(
    () => toItems(items, disabledLabel),
    [items, disabledLabel],
  );
  const { visibleCount, containerRef, measureRef } = useTagOverflow(
    tags.length,
  );

  if (!tags.length) return <>{EMPTY_CELL}</>;
  const shownCount = expand ? tags.length : Math.min(visibleCount, tags.length);
  const hiddenTags = expand ? [] : tags.slice(shownCount);
  return (
    <span
      className={`list-tag-cell list-tag-cell-${align}${
        expand ? " list-tag-cell-expand" : ""
      }`}
      ref={containerRef}
    >
      {!expand && (
        <span aria-hidden className="list-tag-measure" ref={measureRef}>
          {tags.map((item) => (
            <EntityTag key={item.key} item={item} />
          ))}
          {tags.slice(0, -1).map((_, index) => (
            <Tag key={`overflow-${index}`}>+{tags.length - index - 1}</Tag>
          ))}
        </span>
      )}
      {tags.slice(0, shownCount).map((item) => (
        <EntityTag key={item.key} item={item} />
      ))}
      {hiddenTags.length > 0 && (
        <Tooltip
          placement="top"
          title={
            <span className="list-tag-tooltip">
              {hiddenTags.map((item) => (
                <EntityTag key={item.key} item={item} />
              ))}
            </span>
          }
        >
          <Tag className="list-tag-overflow">+{hiddenTags.length}</Tag>
        </Tooltip>
      )}
    </span>
  );
}
