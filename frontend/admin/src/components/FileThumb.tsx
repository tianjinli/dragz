import { useEffect, useState } from "react";
import {
  File as FileIcon,
  FileAudio,
  FileImage,
  FileText,
  FileVideo,
} from "lucide-react";
import {
  getFileContentBlobApi,
  storageFileContentUrl,
  type ResourceRecord,
} from "@/api/system";
import { filePreviewKind, type FilePreviewKind } from "./FilePreviewOverlay";

/** 部分旧数据 mimeType 可能是 octet-stream，这里再按扩展名兜底识别图片。 */
const IMAGE_EXTENSIONS = new Set([
  "png", "jpg", "jpeg", "gif", "webp", "bmp", "svg", "avif", "ico",
]);

function rawExtension(row: ResourceRecord): string {
  const explicit = String(row.extension ?? "").trim().replace(/^\./, "");
  if (explicit) return explicit.toLowerCase();
  const name = String(row.originalName ?? row.name ?? "");
  const dot = name.lastIndexOf(".");
  if (dot > 0 && dot < name.length - 1) return name.slice(dot + 1).toLowerCase();
  return "";
}

function extensionLabel(row: ResourceRecord): string {
  return rawExtension(row).toUpperCase().slice(0, 4);
}

function isImage(row: ResourceRecord, kind: FilePreviewKind): boolean {
  return kind === "image" || IMAGE_EXTENSIONS.has(rawExtension(row));
}

function ThumbIcon({ kind }: { kind: FilePreviewKind }) {
  const props = { className: "file-thumb__icon", size: 16, strokeWidth: 1.8 };
  if (kind === "image") return <FileImage {...props} />;
  if (kind === "audio") return <FileAudio {...props} />;
  if (kind === "video") return <FileVideo {...props} />;
  if (kind === "pdf" || kind === "text") return <FileText {...props} />;
  return <FileIcon {...props} />;
}

/**
 * 文件列表「预览」列里的 40px 缩略图。
 *
 * 图片直接渲染：
 *   - public：`<img loading="lazy" src=/api/system/files/:id/content>` 直链懒加载；
 *   - private：公开直链对私有文件返回 404，改走鉴权 blob（`download?inline=true`）
 *     取回后生成 object URL，卸载时回收。
 * 非图片、私有 blob 加载中/失败、图片 onError 时统一回退为「类型图标 + 扩展名」。
 * 纯装饰元素：外层按钮已有 aria-label，故 aria-hidden。
 */
export function FileThumb({ row }: { row: ResourceRecord }) {
  const kind = filePreviewKind(row);
  const image = isImage(row, kind);
  const isPublic =
    String(row.accessType ?? "").trim().toLowerCase() === "public";
  const id = Number(row.id);
  const validId = Number.isFinite(id);
  const [failed, setFailed] = useState(false);
  const [blobUrl, setBlobUrl] = useState("");

  // 私有图片：带鉴权拉取内容并生成本地 object URL。
  useEffect(() => {
    if (!image || isPublic || !validId || failed) return;
    let cancelled = false;
    let created = "";
    void getFileContentBlobApi(id)
      .then((blob) => {
        if (cancelled) return;
        if (typeof URL === "undefined" || !URL.createObjectURL) {
          setFailed(true);
          return;
        }
        created = URL.createObjectURL(blob);
        setBlobUrl(created);
      })
      .catch(() => {
        if (!cancelled) setFailed(true);
      });
    return () => {
      cancelled = true;
      if (created) URL.revokeObjectURL(created);
      setBlobUrl("");
    };
  }, [image, isPublic, validId, failed, id]);

  const publicSrc =
    image && isPublic && validId ? storageFileContentUrl(id) : "";
  const src = failed ? "" : publicSrc || blobUrl;
  const showImage = Boolean(src);
  const ext = extensionLabel(row);

  return (
    <span
      aria-hidden="true"
      className={`file-thumb${showImage ? " file-thumb--image" : ""}`}
      data-kind={showImage ? "image" : kind}
    >
      {showImage ? (
        <img
          alt=""
          className="file-thumb__img"
          loading={isPublic ? "lazy" : undefined}
          src={src}
          onError={() => setFailed(true)}
        />
      ) : (
        <>
          <ThumbIcon kind={kind} />
          {ext ? <span className="file-thumb__ext">{ext}</span> : null}
        </>
      )}
    </span>
  );
}
