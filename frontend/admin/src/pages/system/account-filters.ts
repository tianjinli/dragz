import type { SearchFilterConfig } from "@/components/ResourceCrudPage";
import { PROVIDER_TYPES, PROVIDER_TYPE_LABEL_KEYS } from "@/utils/provider-label";

/**
 * Social-binding + date-range search filters shared by the account consoles
 * (平台用户 / 平台会员). Only the date label and its query keys differ.
 */
export function accountSearchFilters(
  t: (key: string) => string,
  date: { label: string; rangeKeys: [string, string] },
): SearchFilterConfig[] {
  return [
    {
      key: "socialBound",
      label: t("system.users.socialBindingStatus"),
      options: [
        { label: t("system.users.socialBoundYes"), value: "true" },
        { label: t("system.users.socialBoundNo"), value: "false" },
      ],
      width: 140,
    },
    {
      key: "socialProvider",
      label: t("system.users.socialProvider"),
      options: PROVIDER_TYPES.map((value) => ({
        label: PROVIDER_TYPE_LABEL_KEYS[value]
          ? t(PROVIDER_TYPE_LABEL_KEYS[value])
          : value,
        value,
      })),
      width: 150,
    },
    {
      key: "dateRange",
      label: date.label,
      options: [],
      type: "dateRange",
      rangeKeys: date.rangeKeys,
      inputReadOnly: true,
      // Fits `YYYY-MM-DD 至 YYYY-MM-DD` without ellipsis; keep compact.
      width: 244,
    },
  ];
}
