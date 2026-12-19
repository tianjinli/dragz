import { useTranslation } from "react-i18next";
import type { ResourceRecord } from "@/api/system";
import { FileThumb } from "./FileThumb";

/**
 * 文件列表第一列「预览」单元格：缩略图/类型徽标按钮，点击行为与原先
 * 操作栏的「预览」一致（由调用方打开 FilePreviewOverlay）。
 */
export function FilePreviewCell({
  row,
  onPreview,
}: {
  row: ResourceRecord;
  onPreview: (row: ResourceRecord) => void;
}) {
  const { t } = useTranslation();
  const name = String(row.originalName ?? row.name ?? "");
  const label = name ? `${t("common.preview")} ${name}` : t("common.preview");
  return (
    <button
      aria-label={label}
      className="file-preview-cell"
      title={t("common.preview")}
      type="button"
      onClick={() => onPreview(row)}
    >
      <FileThumb row={row} />
    </button>
  );
}
