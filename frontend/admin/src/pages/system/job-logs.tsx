import { useCallback, useEffect, useState } from "react";
import {
  Space,
  Tag,
  Tooltip,
  Typography,
} from "antd";
import { Info } from "lucide-react";
import { useSearchParams } from "react-router-dom";
import { useTranslation } from "react-i18next";
import {
  listJobLogsApi,
  listJobsApi,
  type ResourceRecord,
} from "@/api/system";
import {
  DataTablePage,
  type DataTableQuery,
} from "@/components/DataTablePage";
import { TableEllipsisTip } from "@/components/TableEllipsisTip";

export function JobLogPage() {
  const [searchParams] = useSearchParams();
  const jobId = Number(searchParams.get("jobId") ?? "");
  const refreshKey = Number(searchParams.get("v") ?? 0) || 0;
  const [job, setJob] = useState<ResourceRecord | null>(null);

  useEffect(() => {
    if (!Number.isFinite(jobId) || jobId <= 0) {
      setJob(null);
      return;
    }
    let active = true;
    // Job pages are platform-only: both /api/system/jobs and the log route are
    // Platform-gated, so this lookup runs with the same caller the log list
    // already requires. A failure only leaves the heading generic.
    void listJobsApi()
      .then((value) => {
        if (!active) return;
        setJob(value.items.find((item) => Number(item.id) === jobId) ?? null);
      })
      .catch(() => {
        if (active) setJob(null);
      });
    return () => {
      active = false;
    };
  }, [jobId, refreshKey]);

  if (!Number.isFinite(jobId) || jobId <= 0) return null;
  return (
    <JobLogList
      id={jobId}
      name={String(job?.name ?? "")}
      handler={String(job?.handler ?? "")}
      payload={job?.payload ?? null}
      refreshKey={refreshKey}
    />
  );
}

function durationMs(row: ResourceRecord): string {
  const started = row.startedAt ? new Date(String(row.startedAt)).getTime() : Number.NaN;
  const finished = row.finishedAt ? new Date(String(row.finishedAt)).getTime() : Number.NaN;
  if (!Number.isFinite(started) || !Number.isFinite(finished)) return "—";
  return String(finished - started);
}

function LogOutput({ value }: { value: unknown }) {
  const text = value == null
    ? ""
    : typeof value === "object"
      ? JSON.stringify(value)
      : String(value);
  if (!text) return "—";
  return (
    <TableEllipsisTip title={text}>
      <Typography.Text copyable={{ text }}>{text}</Typography.Text>
    </TableEllipsisTip>
  );
}

const logNowrapCell = () => ({ style: { whiteSpace: "nowrap" as const } });

function JobLogList({ id, name, handler, payload, refreshKey }: {
  id: number;
  name: string;
  handler: string;
  payload?: unknown;
  refreshKey: number;
}) {
  const { t } = useTranslation();
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const timer = window.setInterval(() => setTick((value) => value + 1), 3000);
    return () => window.clearInterval(timer);
  }, []);
  // The heading names the job twice over: the label is what an operator
  // recognises, the handler is what they match against the runner's output.
  // Both may still be loading, in which case the plain page title stands in.
  const jobSubject = name && handler ? `${name} (${handler})` : name;
  const load = useCallback(
    (q: DataTableQuery) => {
      const params: Record<string, unknown> = { page: q.page, pageSize: q.pageSize };
      const status = q.filters.status;
      if (status !== undefined && status !== null && status !== "") {
        params.success = status;
      }
      const from = q.filters.startedAtFrom;
      const to = q.filters.startedAtTo;
      if (from !== undefined && from !== null && from !== "") params.startedAtFrom = from;
      if (to !== undefined && to !== null && to !== "") params.startedAtTo = to;
      return listJobLogsApi(id, params);
    },
    [id, refreshKey, tick],
  );
  return (
    <DataTablePage
      title={name || t("system.tools.logs")}
      listTitle={jobSubject ? t("system.tools.logListTitle", { job: jobSubject }) : undefined}
      hideKeyword
      loadData={load}
      searchFilters={[
        {
          key: "status",
          label: t("system.tools.executionStatus"),
          type: "select",
          options: [
            { label: t("common.success"), value: "true" },
            { label: t("common.failed"), value: "false" },
            { label: t("system.tools.running"), value: "running" },
          ],
        },
        {
          key: "startedAt",
          label: t("system.tools.executionTimeRange"),
          placeholder: t("system.tools.executionTime"),
          type: "dateRange",
          rangeKeys: ["startedAtFrom", "startedAtTo"],
          width: 260,
        },
      ]}
      columns={[
        {
          title: t("system.tools.triggerType"),
          dataIndex: "triggerType",
          ellipsis: false,
          onHeaderCell: logNowrapCell,
          onCell: logNowrapCell,
          render: (value: unknown) =>
            String(value) === "manual"
              ? t("system.tools.triggerManual")
              : t("system.tools.triggerScheduled"),
        },
        {
          title: t("system.tools.handlerParams"),
          key: "handlerParams",
          ellipsis: false,
          onHeaderCell: logNowrapCell,
          onCell: logNowrapCell,
          render: () => {
            const text = payload == null || payload === "" ? "{}" : JSON.stringify(payload);
            return (
              <TableEllipsisTip title={text}>
                <Typography.Text code>{text}</Typography.Text>
              </TableEllipsisTip>
            );
          },
        },
        {
          title: t("common.status"),
          dataIndex: "success",
          ellipsis: false,
          onHeaderCell: logNowrapCell,
          onCell: logNowrapCell,
          render: (value: unknown, row: ResourceRecord) => {
            const tag = value === true ? (
              <Tag color="success">{t("common.success")}</Tag>
            ) : value === false ? (
              <Tag color="error">{t("common.failed")}</Tag>
            ) : (
              <Tag color="processing">{t("system.tools.running")}</Tag>
            );
            if (value !== false) return tag;
            return (
              <Space size={4}>
                {tag}
                <Tooltip title={String(row.errorMessage ?? "") || "—"}>
                  <Info size={14} aria-label={t("system.tools.error")} />
                </Tooltip>
              </Space>
            );
          },
        },
        {
          title: t("system.tools.attempt"),
          dataIndex: "attempt",
          ellipsis: false,
          onHeaderCell: logNowrapCell,
          onCell: logNowrapCell,
        },
        {
          title: t("system.tools.startedAt"),
          dataIndex: "startedAt",
          width: 220,
          ellipsis: false,
          onHeaderCell: logNowrapCell,
          onCell: logNowrapCell,
        },
        {
          title: t("system.tools.finishedAt"),
          dataIndex: "finishedAt",
          width: 220,
          ellipsis: false,
          onHeaderCell: logNowrapCell,
          onCell: logNowrapCell,
        },
        {
          title: t("system.tools.duration"),
          key: "durationMs",
          ellipsis: false,
          onHeaderCell: logNowrapCell,
          onCell: logNowrapCell,
          render: (_: unknown, row: ResourceRecord) => durationMs(row),
        },
        {
          title: t("system.tools.output"),
          dataIndex: "output",
          ellipsis: false,
          onHeaderCell: logNowrapCell,
          render: (value: unknown) => <LogOutput value={value} />,
        },
      ]}
    />
  );
}
