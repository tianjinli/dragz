import { useEffect, useMemo, useState } from "react";
import { Button, Spin } from "antd";
import { Download, FileText, Maximize2, Minimize2, X } from "lucide-react";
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
  const [maximized, setMaximized] = useState(false);
  const name = file ? fileName(file) : "";
  // 公有直链；私有等 blob 就绪后的对象 URL。两者都空时先展示加载态。
  const mediaUrl = isPublic ? (file ? storageFileContentUrl(Number(file.id)) : "") : blobUrl;

  // 换文件（或关闭后重新打开）时回到普通尺寸。
  useEffect(() => {
    setMaximized(false);
  }, [file]);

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
    gap: maximized ? 8 : 12,
    width: maximized ? "100vw" : undefined,
    height: maximized ? "100vh" : undefined,
    maxWidth: maximized ? "none" : "86vw",
    maxHeight: maximized ? "none" : "86vh",
    minWidth: maximized ? 0 : 320,
    boxSizing: "border-box",
    padding: maximized ? 16 : 24,
    borderRadius: maximized ? 0 : "var(--ant-border-radius-lg, 8px)",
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
            maxWidth: maximized ? "100%" : "86vw",
            maxHeight: maximized ? "calc(100vh - 80px)" : "86vh",
            ...(maximized
              ? {
                  width: "100%",
                  height: "calc(100vh - 80px)",
                  objectFit: "contain",
                }
              : {}),
            borderRadius: maximized ? 0 : "var(--ant-border-radius-lg, 8px)",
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
              maxWidth: maximized ? "100%" : "86vw",
              maxHeight: maximized ? "calc(100vh - 80px)" : "76vh",
              ...(maximized && kind === "video"
                ? {
                    width: "100%",
                    height: "calc(100vh - 80px)",
                    objectFit: "contain",
                  }
                : {}),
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
            // No sandbox here: Chrome's built-in PDF viewer is a plugin and
            // refuses to load inside ANY sandboxed frame (even with
            // allow-same-origin + allow-scripts), showing
            // "此页面已被 Chrome 屏蔽". Safety comes from the content
            // endpoints instead: they send X-Content-Type-Options: nosniff and
            // force browser-executable mimes (html/svg/js/css/xml) into
            // downloads via inlineUnsafeMime, so a non-PDF body can never
            // render inline in the admin origin.
            style={{
              width: maximized ? "100%" : "min(80vw, 900px)",
              height: maximized ? "calc(100vh - 80px)" : "76vh",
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
                width: maximized ? "100%" : "min(80vw, 800px)",
                maxHeight: maximized ? "calc(100vh - 120px)" : "68vh",
                flex: maximized ? "1 1 0" : undefined,
                minHeight: 0,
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

  const cornerButtonStyle: React.CSSProperties = {
    position: "fixed",
    top: 16,
    zIndex: 1101,
    width: 36,
    height: 36,
    borderRadius: "50%",
    color: "var(--ant-color-text-light-solid, #fff)",
    background: "rgba(0, 0, 0, 0.45)",
  };

  return (
    <div
      role="dialog"
      aria-label={t("common.preview")}
      data-maximized={maximized ? "true" : "false"}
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
        aria-label={maximized ? t("common.restore") : t("common.maximize")}
        title={maximized ? t("common.restore") : t("common.maximize")}
        icon={maximized ? <Minimize2 size={18} /> : <Maximize2 size={18} />}
        type="text"
        onClick={(event) => {
          event.stopPropagation();
          setMaximized((value) => !value);
        }}
        style={{ ...cornerButtonStyle, right: 60 }}
      />
      <Button
        aria-label={t("common.close")}
        title={t("common.close")}
        icon={<X size={20} />}
        type="text"
        onClick={(event) => {
          event.stopPropagation();
          onClose();
        }}
        style={{ ...cornerButtonStyle, right: 16 }}
      />
      <div
        data-maximized={maximized ? "true" : "false"}
        onClick={(event) => event.stopPropagation()}
      >
        {body()}
      </div>
    </div>
  );
}
