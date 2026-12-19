import { useCallback, useState } from "react";
import {
  Button,
  Drawer,
  Modal,
  Tag,
  Tooltip,
  message,
} from "antd";
import {
  Copy,
  Download,
  ListTree,
  Trash2,
  Upload as UploadIcon,
} from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  deleteFileApi,
  downloadFileApi,
  getFileDetailApi,
  getUploadLimitApi,
  listFilesApi,
  storageFileContentUrl,
  toAbsoluteHttpUrl,
  type ResourceRecord,
} from "@/api/system";
import {
  DataTablePage,
  type DataTableQuery,
} from "@/components/DataTablePage";
import { FilePreviewCell } from "@/components/FilePreviewCell";
import { FilePreviewOverlay } from "@/components/FilePreviewOverlay";
import { FileUploadModal } from "@/components/FileUploadModal";
import { displayText } from "@/utils/display";
import { fileTypeLabel } from "@/utils/file-type";
import { formatFileSize } from "@/utils/format-file-size";

export function FilePage() {
  const { t } = useTranslation();
  const [reloadKey, setReloadKey] = useState(0);
  const [uploadOpen, setUploadOpen] = useState(false);
  // Effective ceiling from the server; the modal falls back to a default while
  // this is undefined (fetch pending or failed).
  const [uploadLimitMb, setUploadLimitMb] = useState<number | undefined>();
  const [previewFile, setPreviewFile] = useState<ResourceRecord | null>(null);
  const reload = useCallback(() => setReloadKey((k) => k + 1), []);
  const load = useCallback(
    (q: DataTableQuery) => {
      const { createdFrom, createdTo } = q.filters as {
        createdFrom?: string;
        createdTo?: string;
      };
      return listFilesApi({
        keyword: q.keyword,
        page: q.page,
        pageSize: q.pageSize,
        createdFrom,
        createdTo,
        reloadKey,
      });
    },
    [reloadKey],
  );
  const batchDelete = (keys: number[], clear: () => void) => {
    Modal.confirm({
      title: t("system.content.batchDelete"),
      content: t("system.content.batchDeleteConfirm", { count: keys.length }),
      okButtonProps: { danger: true },
      okText: t("common.confirm"),
      cancelText: t("common.cancel"),
      onOk: async () => {
        const results = await Promise.allSettled(
          keys.map((id) => deleteFileApi(id)),
        );
        const removed = results.filter((r) => r.status === "fulfilled").length;
        void message.success(
          t("system.content.batchDeleteResult", { count: removed }),
        );
        clear();
        reload();
      },
    });
  };
  const columns = [
    {
      title: t("common.preview"),
      dataIndex: "preview",
      width: 72,
      ellipsis: false,
      render: (_value: unknown, row: ResourceRecord) => (
        <FilePreviewCell row={row} onPreview={setPreviewFile} />
      ),
    },
    {
      title: t("system.content.fileName"),
      dataIndex: "originalName",
      width: 400,
      render: (_value: unknown, row: ResourceRecord) =>
        String(row.originalName ?? row.name ?? ""),
    },
    {
      title: t("system.content.size"),
      dataIndex: "size",
      render: (value: unknown) => formatFileSize(value),
    },
    {
      title: t("common.type"),
      dataIndex: "mimeType",
      render: (_value: unknown, row: ResourceRecord) => {
        const label = fileTypeLabel(row, t);
        const rawMime = String(row.mimeType ?? "").trim();
        return rawMime ? <Tooltip title={rawMime}>{label}</Tooltip> : label;
      },
    },
    { title: t("system.content.storageLocation"), dataIndex: "storageName" },
    { title: t("system.content.uploader"), dataIndex: "uploaderName" },
    // UploadedAt is the real ingest time; createdAt is only the metadata row's
    // insert time. Data timestamps are formatted by normalizeListColumns, and
    // the width + nowrap keep the full "yyyy-MM-dd HH:mm:ss" visible.
    {
      title: t("system.content.uploadedAt"),
      dataIndex: "uploadedAt",
      width: 180,
      ellipsis: false,
      onCell: () => ({ style: { whiteSpace: "nowrap" as const } }),
    },
  ];
  const actions = [
    {
      icon: <Copy size={16} />,
      label: t("system.content.copyLink"),
      onClick: async (row: ResourceRecord) => {
        const link = String(row.accessType) === "public"
          ? storageFileContentUrl(row.id)
          : toAbsoluteHttpUrl(`/api/system/files/${row.id}/download`);
        try {
          await navigator.clipboard.writeText(link);
          void message.success(t("system.content.linkCopied"));
        } catch {
          void message.error(t("system.content.linkCopyFailed"));
        }
      },
    },
    {
      icon: <Download size={16} />,
      label: t("system.content.download"),
      onClick: (row: ResourceRecord) =>
        downloadFileApi(
          row.id,
          String(row.originalName || row.name || "download"),
        ),
    },
    {
      icon: <Trash2 size={16} />,
      label: t("common.delete"),
      danger: true,
      confirmName: (row: ResourceRecord) =>
        String(row.originalName ?? row.name ?? ""),
      onClick: async (
        row: ResourceRecord,
        reloadTable: () => Promise<void>,
      ) => {
        await deleteFileApi(row.id);
        void message.success(t("system.content.deleted"));
        await reloadTable();
      },
    },
  ];
  return (
    <>
      <DataTablePage
        keywordPlaceholder={t("system.content.fileName")}
        searchFilters={[
          {
            key: "uploadedAt",
            label: t("system.content.uploadedAt"),
            type: "dateRange",
            rangeKeys: ["createdFrom", "createdTo"],
            width: 260,
          },
        ]}
        title={t("system.content.fileTitle")}
        loadData={load}
        columns={columns}
        actions={actions}
        showAllActions
        selectable
        selectionActions={({ selectedKeys, clear }) => (
          <Tooltip title={t("system.content.batchDelete")}>
            <Button
              aria-label={t("system.content.batchDelete")}
              danger
              disabled={selectedKeys.length === 0}
              icon={<Trash2 size={16} />}
              onClick={() => batchDelete(selectedKeys, clear)}
            />
          </Tooltip>
        )}
        extra={
          <Button
            aria-label={t("system.content.uploadFile")}
            title={t("system.content.uploadFile")}
            type="primary"
            icon={<UploadIcon size={16} />}
            onClick={() => {
              // Fetch the live limit on open so the hint always matches the
              // size the server will actually accept after config changes.
              void getUploadLimitApi()
                .then((result) => setUploadLimitMb(result.maxFileSizeMb))
                .catch(() => {
                  /* keep the modal's default on failure */
                });
              setUploadOpen(true);
            }}
          />
        }
      />
      <FileUploadModal
        maxFileSizeMb={uploadLimitMb}
        open={uploadOpen}
        onClose={() => setUploadOpen(false)}
        onFinished={reload}
      />
      <FilePreviewOverlay
        file={previewFile}
        onClose={() => setPreviewFile(null)}
      />
    </>
  );
}
export function FileReferencesPage() {
  const { t } = useTranslation();
  const [current, setCurrent] = useState<{
    file: ResourceRecord;
    references: ResourceRecord[];
  } | null>(null);
  const load = useCallback(
    (q: DataTableQuery) =>
      listFilesApi({
        keyword: q.keyword,
        page: q.page,
        pageSize: q.pageSize,
        status: "ready",
      }),
    [],
  );
  const columns = [
    { title: t("system.content.fileName"), dataIndex: "originalName" },
    {
      title: t("system.content.referenceCount"),
      dataIndex: "referenceCount",
    },
    { title: t("system.content.uploader"), dataIndex: "uploaderName" },
    { title: t("system.content.time"), dataIndex: "createdAt" },
  ];
  const actions = [
    {
      icon: <ListTree size={16} />,
      label: t("system.content.viewReferences"),
      onClick: async (row: ResourceRecord) => {
        setCurrent(await getFileDetailApi(row.id));
      },
    },
  ];
  return (
    <>
      <DataTablePage
        title={t("system.content.referencesTitle")}
        loadData={load}
        columns={columns}
        actions={actions}
      />
      <Drawer
        open={!!current}
        title={String(
          current?.file?.originalName || t("system.content.referenceDetail"),
        )}
        size={640}
        onClose={() => setCurrent(null)}
      >
        {(current?.references ?? []).map((ref) => (
          <div key={String(ref.id)}>
            <Tag>{displayText(ref.businessType)}</Tag>
            {displayText(ref.businessId)} · {displayText(ref.fieldName)}
          </div>
        ))}
        {(current?.references ?? []).length === 0 && (
          <div>{t("system.content.noReferences")}</div>
        )}
      </Drawer>
    </>
  );
}
