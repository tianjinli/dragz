import { useCallback, useEffect, useState } from "react";
import {
  Button,
  Descriptions,
  Drawer,
  Form,
  Input,
  InputNumber,
  Select,
  Space,
  Switch,
  Tag,
  Typography,
  message,
} from "antd";
import { Pencil, Play, Plus, ScrollText, Trash2 } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  createJobApi,
  deleteJobApi,
  getJobRunnerStatusApi,
  listJobLogsApi,
  listJobsApi,
  runJobApi,
  updateJobApi,
  type JobRunnerStatus,
  type ResourceRecord,
} from "@/api/system";
import {
  DataTablePage,
  type DataTableQuery,
} from "@/components/DataTablePage";
import { FormDrawer } from "@/components/FormDrawer";
import { SCROLL_TO_FIRST_ERROR } from "@/constants/forms";

const JOB_CODE_PATTERN = /^[a-z][a-z0-9_.-]{2,127}$/;

const PLATFORM_HANDLERS = new Set([
  "notice.notify_due",
  "outbox.publish",
  "billing.reconcile_subscriptions",
  "tenant.purge_due",
]);

interface QueueCounts {
  pending: number;
  active: number;
  retry: number;
}

function queueCounts(queues: JobRunnerStatus["queues"] | undefined, name: string): QueueCounts {
  const found = queues?.find((queue) => queue.name === name);
  return {
    pending: Number(found?.pending ?? 0),
    active: Number(found?.active ?? 0),
    retry: Number(found?.retry ?? 0),
  };
}

interface JobFormValues extends Record<string, unknown> {
  name: string;
  code: string;
  handler: string;
  cronExpression: string;
  payload: string;
  timeoutSeconds: number;
  maxRetries: number;
  status: number;
}

function payloadText(value: unknown): string {
  if (typeof value === "string") return value || "{}";
  return JSON.stringify(value ?? {}, null, 2) || "{}";
}

function jobFormValues(row?: ResourceRecord | null): JobFormValues {
  return {
    name: String(row?.name ?? ""),
    code: String(row?.code ?? ""),
    handler: String(row?.handler ?? ""),
    cronExpression: String(row?.cronExpression ?? ""),
    payload: payloadText(row?.payload),
    timeoutSeconds: Number(row?.timeoutSeconds ?? 60),
    maxRetries: Number(row?.maxRetries ?? 1),
    status: Number(row?.status ?? 1),
  };
}

function jobSaveData(values: JobFormValues) {
  return {
    name: values.name.trim(),
    code: values.code.trim(),
    handler: values.handler.trim(),
    cronExpression: values.cronExpression.trim(),
    payload: JSON.parse(values.payload) as Record<string, unknown>,
    timeoutSeconds: Number(values.timeoutSeconds),
    maxRetries: Number(values.maxRetries),
    status: Number(values.status),
  };
}

export function JobPage() {
  const { t } = useTranslation();
  const [job, setJob] = useState<ResourceRecord | null>(null);
  const [version, setVersion] = useState(0);
  const [logRefreshKey, setLogRefreshKey] = useState(0);
  const [statusUpdatingId, setStatusUpdatingId] = useState<number | null>(null);
  const [handlers, setHandlers] = useState<string[]>([]);
  const [runnerStatus, setRunnerStatus] = useState<JobRunnerStatus | null>(null);
  const [runnerLoading, setRunnerLoading] = useState(true);
  const [formOpen, setFormOpen] = useState(false);
  const [editingJob, setEditingJob] = useState<ResourceRecord | null>(null);
  const [saving, setSaving] = useState(false);
  const [form] = Form.useForm<JobFormValues>();
  const selectedHandler = Form.useWatch("handler", form);

  useEffect(() => {
    let active = true;
    const refreshRunner = async () => {
      try {
        const status = await getJobRunnerStatusApi();
        if (active) setRunnerStatus(status);
      } catch {
        if (active) setRunnerStatus(null);
      } finally {
        if (active) setRunnerLoading(false);
      }
    };
    void refreshRunner();
    const timer = window.setInterval(() => void refreshRunner(), 10000);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, []);

  const load = useCallback(async (query: DataTableQuery) => {
    const value = await listJobsApi();
    const nextHandlers = value.handlers ?? [];
    setHandlers((current) =>
      current.length === nextHandlers.length &&
      current.every((handler, index) => handler === nextHandlers[index])
        ? current
        : nextHandlers,
    );
    const keyword = query.keyword.trim().toLocaleLowerCase();
    const status = query.filters.status;
    const handler = query.filters.handler;
    return value.items.filter((row) => {
      if (
        keyword &&
        ![row.name, row.code, row.handler, row.cronExpression].some((field) =>
          String(field ?? "").toLocaleLowerCase().includes(keyword),
        )
      ) {
        return false;
      }
      if (status !== undefined && status !== null && status !== "" &&
        String(row.status) !== String(status)) {
        return false;
      }
      if (handler !== undefined && handler !== null && handler !== "" &&
        String(row.handler) !== String(handler)) {
        return false;
      }
      return true;
    });
  }, [version]);

  const openCreate = () => {
    setEditingJob(null);
    setFormOpen(true);
  };
  const openEdit = (row: ResourceRecord) => {
    setEditingJob(row);
    setFormOpen(true);
  };
  const closeForm = () => {
    setFormOpen(false);
    setEditingJob(null);
  };
  const save = async (values: JobFormValues) => {
    setSaving(true);
    try {
      const data = jobSaveData(values);
      if (editingJob) await updateJobApi(editingJob.id, data);
      else await createJobApi(data);
      void message.success(t("system.tools.jobSaved"));
      closeForm();
      setVersion((value) => value + 1);
    } catch {
      void message.error(t("system.tools.jobSaveFailed"));
    } finally {
      setSaving(false);
    }
  };
  const changeStatus = useCallback(async (row: ResourceRecord, checked: boolean) => {
    setStatusUpdatingId(row.id);
    try {
      await updateJobApi(row.id, jobSaveData({
        ...jobFormValues(row),
        status: checked ? 1 : 0,
      }));
      void message.success(checked ? t("system.tools.jobEnabled") : t("system.tools.jobDisabled"));
      setVersion((v) => v + 1);
    } catch {
      void message.error(t("system.tools.statusUpdateFailed"));
    } finally {
      setStatusUpdatingId(null);
    }
  }, [t]);

  const platformQueue = queueCounts(runnerStatus?.queues, "platform");
  const tenantQueue = queueCounts(runnerStatus?.queues, "default");
  const formValues = jobFormValues(editingJob);

  return (
    <>
      <DataTablePage
        title={t("system.tools.title")}
        paged={false}
        loadData={load}
        searchFilters={[
          {
            key: "status",
            label: t("common.status"),
            placeholder: t("system.tools.allStatuses"),
            type: "select",
            options: [
              { label: t("common.enabled"), value: 1 },
              { label: t("common.disabled"), value: 0 },
            ],
          },
          {
            key: "handler",
            label: t("system.tools.handler"),
            placeholder: t("system.tools.allHandlers"),
            type: "select",
            width: 280,
            options: handlers.map((handler) => ({ label: handler, value: handler })),
          },
        ]}
        columns={[
          { title: t("system.tools.taskName"), dataIndex: "name" },
          { title: t("system.tools.taskCode"), dataIndex: "code", width: 180 },
          // Keep the operator's wider handler column and compact cron column.
          { title: t("system.tools.handler"), dataIndex: "handler", width: 376 },
          { title: t("system.tools.cron"), dataIndex: "cronExpression", width: 128 },
          {
            title: t("common.status"),
            dataIndex: "status",
            width: 80,
            ellipsis: false,
            render: (value: unknown, row: ResourceRecord) => (
              <Switch
                checked={Number(value ?? 0) === 1}
                loading={statusUpdatingId === row.id}
                disabled={statusUpdatingId === row.id}
                onChange={(checked) => void changeStatus(row, checked)}
              />
            ),
          },
          { title: t("system.tools.lastRunAt"), dataIndex: "lastRunAt" },
          {
            title: t("system.tools.timeoutRetry"),
            key: "timeoutRetry",
            width: 220,
            render: (_: unknown, row: ResourceRecord) => t(
              "system.tools.timeoutRetryValue",
              {
                timeout: Number(row.timeoutSeconds ?? 60),
                retries: Number(row.maxRetries ?? 1),
              },
            ),
          },
          { title: t("system.tools.nextRunAt"), dataIndex: "nextRunAt" },
        ]}
        actions={[
          {
            icon: <Play size={16} />,
            label: t("system.tools.runNow"),
            onClick: async (row, reload) => {
              await runJobApi(row.id);
              void message.success(t("system.tools.jobSubmitted"));
              await reload();
              setLogRefreshKey((key) => key + 1);
              setJob(row);
            },
          },
          {
            icon: <ScrollText size={16} />,
            label: t("system.tools.logs"),
            onClick: (row) => setJob(row),
          },
          {
            icon: <Pencil size={16} />,
            label: t("common.edit"),
            onClick: (row) => openEdit(row),
          },
          {
            icon: <Trash2 size={16} />,
            label: t("common.delete"),
            danger: true,
            onClick: async (row, reload) => {
              await deleteJobApi(row.id);
              void message.success(t("system.tools.jobDeleted"));
              if (job?.id === row.id) setJob(null);
              await reload();
            },
          },
        ]}
        extra={
          <Space wrap>
            <Button type="primary" icon={<Plus size={16} />} onClick={openCreate}>
              {t("system.tools.createJob")}
            </Button>
            <Tag color={runnerStatus?.available ? "success" : "default"}>
              {runnerLoading
                ? t("common.loading")
                : runnerStatus?.available
                  ? t("system.tools.runnerOnline")
                  : t("system.tools.runnerOffline")}
              {" · "}
              {t("system.tools.workerCount", { count: runnerStatus?.workers ?? 0 })}
            </Tag>
            <Tag>
              {t("system.tools.platformQueue")}
              {" · "}
              {t("system.tools.pendingCount", { count: platformQueue.pending })}
              {" / "}
              {t("system.tools.activeCount", { count: platformQueue.active })}
              {" / "}
              {t("system.tools.retryCount", { count: platformQueue.retry })}
            </Tag>
            <Tag>
              {t("system.tools.tenantQueue")}
              {" · "}
              {t("system.tools.pendingCount", { count: tenantQueue.pending })}
              {" / "}
              {t("system.tools.activeCount", { count: tenantQueue.active })}
              {" / "}
              {t("system.tools.retryCount", { count: tenantQueue.retry })}
            </Tag>
          </Space>
        }
      />
      <FormDrawer
        confirmLoading={saving}
        form={form}
        initialValues={formValues}
        onClose={closeForm}
        onOk={() => form.submit()}
        open={formOpen}
        title={editingJob
          ? t("system.tools.editJob")
          : t("system.tools.createJob")}
        width={640}
      >
        <Form<JobFormValues>
          key={formOpen ? editingJob ? `edit-${editingJob.id}` : "create" : "closed"}
          form={form}
          initialValues={formValues}
          layout="vertical"
          onFinish={(values) => void save(values)}
          preserve={false}
          scrollToFirstError={SCROLL_TO_FIRST_ERROR}
        >
          <Form.Item
            name="name"
            label={t("system.tools.taskName")}
            rules={[
              {
                required: true,
                whitespace: true,
                message: t("system.tools.fieldRequired", { field: t("system.tools.taskName") }),
              },
              { max: 128, message: t("system.tools.nameTooLong") },
            ]}
          >
            <Input maxLength={128} />
          </Form.Item>
          <Form.Item
            name="code"
            label={t("system.tools.taskCode")}
            extra={editingJob ? t("system.tools.codeReadonly") : undefined}
            rules={[
              {
                required: true,
                whitespace: true,
                message: t("system.tools.fieldRequired", { field: t("system.tools.taskCode") }),
              },
              {
                pattern: JOB_CODE_PATTERN,
                message: t("system.tools.codeInvalid"),
              },
            ]}
          >
            <Input maxLength={128} readOnly={!!editingJob} />
          </Form.Item>
          <Form.Item
            name="handler"
            label={t("system.tools.handler")}
            extra={PLATFORM_HANDLERS.has(String(selectedHandler ?? ""))
              ? t("system.tools.platformHandlerHint")
              : undefined}
            rules={[{
              required: true,
              message: t("system.tools.fieldRequired", { field: t("system.tools.handler") }),
            }]}
          >
            <Select
              options={handlers.map((handler) => ({ label: handler, value: handler }))}
              showSearch
              optionFilterProp="label"
            />
          </Form.Item>
          <Form.Item
            name="cronExpression"
            label={t("system.tools.cron")}
            extra={t("system.tools.cronHint")}
            rules={[
              {
                required: true,
                whitespace: true,
                message: t("system.tools.fieldRequired", { field: t("system.tools.cron") }),
              },
              {
                validator: (_, value: unknown) => {
                  if (!value || String(value).trim().split(/\s+/).length === 5) {
                    return Promise.resolve();
                  }
                  return Promise.reject(new Error(t("system.tools.cronInvalid")));
                },
              },
            ]}
          >
            <Input placeholder={t("system.tools.cronPlaceholder")} />
          </Form.Item>
          <Form.Item
            name="payload"
            label={t("system.tools.payload")}
            rules={[
              {
                required: true,
                whitespace: true,
                message: t("system.tools.fieldRequired", { field: t("system.tools.payload") }),
              },
              {
                validator: (_, value: unknown) => {
                  try {
                    const payload: unknown = JSON.parse(String(value));
                    if (payload && typeof payload === "object" && !Array.isArray(payload)) {
                      return Promise.resolve();
                    }
                  } catch {
                    // Report the same localized object-validation message below.
                  }
                  return Promise.reject(new Error(t("system.tools.payloadInvalid")));
                },
              },
            ]}
          >
            <Input.TextArea autoSize={{ minRows: 4, maxRows: 10 }} />
          </Form.Item>
          <Form.Item
            name="timeoutSeconds"
            label={t("system.tools.timeoutSeconds")}
            rules={[
              {
                required: true,
                type: "number",
                message: t("system.tools.fieldRequired", { field: t("system.tools.timeoutSeconds") }),
              },
              {
                validator: (_, value: unknown) => {
                  const timeout = Number(value);
                  return Number.isInteger(timeout) && timeout >= 1 && timeout <= 3600
                    ? Promise.resolve()
                    : Promise.reject(new Error(t("system.tools.timeoutInvalid")));
                },
              },
            ]}
          >
            <InputNumber min={1} max={3600} precision={0} style={{ width: "100%" }} />
          </Form.Item>
          <Form.Item
            name="maxRetries"
            label={t("system.tools.maxRetries")}
            rules={[
              {
                required: true,
                type: "number",
                message: t("system.tools.fieldRequired", { field: t("system.tools.maxRetries") }),
              },
              {
                validator: (_, value: unknown) => {
                  const retries = Number(value);
                  return Number.isInteger(retries) && retries >= 0 && retries <= 10
                    ? Promise.resolve()
                    : Promise.reject(new Error(t("system.tools.retriesInvalid")));
                },
              },
            ]}
          >
            <InputNumber min={0} max={10} precision={0} style={{ width: "100%" }} />
          </Form.Item>
          <Form.Item name="status" label={t("common.status")} rules={[{ required: true }]}>
            <Select options={[
              { label: t("common.enabled"), value: 1 },
              { label: t("common.disabled"), value: 0 },
            ]} />
          </Form.Item>
        </Form>
      </FormDrawer>
      <Drawer
        size={760}
        open={!!job}
        title={t("system.tools.drawerTitle", {
          name: String(job?.name || t("system.tools.jobFallback")),
        })}
        onClose={() => setJob(null)}
      >
        {job && (
          <>
            <Descriptions
              size="small"
              column={1}
              items={[
                { key: "name", label: t("system.tools.taskName"), children: String(job.name ?? "—") },
                { key: "code", label: t("system.tools.taskCode"), children: String(job.code ?? "—") },
                { key: "handler", label: t("system.tools.handler"), children: String(job.handler ?? "—") },
                { key: "cron", label: t("system.tools.cron"), children: String(job.cronExpression ?? "—") },
                {
                  key: "options",
                  label: t("system.tools.timeoutRetry"),
                  children: t("system.tools.timeoutRetryValue", {
                    timeout: Number(job.timeoutSeconds ?? 60),
                    retries: Number(job.maxRetries ?? 1),
                  }),
                },
                {
                  key: "status",
                  label: t("common.status"),
                  children: Number(job.status) === 1
                    ? t("common.enabled")
                    : t("common.disabled"),
                },
              ]}
            />
            <JobLogList id={job.id} refreshKey={logRefreshKey} />
          </>
        )}
      </Drawer>
    </>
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
  if (!text) return <Typography.Text type="secondary">—</Typography.Text>;
  return (
    <Typography.Text
      copyable={{ text }}
      style={{
        display: "block",
        maxWidth: 260,
        whiteSpace: "pre-wrap",
        wordBreak: "break-word",
        overflowWrap: "anywhere",
      }}
    >
      {text}
    </Typography.Text>
  );
}

function JobLogList({ id, refreshKey }: { id: number; refreshKey: number }) {
  const { t } = useTranslation();
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const timer = window.setInterval(() => setTick((value) => value + 1), 3000);
    return () => window.clearInterval(timer);
  }, []);
  const load = useCallback(
    (q: DataTableQuery) =>
      listJobLogsApi(id, { keyword: q.keyword, page: q.page, pageSize: q.pageSize }),
    [id, refreshKey, tick],
  );
  return (
    <DataTablePage
      title=""
      loadData={load}
      columns={[
        {
          title: t("system.tools.triggerType"),
          dataIndex: "triggerType",
          render: (value: unknown) =>
            String(value) === "manual"
              ? t("system.tools.triggerManual")
              : t("system.tools.triggerScheduled"),
        },
        {
          title: t("common.status"),
          dataIndex: "success",
          render: (value: unknown) =>
            value === true ? (
              <Tag color="success">{t("common.success")}</Tag>
            ) : value === false ? (
              <Tag color="error">{t("common.failed")}</Tag>
            ) : (
              <Tag color="processing">{t("system.tools.running")}</Tag>
            ),
        },
        { title: t("system.tools.attempt"), dataIndex: "attempt" },
        { title: t("system.tools.startedAt"), dataIndex: "startedAt" },
        { title: t("system.tools.finishedAt"), dataIndex: "finishedAt" },
        {
          title: t("system.tools.duration"),
          key: "durationMs",
          render: (_: unknown, row: ResourceRecord) => durationMs(row),
        },
        {
          title: t("system.tools.output"),
          dataIndex: "output",
          width: 240,
          render: (value: unknown) => <LogOutput value={value} />,
        },
        {
          title: t("system.tools.error"),
          dataIndex: "errorMessage",
          width: 240,
          render: (value: unknown) => <LogOutput value={value} />,
        },
      ]}
    />
  );
}
