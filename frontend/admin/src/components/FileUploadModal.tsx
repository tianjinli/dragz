import { useCallback, useEffect, useRef, useState } from "react";
import { Button, Modal, Tooltip, message } from "antd";
import { CloudUpload, Trash2, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import { deleteFileApi } from "@/api/system";
import { formatFileSize } from "@/utils/format-file-size";
import { uploadFile, type UploadFn } from "@/utils/upload";

type UploadStatus = "uploading" | "done" | "error";

interface UploadItem {
  key: string;
  file: File;
  /** 完整文件名（主名 + 扩展名），上传时用这个名字。 */
  name: string;
  /** 主名（不含扩展名）。 */
  base: string;
  /** 固定扩展名（含点），仅用于展示。 */
  ext: string;
  status: UploadStatus;
  progress: number;
  errorReason?: string;
  previewUrl?: string;
  /** 服务端文件 id，上传成功后用于删除对应文件。 */
  fileId?: number;
}

/** Fallback only while the server-reported limit has not loaded yet. */
const DEFAULT_MAX_FILE_SIZE_MB = 20;

let itemSeq = 0;
const nextKey = () => `up-${Date.now().toString(36)}-${itemSeq++}`;

/** 拆出固定扩展名；无扩展名（如 .gitignore、README）时 ext 为空。 */
function splitName(fullName: string) {
  const dot = fullName.lastIndexOf(".");
  if (dot > 0 && dot < fullName.length - 1) {
    return { base: fullName.slice(0, dot), ext: fullName.slice(dot) };
  }
  return { base: fullName, ext: "" };
}

/**
 * 上传失败原因，按可信度从高到低取：
 *   1. 服务端返回的本地化 message（扩展名/大小/配额等具体原因）；
 *   2. HTTP 状态码映射（登录失效、无权限、过大、限流、5xx）；
 *   3. 超时 / 网络异常；
 *   4. 兜底「上传失败，请重试」，不暴露原始 "Network Error"。
 */
function uploadErrorReason(
  error: unknown,
  t: (key: string) => string,
): string {
  const err = (error ?? {}) as {
    response?: { status?: number; data?: { message?: unknown } };
    code?: string;
    message?: string;
  };
  const serverMessage = err.response?.data?.message;
  if (typeof serverMessage === "string" && serverMessage.trim()) {
    return serverMessage.trim();
  }

  const status = err.response?.status;
  if (status === 401) return t("system.content.uploadErrorSession");
  if (status === 403) return t("system.content.uploadErrorForbidden");
  if (status === 413) return t("system.content.uploadErrorTooLarge");
  if (status === 429) return t("system.content.uploadErrorTooMany");
  if (typeof status === "number" && status >= 500) {
    return t("system.content.uploadErrorServer");
  }

  const code = String(err.code ?? "").toUpperCase();
  const raw = String(err.message ?? "").toLowerCase();
  if (code === "ECONNABORTED" || code === "ETIMEDOUT" || raw.includes("timeout")) {
    return t("system.content.uploadErrorTimeout");
  }
  if (
    code === "ERR_NETWORK" ||
    raw.includes("network error") ||
    raw.includes("failed to fetch")
  ) {
    return t("system.content.uploadErrorNetwork");
  }
  return t("system.content.uploadFailedReason");
}

/** 图片走本地预览，其余返回空；objectURL 由调用方负责回收。 */
function makePreview(file: File): string | undefined {
  if (!file.type.startsWith("image/")) return undefined;
  if (typeof URL === "undefined" || !URL.createObjectURL) return undefined;
  try {
    return URL.createObjectURL(file);
  } catch {
    return undefined;
  }
}

/**
 * 系统剪贴板里的文件与截图工具复制的图片都走 clipboardData，但浏览器对
 * `files` / `items` 的支持不一致，两处都收集再去重。
 */
function filesFromClipboard(data: DataTransfer | null): File[] {
  if (!data) return [];
  const candidates = [
    ...Array.from(data.files || []),
    ...Array.from(data.items || [])
      .filter((item) => item.kind === "file")
      .map((item) => item.getAsFile())
      .filter((file): file is File => Boolean(file)),
  ];
  const seen = new Set<string>();
  const files: File[] = [];
  for (const file of candidates) {
    const id = `${file.name}:${file.size}:${file.type}`;
    if (seen.has(id)) continue;
    seen.add(id);
    files.push(file);
  }
  return files;
}

/**
 * 上传弹窗：拖拽、点击选择、Ctrl+V 粘贴后立即开始上传（无确认/取消按钮），
 * 进度逐个独立展示。条目上的删除会中断上传并删除服务端已落库的文件；
 * 「清空列表」同样会删除所有已上传的文件。关闭弹窗只中断未完成的上传，
 * 已上传成功的文件保留在文件列表中。
 */
export function FileUploadModal({
  open,
  onClose,
  onFinished,
  uploader = uploadFile,
  maxFileSizeMb,
}: {
  open: boolean;
  onClose: () => void;
  onFinished: () => void;
  /** 测试或接真实接口时可注入，签名与 utils/upload 一致。 */
  uploader?: UploadFn;
  /** 服务端实际生效的单文件上限（MiB）；未加载时用默认值。 */
  maxFileSizeMb?: number;
}) {
  const { t } = useTranslation();
  // Server-reported ceiling drives both the hint and the client-side check,
  // so the UI never promises a size the upload endpoint would reject.
  const effectiveMaxMb =
    typeof maxFileSizeMb === "number" && Number.isFinite(maxFileSizeMb) && maxFileSizeMb > 0
      ? Math.trunc(maxFileSizeMb)
      : DEFAULT_MAX_FILE_SIZE_MB;
  const maxFileSizeBytes = effectiveMaxMb * 1024 * 1024;
  const [items, setItems] = useState<UploadItem[]>([]);
  const [dragging, setDragging] = useState(false);
  const [toast, setToast] = useState<string | null>(null);
  const dragDepth = useRef(0);
  const toastTimer = useRef<number | undefined>(undefined);
  const inputRef = useRef<HTMLInputElement>(null);
  const itemsRef = useRef<UploadItem[]>(items);
  itemsRef.current = items;
  const controllersRef = useRef(new Map<string, AbortController>());
  const doneCountRef = useRef(0);

  const patchItem = useCallback((key: string, patch: Partial<UploadItem>) => {
    setItems((previous) =>
      previous.map((item) => (item.key === key ? { ...item, ...patch } : item)),
    );
  }, []);

  const showToast = useCallback((text: string) => {
    if (toastTimer.current) window.clearTimeout(toastTimer.current);
    setToast(text);
    toastTimer.current = window.setTimeout(() => {
      setToast(null);
      toastTimer.current = undefined;
    }, 2000);
  }, []);

  const startUpload = useCallback(
    async (item: UploadItem) => {
      const controller = new AbortController();
      controllersRef.current.set(item.key, controller);
      patchItem(item.key, { status: "uploading", progress: 0 });
      try {
        const result = await uploader({
          file: item.file,
          fileName: item.name,
          signal: controller.signal,
          onProgress: (value) => {
            if (controller.signal.aborted) return;
            patchItem(item.key, {
              progress: Math.min(100, Math.max(0, value)),
            });
          },
        });
        if (controller.signal.aborted) return;
        patchItem(item.key, {
          status: "done",
          progress: 100,
          fileId: result?.id,
        });
        doneCountRef.current += 1;
        onFinished();
        showToast(
          t("system.content.uploadedToast", { count: doneCountRef.current }),
        );
      } catch (error) {
        if (controller.signal.aborted) return;
        const reason = uploadErrorReason(error, t);
        patchItem(item.key, { status: "error", errorReason: reason });
        void message.error(reason);
      } finally {
        if (controllersRef.current.get(item.key) === controller) {
          controllersRef.current.delete(item.key);
        }
      }
    },
    [onFinished, patchItem, showToast, t, uploader],
  );

  const addFiles = useCallback(
    (files: File[]) => {
      if (!files.length) return;
      const existing = new Set(
        itemsRef.current
          .filter((item) => item.status !== "done")
          .map((item) => `${item.name}\0${item.file.size}`),
      );
      const added: UploadItem[] = [];
      for (const file of files) {
        const id = `${file.name}\0${file.size}`;
        if (existing.has(id)) continue;
        existing.add(id);
        const { base, ext } = splitName(file.name);
        const tooLarge = file.size > maxFileSizeBytes;
        added.push({
          key: nextKey(),
          file,
          name: file.name,
          base,
          ext,
          status: tooLarge ? "error" : "uploading",
          progress: 0,
          errorReason: tooLarge
            ? t("system.content.uploadOverSize", { max: effectiveMaxMb })
            : undefined,
          previewUrl: makePreview(file),
        });
      }
      if (!added.length) return;
      setItems((previous) => [...previous, ...added]);
      added
        .filter((item) => item.status === "uploading")
        .forEach((item) => void startUpload(item));
    },
    [t, maxFileSizeBytes, effectiveMaxMb, startUpload],
  );

  // Ctrl+V 在弹窗内任意位置都生效，不要求输入框先获得焦点。
  useEffect(() => {
    if (!open) return;
    const onPaste = (event: ClipboardEvent) => {
      const files = filesFromClipboard(event.clipboardData);
      if (!files.length) return;
      event.preventDefault();
      addFiles(files);
    };
    document.addEventListener("paste", onPaste);
    return () => document.removeEventListener("paste", onPaste);
  }, [open, addFiles]);

  const abortAll = useCallback(() => {
    controllersRef.current.forEach((controller) => controller.abort());
    controllersRef.current.clear();
  }, []);

  // 弹窗卸载时中断上传并回收 objectURL，避免泄漏。
  useEffect(
    () => () => {
      abortAll();
      if (toastTimer.current) window.clearTimeout(toastTimer.current);
      itemsRef.current.forEach((item) => {
        if (item.previewUrl) URL.revokeObjectURL(item.previewUrl);
      });
    },
    [abortAll],
  );

  const openFilePicker = () => inputRef.current?.click();

  const onDrop = (event: React.DragEvent) => {
    event.preventDefault();
    dragDepth.current = 0;
    setDragging(false);
    addFiles(Array.from(event.dataTransfer.files || []));
  };

  /** 删除单行：中断上传，已落库的文件同步调用服务端删除。 */
  const removeItem = async (key: string) => {
    const item = itemsRef.current.find((row) => row.key === key);
    if (!item) return;
    controllersRef.current.get(key)?.abort();
    controllersRef.current.delete(key);
    if (item.previewUrl) URL.revokeObjectURL(item.previewUrl);
    setItems((previous) => previous.filter((row) => row.key !== key));
    if (item.fileId != null) {
      try {
        await deleteFileApi(item.fileId);
        onFinished();
      } catch {
        /* 错误提示由请求层统一弹出，行已从本地列表移除 */
      }
    }
  };

  /** 清空列表：中断所有上传并删除所有已上传的文件。 */
  const clearList = async () => {
    const snapshot = itemsRef.current;
    abortAll();
    snapshot.forEach((item) => {
      if (item.previewUrl) URL.revokeObjectURL(item.previewUrl);
    });
    setItems([]);
    doneCountRef.current = 0;
    const ids = snapshot
      .map((item) => item.fileId)
      .filter((id): id is number => id != null);
    if (!ids.length) return;
    await Promise.allSettled(ids.map((id) => deleteFileApi(id)));
    onFinished();
  };

  /** 关闭弹窗：中断未完成上传并清空本地列表，已上传成功的文件保留。 */
  const close = () => {
    abortAll();
    itemsRef.current.forEach((item) => {
      if (item.previewUrl) URL.revokeObjectURL(item.previewUrl);
    });
    setItems([]);
    doneCountRef.current = 0;
    onClose();
  };

  const uploadingCount = items.filter(
    (item) => item.status === "uploading",
  ).length;

  const statusLabel = (item: UploadItem) => {
    const done = t("system.content.uploadStatusDone");
    const failed = t("system.content.uploadStatusError");
    const uploadingLabel = t("system.content.uploadStatusUploading");
    if (item.status === "uploading") return `${uploadingLabel} ${item.progress}%`;
    if (item.status === "done") return done;
    return failed;
  };

  const extText = (ext: string) => (ext ? ext.slice(1).toUpperCase() : t("system.content.fileExtFallback"));

  return (
    <>
      <Modal
        centered
        destroyOnHidden
        className="upload-modal"
        footer={null}
        open={open}
        title={t("system.content.uploadFile")}
        width="min(560px, calc(100vw - 32px))"
        onCancel={close}
      >
        <div className="upload-modal__body">
          <button
            aria-label={t("system.content.uploadFile")}
            className={`upload-dropzone${dragging ? " upload-dropzone--active" : ""}`}
            type="button"
            onClick={openFilePicker}
            onDragEnter={(event) => {
              event.preventDefault();
              dragDepth.current += 1;
              setDragging(true);
            }}
            onDragOver={(event) => event.preventDefault()}
            onDragLeave={(event) => {
              event.preventDefault();
              dragDepth.current = Math.max(0, dragDepth.current - 1);
              if (dragDepth.current === 0) setDragging(false);
            }}
            onDrop={onDrop}
          >
            <CloudUpload className="upload-dropzone__icon" size={44} strokeWidth={1.6} />
            <span className="upload-dropzone__hint">{t("system.content.dropHint")}</span>
            <span className="upload-dropzone__sub">
              {t("system.content.dropSubHint", { max: effectiveMaxMb })}
            </span>
            <input
              multiple
              ref={inputRef}
              type="file"
              hidden
              onChange={(event) => {
                addFiles(Array.from(event.target.files || []));
                event.target.value = "";
              }}
            />
          </button>

          {items.length > 0 ? (
            <>
              <div className="upload-summary">
                <span>
                  {t("system.content.uploadSummary", {
                    total: items.length,
                  })}
                  {uploadingCount > 0 ? (
                    <> · {t("system.content.uploadingEllipsis")}</>
                  ) : null}
                </span>
                <Button
                  size="small"
                  type="link"
                  onClick={() => void clearList()}
                >
                  {t("system.content.clearList")}
                </Button>
              </div>

              <ul className="upload-list">
                {items.map((item) => {
                  const failed = item.status === "error";
                  return (
                    <li className="upload-row" key={item.key}>
                      <div
                        aria-hidden="true"
                        className={`upload-thumb${
                          item.previewUrl ? " upload-thumb--image" : ""
                        }`}
                      >
                        {item.previewUrl ? (
                          <img alt="" src={item.previewUrl} />
                        ) : (
                          <span>{extText(item.ext)}</span>
                        )}
                      </div>

                      <div className="upload-row__main">
                        <Tooltip title={item.name}>
                          <span className="upload-row__name">
                            {item.base}
                            {item.ext ? (
                              <span className="upload-row__ext">{item.ext}</span>
                            ) : null}
                          </span>
                        </Tooltip>

                        <div className="upload-row__meta">
                          <span>{formatFileSize(item.file.size)}</span>
                          {failed && item.errorReason ? (
                            <span className="upload-row__reason"> · {item.errorReason}</span>
                          ) : null}
                        </div>

                        {item.status === "uploading" ? (
                          <div
                            aria-hidden="true"
                            className="upload-row__progress"
                          >
                            <span style={{ width: `${item.progress}%` }} />
                          </div>
                        ) : null}
                      </div>

                      <div className="upload-row__side">
                        <span className={`upload-badge upload-badge--${item.status}`}>
                          {statusLabel(item)}
                        </span>
                        <Tooltip title={t("common.delete")}>
                          <Button
                            aria-label={t("common.delete")}
                            danger
                            icon={<Trash2 size={15} />}
                            size="small"
                            type="text"
                            onClick={() => void removeItem(item.key)}
                          />
                        </Tooltip>
                      </div>
                    </li>
                  );
                })}
              </ul>
            </>
          ) : null}
        </div>
      </Modal>

      {toast ? (
        <div className="upload-toast" role="status">
          <span className="upload-toast__check" aria-hidden="true">
            ✓
          </span>
          {toast}
          <button
            aria-label={t("common.close")}
            className="upload-toast__close"
            type="button"
            onClick={() => setToast(null)}
          >
            <X size={14} />
          </button>
        </div>
      ) : null}
    </>
  );
}
