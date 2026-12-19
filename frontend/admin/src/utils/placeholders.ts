import i18n from "@/i18n";

/** Empty filter-select placeholder: 全部{字段名} / All {name}. */
export function allFieldPlaceholder(fieldLabel: string): string {
  return i18n.t("common.allField", { name: fieldLabel });
}
