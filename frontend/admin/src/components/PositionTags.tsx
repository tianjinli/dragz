import { Space, Tag, Tooltip } from "antd";
import { useTranslation } from "react-i18next";

import type { PositionRef } from "@/types";
import { EMPTY_CELL } from "@/utils/display";

/**
 * The label one position shows in text contexts (profile facts). A disabled
 * position stays on the member, so it is marked instead of omitted.
 */
export function positionLabel(
  ref: PositionRef,
  disabledLabel: string,
): string {
  const name = String(ref.name ?? "").trim();
  return ref.enabled === false ? `${name} · ${disabledLabel}` : name;
}

/**
 * Position tags for member and invite rows. `enabled === false` renders a muted
 * tag with a `· 已停用` suffix: disabling a position only stops new
 * assignments, the members who already hold it keep it. Hiding the tag would
 * misreport the roster and contradict the delete guard, which still counts it.
 */
export function PositionTags({ items }: { items?: PositionRef[] }) {
  const { t } = useTranslation();
  const list = items ?? [];
  if (!list.length) return <>{EMPTY_CELL}</>;
  return (
    <Space size={4} wrap>
      {list.map((ref, index) => {
        const name = String(ref.name ?? "").trim();
        if (!name) return null;
        const key = `${ref.id ?? name}-${index}`;
        if (ref.enabled !== false) return <Tag key={key}>{name}</Tag>;
        return (
          <Tooltip key={key} title={t("system.org.positionInactiveHint")}>
            <Tag className="tag-inactive">
              {name} · {t("common.disabledOption")}
            </Tag>
          </Tooltip>
        );
      })}
    </Space>
  );
}
