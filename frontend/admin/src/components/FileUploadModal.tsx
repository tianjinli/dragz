import { useEffect, useRef, useState } from "react";
import { Button, Input, Modal, Tag, message } from "antd";
import { CloudUpload, Trash2 } from "lucide-react";
import { useTranslation } from "react-i18next";
import { uploadFileApi } from "@/api/system";

type UploadItemStatus = "pending" | "uploading" | "done" | "error";

interface UploadItem {
  file: File;
  key: string;
  name: string;
  status: UploadItemStatus;
}

/** The staged list is capped; anything past the cap is dropped with a toast. */
const MAX_ITEMS = 5;

let itemSeq = 0;

function nextKey() {
  return `up-${Date.now()}-${itemSeq++}`;
}

/**
 * Files copied in the OS file manager and images copied from a screenshot tool
 * both arrive through `clipboardData`, but browsers disagree on which list
 * carries them (`files` vs `items`), so collect from both and de-dupe.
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
 * 新名字自带扩展名时完全尊重用户输入（1.txt 改名 2.doc 就存成 2.doc，
 * 不再拼成 2.doc.txt）；只有新名字没写扩展名时才补回原扩展名。
 */
function renamedFile(file: File, name: string): File {
  const trimmed = name.trim();
  if (!trimmed || trimmed === file.name) return file;
  const extension = /(\.[A-Za-z0-9]{1,8})$/.exec(file.name)?.[1] ?? "";
  const hasOwnExtension = /\.[A-Za-z0-9]{1,8}$/.test(trimmed);
  const nextName =
    extension && !hasOwnExtension ? `${trimmed}${extension}` : trimmed;
  return new File([file], nextName, { type: file.type, lastModified: file.lastModified });
}

/**
 * 上传弹窗：拖拽、选择文件、Ctrl+V 粘贴（复制的文件或图片）都只把文件放进
 * 待上传列表，条目可重命名、可删除，最多 5 条；点「确认上传」才真正上传。
 */
export function FileUploadModal({
  open,
  onClose,
  onFinished,
}: {
  open: boolean;
  onClose: () => void;
  onFinished: () => void;
}) {
  const { t } = useTranslation();
  const [items, setItems] = useState<UploadItem[]>([]);
  const [dragging, setDragging] = useState(false);
  const [uploading, setUploading] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const itemsRef = useRef<UploadItem[]>(items);
  itemsRef.current = items;

  const patchItem = (key: string, patch: Partial<UploadItem>) => {
    setItems((previous) =>
      previous.map((item) => (item.key === key ? { ...item, ...patch } : item)),
    );
  };

  const addFiles = (files: File[]) => {
    if (!files.length) return;
    const room = MAX_ITEMS - itemsRef.current.length;
    if (room <= 0) {
      void message.warning(t("system.content.uploadLimit", { max: MAX_ITEMS }));
      return;
    }
    if (files.length > room) {
      void message.warning(t("system.content.uploadLimit", { max: MAX_ITEMS }));
    }
    const added = files.slice(0, room).map((file) => ({
      file,
      key: nextKey(),
      name: file.name,
      status: "pending" as const,
    }));
    setItems((previous) => [...previous, ...added]);
  };

  // Ctrl+V works anywhere inside the dialog, not only when a field has focus.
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
  }, [open]);

  const pendingItems = items.filter((item) => item.status === "pending");

  const confirmUpload = async () => {
    if (!pendingItems.length) return;
    setUploading(true);
    const results = await Promise.all(
      pendingItems.map(async (item) => {
        patchItem(item.key, { status: "uploading" });
        const data = new FormData();
        data.append("file", renamedFile(item.file, item.name));
        try {
          await uploadFileApi(data);
          patchItem(item.key, { status: "done" });
          return true;
        } catch {
          patchItem(item.key, { status: "error" });
          return false;
        }
      }),
    );
    setUploading(false);
    if (results.some(Boolean)) onFinished();
    // Failed rows stay in the list so the user can retry or remove them.
    if (results.every(Boolean)) {
      setItems([]);
      onClose();
    }
  };

  const statusTag = (status: UploadItemStatus) => {
    const map: Record<UploadItemStatus, { color: string; label: string }> = {
      pending: { color: "default", label: t("system.content.uploadStatusPending") },
      uploading: { color: "processing", label: t("system.content.uploadStatusUploading") },
      done: { color: "success", label: t("system.content.uploadStatusDone") },
      error: { color: "error", label: t("system.content.uploadStatusError") },
    };
    return <Tag color={map[status].color}>{map[status].label}</Tag>;
  };

  return (
    <Modal
      destroyOnHidden
      footer={
        <>
          <Button
            disabled={uploading}
            onClick={() => {
              setItems([]);
              onClose();
            }}
          >
            {t("common.cancel")}
          </Button>
          <Button
            disabled={uploading || !pendingItems.length}
            loading={uploading}
            onClick={() => void confirmUpload()}
            type="primary"
          >
            {t("system.content.confirmUpload")}
          </Button>
        </>
      }
      open={open}
      title={t("system.content.uploadFile")}
      onCancel={() => {
        if (uploading) return;
        setItems([]);
        onClose();
      }}
    >
      <div
        aria-label={t("system.content.uploadFile")}
        onClick={() => inputRef.current?.click()}
        onDragEnd={() => setDragging(false)}
        onDragLeave={() => setDragging(false)}
        onDragOver={(event) => {
          event.preventDefault();
          setDragging(true);
        }}
        onDrop={(event) => {
          event.preventDefault();
          setDragging(false);
          addFiles(Array.from(event.dataTransfer.files || []));
        }}
        style={{
          border: `1px dashed ${
            dragging
              ? "var(--ant-color-primary, #1677ff)"
              : "var(--ant-color-border, #d9d9d9)"
          }`,
          borderRadius: "var(--ant-border-radius-lg, 8px)",
          background: dragging
            ? "var(--ant-color-primary-bg, #e6f4ff)"
            : "var(--ant-color-fill-quaternary, #fafafa)",
          padding: "32px 16px",
          textAlign: "center",
          cursor: "pointer",
        }}
      >
        <CloudUpload
          size={40}
          style={{ color: "var(--ant-color-text-secondary, #666)" }}
        />
        <div style={{ marginTop: 8, fontWeight: 600 }}>
          {t("system.content.dropHint")}
        </div>
        <div style={{ color: "var(--ant-color-text-tertiary, #999)" }}>
          {t("system.content.dropSubHint")}
        </div>
        <input
          multiple
          ref={inputRef}
          style={{ display: "none" }}
          type="file"
          onChange={(event) => {
            addFiles(Array.from(event.target.files || []));
            event.target.value = "";
          }}
        />
      </div>
      {items.length > 0 ? (
        <div
          style={{
            marginTop: 12,
            maxHeight: 240,
            overflowY: "auto",
            display: "flex",
            flexDirection: "column",
            gap: 8,
          }}
        >
          {items.map((item) => (
            <div
              key={item.key}
              style={{ display: "flex", alignItems: "center", gap: 8 }}
            >
              <Input
                aria-label={t("system.content.renamePlaceholder")}
                disabled={item.status === "uploading" || item.status === "done"}
                size="small"
                value={item.name}
                onChange={(event) => patchItem(item.key, { name: event.target.value })}
                onBlur={(event) => {
                  const name = event.target.value.trim();
                  patchItem(item.key, { name: name || item.file.name });
                }}
              />
              {statusTag(item.status)}
              <Button
                aria-label={t("common.delete")}
                danger
                disabled={item.status === "uploading"}
                icon={<Trash2 size={14} />}
                size="small"
                type="text"
                onClick={() => setItems((previous) => previous.filter((row) => row.key !== item.key))}
              />
            </div>
          ))}
        </div>
      ) : null}
    </Modal>
  );
}
