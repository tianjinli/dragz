import { useEffect, useMemo, useState } from "react";
import { Button, Spin } from "antd";
import { Download, FileText, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  downloadFileApi,
  getFileContentBlobApi,
  storageFileContentUrl,
  type ResourceRecord,
} from "@/api/system";

export type FilePreviewKind = "image" | "audio" | "video" | "pdf" | "text" | "other";

const TEXT_EXTENSIONS = new Set([
  "txt", "md", "markdown", "csv", "log", "json", "xml", "yaml", "yml",
  "ini", "conf", "toml", "sql", "js", "jsx", "ts", "tsx", "css", "scss",
  "html", "htm", "vue", "py", "go", "java", "c", "h", "cpp", "sh", "bat",
]);
/** 超过该体积的文本预览会拖垮标签页，改为提示下载。 */
const MAX_TEXT_PREVIEW_BYTES = 2 * 1024 * 1024;

/** 把一行文件归类到可预览的媒体家族。 */
export function filePreviewKind(row: ResourceRecord): FilePreviewKind {
  const mime = String(row.mimeType ?? "").trim().toLowerCase();
  if (mime.startsWith("image/")) return "image";
  if (mime.startsWith("audio/")) return "audio";
  if (mime.startsWith("video/")) return "video";
  if (mime === "application/pdf" || mime.startsWith("application/pdf")) return "pdf";
  if (
    mime.startsWith("text/") ||
    mime === "application/json" ||
    mime === "application/xml" ||
    mime === "application/javascript" ||
    mime === "application/x-yaml"
  ) {
    return "text";
  }
  const extension = String(row.extension ?? "")
    .replace(/^\./, "")
    .toLowerCase();
  if (extension === "pdf") return "pdf";
  if (["mp3", "wav", "ogg", "m4a", "aac", "flac"].includes(extension)) return "audio";
  if (["mp4", "webm", "mov", "m4v", "ogv"].includes(extension)) return "video";
  return TEXT_EXTENSIONS.has(extension) ? "text" : "other";
}

function fileName(row: ResourceRecord): string {
  return String(row.originalName ?? row.name ?? "preview");
}

/**
 * 全屏文件预览遮罩：图片用 <img>、音视频用 <audio>/<video>、PDF 用 <iframe>、
 * 文本 fetch 后用 <pre>，其余类型给出下载入口。
 * accessType=public 的文件走公开的 /api/system/files/:id/content 直链流式加载；
 * 私有文件走鉴权的 download?inline=true 取回 blob（公开直链对私有文件返回 404）。
 * 点击遮罩空白处或按 ESC 关闭，右上角有关闭按钮。
 */
export function FilePreviewOverlay({
  file,
  onClose,
}: {
  file: ResourceRecord | null;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const kind = useMemo(
    () => (file ? filePreviewKind(file) : "other"),
    [file],
  );
  const isPublic =
    String(file?.accessType ?? "").trim().toLowerCase() === "public";
  const [text, setText] = useState("");
  const [blobUrl, setBlobUrl] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const name = file ? fileName(file) : "";
  // 公有直链；私有等 blob 就绪后的对象 URL。两者都空时先展示加载态。
  const mediaUrl = isPublic ? (file ? storageFileContentUrl(Number(file.id)) : "") : blobUrl;

  useEffect(() => {
    if (!file) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [file, onClose]);

  useEffect(() => {
    if (!file || kind === "other") {
      setText("");
      setBlobUrl("");
      setError("");
      setLoading(false);
      return;
    }
    let active = true;
    let createdUrl = "";
    setText("");
    setError("");
    setBlobUrl("");
    const tooLarge =
      kind === "text" && Number(file.size) > MAX_TEXT_PREVIEW_BYTES;
    if (tooLarge) {
      setError(t("system.content.previewTooLarge"));
      return;
    }
    if (isPublic) {
      // 直链即可流式渲染媒体；文本仍取回内容展示。
      setLoading(false);
      if (kind !== "text") return;
      const url = storageFileContentUrl(Number(file.id));
      void fetch(url)
        .then((response) => {
          if (!response.ok) throw new Error(String(response.status));
          return response.text();
        })
        .then((body) => {
          if (active) setText(body);
        })
        .catch(() => {
          if (active) setError(t("system.content.previewFailed"));
        });
      return;
    }
    setLoading(true);
    void getFileContentBlobApi(Number(file.id))
      .then(async (blob) => {
        if (!active) return;
        if (kind === "text") {
          setText(await blob.text());
        } else {
          createdUrl = URL.createObjectURL(blob);
          setBlobUrl(createdUrl);
        }
      })
      .catch(() => {
        if (active) setError(t("system.content.previewFailed"));
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
      if (createdUrl) URL.revokeObjectURL(createdUrl);
    };
  }, [file, kind, isPublic, t]);

  if (!file) return null;

  const panelStyle: React.CSSProperties = {
    display: "flex",
    flexDirection: "column",
    alignItems: "center",
    gap: 12,
    maxWidth: "86vw",
    maxHeight: "86vh",
    minWidth: 320,
    padding: 24,
    borderRadius: "var(--ant-border-radius-lg, 8px)",
    background: "var(--ant-color-bg-elevated, #fff)",
    color: "var(--ant-color-text, #000)",
    overflow: "hidden",
  };

  const mediaFallback = () => {
    if (error) {
      return (
        <div style={panelStyle}>
          <FileText size={48} style={{ color: "var(--ant-color-text-tertiary, #999)" }} />
          <div style={{ fontWeight: 600, wordBreak: "break-all" }}>{name}</div>
          <div style={{ color: "var(--ant-color-text-secondary, #666)" }}>{error}</div>
          <Button
            icon={<Download size={16} />}
            onClick={() => void downloadFileApi(Number(file.id), name)}
          >
            {t("system.content.download")}
          </Button>
        </div>
      );
    }
    return (
      <div style={{ ...panelStyle, padding: 64 }}>
        <Spin />
      </div>
    );
  };

  const body = () => {
    if (kind === "image") {
      if (!mediaUrl) return mediaFallback();
      return (
        <img
          alt={name}
          src={mediaUrl}
          style={{
            display: "block",
            maxWidth: "86vw",
            maxHeight: "86vh",
            borderRadius: "var(--ant-border-radius-lg, 8px)",
            background: "var(--ant-color-bg-elevated, #fff)",
          }}
        />
      );
    }
    if (kind === "audio" || kind === "video") {
      if (!mediaUrl) return mediaFallback();
      const Media = kind === "audio" ? "audio" : "video";
      return (
        <div style={panelStyle}>
          <div style={{ fontWeight: 600, wordBreak: "break-all" }}>{name}</div>
          <Media
            controls
            src={mediaUrl}
            style={{
              maxWidth: "86vw",
              maxHeight: "76vh",
              background: "var(--ant-color-bg-elevated, #000)",
            }}
          />
        </div>
      );
    }
    if (kind === "pdf") {
      if (!mediaUrl) return mediaFallback();
      return (
        <div style={panelStyle}>
          <div style={{ fontWeight: 600, wordBreak: "break-all" }}>{name}</div>
          <iframe
            title={name}
            src={mediaUrl}
            // Same-origin PDF viewer needs its origin, but scripts stay off:
            // if this ever renders a non-PDF body inline, it cannot reach the
            // admin session.
            sandbox="allow-same-origin"
            style={{
              width: "min(80vw, 900px)",
              height: "76vh",
              border: "none",
              background: "var(--ant-color-bg-container, #fff)",
            }}
          />
        </div>
      );
    }
    if (kind === "text") {
      return (
        <div style={panelStyle}>
          <div style={{ fontWeight: 600, wordBreak: "break-all" }}>{name}</div>
          {loading ? (
            <div style={{ padding: 48 }}>
              <Spin />
            </div>
          ) : error ? (
            <div style={{ color: "var(--ant-color-text-secondary, #666)" }}>
              {error}
            </div>
          ) : (
            <pre
              style={{
                margin: 0,
                width: "min(80vw, 800px)",
                maxHeight: "68vh",
                overflow: "auto",
                whiteSpace: "pre-wrap",
                wordBreak: "break-word",
                background: "var(--ant-color-fill-quaternary, #fafafa)",
                color: "var(--ant-color-text, #000)",
                borderRadius: "var(--ant-border-radius, 6px)",
                padding: 16,
              }}
            >
              {text}
            </pre>
          )}
          <Button
            icon={<Download size={16} />}
            onClick={() => void downloadFileApi(Number(file.id), name)}
          >
            {t("system.content.download")}
          </Button>
        </div>
      );
    }
    return (
      <div style={panelStyle}>
        <FileText size={64} style={{ color: "var(--ant-color-text-tertiary, #999)" }} />
        <div style={{ fontWeight: 600, wordBreak: "break-all" }}>{name}</div>
        <div style={{ color: "var(--ant-color-text-secondary, #666)" }}>
          {t("system.content.previewUnsupported")}
        </div>
        <Button
          type="primary"
          icon={<Download size={16} />}
          onClick={() => void downloadFileApi(Number(file.id), name)}
        >
          {t("system.content.download")}
        </Button>
      </div>
    );
  };

  return (
    <div
      role="dialog"
      aria-label={t("common.preview")}
      onClick={onClose}
      style={{
        position: "fixed",
        inset: 0,
        zIndex: 1100,
        background: "rgba(0, 0, 0, 0.55)",
        display: "flex",
        alignItems: "center",
        justifyContent: "center",
      }}
    >
      <Button
        aria-label={t("common.close")}
        icon={<X size={20} />}
        type="text"
        onClick={(event) => {
          event.stopPropagation();
          onClose();
        }}
        style={{
          position: "fixed",
          top: 16,
          right: 16,
          zIndex: 1101,
          color: "var(--ant-color-text-light-solid, #fff)",
        }}
      />
      <div onClick={(event) => event.stopPropagation()}>{body()}</div>
    </div>
  );
}
