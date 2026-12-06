import { useCallback, useEffect, useState } from "react";
import {
  Button,
  Form,
  Input,
  InputNumber,
  Modal,
  Popover,
  Segmented,
  Select,
  Space,
  Switch,
  Tag,
  Tooltip,
  Typography,
  message,
} from "antd";
import { CalendarClock, Info, Pencil, Play, Plus, ScrollText, Trash2 } from "lucide-react";
import { useNavigate, useSearchParams } from "react-router-dom";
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

const JOB_LOG_PATH = "/operations/job-logs";

const CRON_PRESETS = [
  { labelKey: "system.tools.cronEveryMinute", value: "* * * * *" },
  { labelKey: "system.tools.cronEveryFiveMinutes", value: "*/5 * * * *" },
  { labelKey: "system.tools.cronHourly", value: "0 * * * *" },
  { labelKey: "system.tools.cronDaily", value: "0 3 * * *" },
  { labelKey: "system.tools.cronWeekly", value: "0 3 * * 0" },
  { labelKey: "system.tools.cronMonthly", value: "0 3 1 * *" },
] as const;

function validCron(value: string): boolean {
  return value.trim().split(/\s+/).length === 5;
}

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
  handler?: string;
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
    handler: row ? String(row.handler ?? "") : undefined,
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
    handler: String(values.handler ?? "").trim(),
    cronExpression: values.cronExpression.trim(),
    payload: JSON.parse(values.payload) as Record<string, unknown>,
    timeoutSeconds: Number(values.timeoutSeconds),
    maxRetries: Number(values.maxRetries),
    status: Number(values.status),
  };
}

type CronPartKey = "minute" | "hour" | "day" | "month" | "weekday";
type CronMode = "any" | "range" | "interval" | "specific" | "last" | "unspecified";
type CronEditMode = "range" | "interval" | "specific";

interface CronPartRule {
  key: CronPartKey;
  labelKey: string;
  min: number;
  max: number;
}

// The backend uses cron.ParseStandard (5 fields), so no seconds field here.
const CRON_PART_RULES: CronPartRule[] = [
  { key: "minute", labelKey: "system.tools.cronFieldMinute", min: 0, max: 59 },
  { key: "hour", labelKey: "system.tools.cronFieldHour", min: 0, max: 23 },
  { key: "day", labelKey: "system.tools.cronFieldDay", min: 1, max: 31 },
  { key: "month", labelKey: "system.tools.cronFieldMonth", min: 1, max: 12 },
  { key: "weekday", labelKey: "system.tools.cronFieldWeekday", min: 0, max: 6 },
];

const CRON_MODE_LABELS: Record<CronEditMode, string> = {
  range: "system.tools.cronModeLabelRange",
  interval: "system.tools.cronModeLabelInterval",
  specific: "system.tools.cronModeLabelSpecific",
};

function isEditMode(mode: CronMode): mode is CronEditMode {
  return mode === "range" || mode === "interval" || mode === "specific";
}

// Stable option arrays keep the large minute dropdown from being rebuilt on every render.
const CRON_OPTIONS: Record<CronPartKey, Array<{ label: string; value: number }>> = {
  minute: Array.from({ length: 60 }, (_, index) => ({ label: String(index), value: index })),
  hour: Array.from({ length: 24 }, (_, index) => ({ label: String(index), value: index })),
  day: Array.from({ length: 31 }, (_, index) => ({ label: String(index + 1), value: index + 1 })),
  month: Array.from({ length: 12 }, (_, index) => ({ label: String(index + 1), value: index + 1 })),
  weekday: Array.from({ length: 7 }, (_, index) => ({ label: String(index), value: index })),
};

interface CronPartValue {
  mode: CronMode;
  start: number;
  end: number;
  step: number;
  values: number[];
}

function parseCronPart(raw: string | undefined, rule: CronPartRule): CronPartValue {
  const fallback: CronPartValue = {
    mode: "any",
    start: rule.min,
    end: Math.min(rule.min + 1, rule.max),
    step: 1,
    values: [],
  };
  const expression = String(raw ?? "").trim();
  if (!expression || expression === "*") return fallback;
  if (expression === "?") return { ...fallback, mode: "unspecified" };
  if (expression === "L") return { ...fallback, mode: "last" };
  const stepMatch = /^\*\/(\d+)$/.exec(expression);
  if (stepMatch) return { ...fallback, mode: "interval", step: Math.max(1, Number(stepMatch[1])) };
  const rangeMatch = /^(\d+)-(\d+)$/.exec(expression);
  if (rangeMatch) return { ...fallback, mode: "range", start: Number(rangeMatch[1]), end: Number(rangeMatch[2]) };
  const values = expression
    .split(",")
    .map((part) => Number(part.trim()))
    .filter((value) => Number.isInteger(value) && value >= rule.min && value <= rule.max);
  if (values.length > 0) return { ...fallback, mode: "specific", values };
  return fallback;
}

function formatCronPart(value: CronPartValue): string {
  switch (value.mode) {
    case "any":
      return "*";
    case "range":
      return `${value.start}-${value.end}`;
    case "interval":
      return `*/${Math.max(1, value.step)}`;
    case "specific":
      return value.values.length > 0
        ? [...value.values].sort((left, right) => left - right).join(",")
        : "*";
    case "last":
      return "L";
    case "unspecified":
      return "?";
  }
}

/** Visual cron editor with per-field tabs and type segmented control. */
function CronBuilderModal({ open, value, onClose, onConfirm }: {
  open: boolean;
  value: string;
  onClose: () => void;
  onConfirm: (value: string) => void;
}) {
  const { t } = useTranslation();
  const [draft, setDraft] = useState(value || "* * * * *");
  const [activeKey, setActiveKey] = useState<CronPartKey>("minute");
  const [modeOverride, setModeOverride] = useState<CronMode | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!open) return;
    setDraft(value || "* * * * *");
    setActiveKey("minute");
    setModeOverride(null);
    setError("");
  }, [open, value]);

  const rawParts = draft.trim().split(/\s+/);
  const activeIndex = CRON_PART_RULES.findIndex((rule) => rule.key === activeKey);
  const rule = CRON_PART_RULES[activeIndex];
  const parsedPart = parseCronPart(rawParts[activeIndex], rule);
  // An empty "specific" selection formats back to "*", so keep the chosen mode
  // in state until the user switches field or edits the expression directly.
  const mode = modeOverride ?? parsedPart.mode;
  const part = { ...parsedPart, mode };

  const updatePart = (next: CronPartValue) => {
    const parts = [...rawParts];
    while (parts.length < CRON_PART_RULES.length) parts.push("*");
    parts[activeIndex] = formatCronPart(next);
    setDraft(parts.slice(0, CRON_PART_RULES.length).join(" "));
    setError("");
  };

  const confirm = () => {
    const expression = draft.trim();
    if (!validCron(expression)) {
      setError(t("system.tools.cronInvalid"));
      return;
    }
    onConfirm(expression);
  };

  const valueControl = () => {
    if (part.mode === "any") {
      return <Input readOnly value="*" />;
    }
    if (part.mode === "range") {
      return (
        <Space>
          <InputNumber
            max={rule.max}
            min={rule.min}
            onChange={(next) => updatePart({ ...part, start: Number(next ?? rule.min) })}
            placeholder={t("system.tools.cronStartPlaceholder")}
            precision={0}
            value={part.start}
          />
          <span>-</span>
          <InputNumber
            max={rule.max}
            min={rule.min}
            onChange={(next) => updatePart({ ...part, end: Number(next ?? rule.max) })}
            placeholder={t("system.tools.cronEndPlaceholder")}
            precision={0}
            value={part.end}
          />
        </Space>
      );
    }
    if (part.mode === "interval") {
      return (
        <Space>
          <InputNumber
            max={rule.max}
            min={1}
            onChange={(next) => updatePart({ ...part, step: Math.max(1, Number(next ?? 1)) })}
            placeholder={t("system.tools.cronStepPlaceholder")}
            precision={0}
            value={part.step}
          />
          <Typography.Text type="secondary">{t("system.tools.cronStepUnit")}</Typography.Text>
        </Space>
      );
    }
    return (
      <Select
        allowClear
        mode="multiple"
        onChange={(values) => updatePart({ ...part, values: values as number[] })}
        options={CRON_OPTIONS[rule.key]}
        placeholder={t("system.tools.cronValuePlaceholder")}
        style={{ width: "100%" }}
        value={part.values}
      />
    );
  };

  const changeMode = (next: CronMode) => {
    setModeOverride(next);
    updatePart({
      ...part,
      mode: next,
      values: next === "specific" ? part.values : [],
    });
  };

  // 日/周 tab 额外提供 L 与不指定，与常规类型合并为同一行紧凑展示。
  const specialOptions: Array<{ label: string; value: CronMode }> =
    rule.key === "day"
      ? [
          { label: t("system.tools.cronTypeLastDay"), value: "last" },
          { label: t("system.tools.cronTypeUnspecified"), value: "unspecified" },
        ]
      : rule.key === "weekday"
        ? [
            { label: t("system.tools.cronTypeLastWeek"), value: "last" },
            { label: t("system.tools.cronTypeUnspecified"), value: "unspecified" },
          ]
        : [];

  return (
    <Modal
      cancelText={t("common.cancel")}
      destroyOnHidden
      okText={t("common.confirm")}
      onCancel={onClose}
      onOk={confirm}
      open={open}
      title={t("system.tools.cronCustomTitle")}
      width={560}
    >
      <div role="tablist" style={{ display: "flex", gap: 4 }}>
        {CRON_PART_RULES.map((item, index) => {
          const active = item.key === activeKey;
          return (
            <button
              aria-label={t(item.labelKey)}
              aria-selected={active}
              key={item.key}
              onClick={() => {
                setActiveKey(item.key);
                setModeOverride(null);
              }}
              role="tab"
              style={{
                background: "transparent",
                border: "none",
                borderBottom: active ? "2px solid #1677ff" : "2px solid transparent",
                color: active ? "#1677ff" : "#595959",
                cursor: "pointer",
                flex: 1,
                padding: "4px 0 8px",
                textAlign: "center",
              }}
              type="button"
            >
              <span style={{ display: "block", fontSize: 13 }}>{t(item.labelKey)}</span>
              <span style={{
                background: active ? "#1677ff" : "transparent",
                border: `1px solid ${active ? "#1677ff" : "#d9d9d9"}`,
                borderRadius: 4,
                color: active ? "#fff" : "#595959",
                display: "inline-block",
                fontFamily: "monospace",
                marginTop: 6,
                minWidth: 32,
                padding: "2px 6px",
              }}>{rawParts[index] ?? "*"}</span>
            </button>
          );
        })}
      </div>
      <div style={{ borderTop: "1px solid rgba(128,128,128,0.2)", marginTop: 4, paddingTop: 16 }}>
        <div style={{ alignItems: "center", display: "flex", flexWrap: "nowrap", gap: 12 }}>
          <span style={{ flexShrink: 0, minWidth: 52 }}>{t("system.tools.cronTypeLabel")}</span>
          <Segmented
            onChange={(next) => changeMode(next as CronMode)}
            options={[
              { label: t("system.tools.cronTypeAny"), value: "any" },
              { label: t("system.tools.cronTypeRange"), value: "range" },
              { label: t("system.tools.cronTypeInterval"), value: "interval" },
              { label: t("system.tools.cronTypeSpecific"), value: "specific" },
              ...specialOptions,
            ]}
            value={mode}
          />
        </div>
        {isEditMode(mode) && (
          <div style={{ alignItems: "flex-start", display: "flex", gap: 12, marginTop: 16 }}>
            <span style={{ minWidth: 52, paddingTop: 6 }}>{t(CRON_MODE_LABELS[mode])}</span>
            <div style={{ flex: 1 }}>{valueControl()}</div>
          </div>
        )}
        {error && <div style={{ color: "#ff4d4f", marginTop: 12 }}>{error}</div>}
      </div>
    </Modal>
  );
}

/** Cron input with a picker for common schedules and a visual custom editor. */
function CronInput({ id, value, onChange }: {
  id?: string;
  value?: string;
  onChange?: (value: string) => void;
}) {
  const { t } = useTranslation();
  const [pickerOpen, setPickerOpen] = useState(false);
  const [customOpen, setCustomOpen] = useState(false);

  const applyPreset = (expression: string) => {
    onChange?.(expression);
    setPickerOpen(false);
  };

  return (
    <>
      <Input
        id={id}
        value={value}
        placeholder={t("system.tools.cronPlaceholder")}
        suffix={
          <Popover
            content={
              <div style={{ minWidth: 248 }}>
                {CRON_PRESETS.map((preset) => (
                  <Button
                    key={preset.value}
                    type="text"
                    block
                    onClick={() => applyPreset(preset.value)}
                    style={{ display: "flex", justifyContent: "space-between", height: 32 }}
                  >
                    <span>{t(preset.labelKey)}</span>
                    <Typography.Text code>{preset.value}</Typography.Text>
                  </Button>
                ))}
                <div style={{ borderTop: "1px solid rgba(128,128,128,0.25)", marginTop: 6, paddingTop: 6 }}>
                  <Button
                    icon={<Pencil size={14} />}
                    onClick={() => {
                      setPickerOpen(false);
                      setCustomOpen(true);
                    }}
                    type="link"
                    block
                  >
                    {t("system.tools.cronCustom")}
                  </Button>
                </div>
              </div>
            }
            open={pickerOpen}
            onOpenChange={setPickerOpen}
            placement="bottomRight"
            title={t("system.tools.cronPresets")}
            trigger="click"
          >
            <Tooltip title={t("system.tools.cronHelper")}>
              <button
                aria-label={t("system.tools.cronHelper")}
                className="config-affix-icon-button"
                type="button"
              >
                <CalendarClock size={16} />
              </button>
            </Tooltip>
          </Popover>
        }
        onChange={(event) => onChange?.(event.target.value)}
      />
      <CronBuilderModal
        onClose={() => setCustomOpen(false)}
        onConfirm={(expression) => {
          onChange?.(expression);
          setCustomOpen(false);
        }}
        open={customOpen}
        value={value ?? ""}
      />
    </>
  );
}

export function JobPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [version, setVersion] = useState(0);
  const [statusUpdatingId, setStatusUpdatingId] = useState<number | null>(null);
  const [handlers, setHandlers] = useState<string[]>([]);
  const [runnerStatus, setRunnerStatus] = useState<JobRunnerStatus | null>(null);
  const [runnerLoading, setRunnerLoading] = useState(true);
  const [formOpen, setFormOpen] = useState(false);
  const [editingJob, setEditingJob] = useState<ResourceRecord | null>(null);
  const [saving, setSaving] = useState(false);
  const [form] = Form.useForm<JobFormValues>();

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
    const name = String(query.filters.name ?? query.keyword ?? "")
      .trim()
      .toLocaleLowerCase();
    const status = query.filters.status;
    const handler = query.filters.handler;
    return value.items.filter((row) => {
      if (
        name &&
        !String(row.name ?? "").toLocaleLowerCase().includes(name)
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
  const formValues = jobFormValues(editingJob);

  return (
    <>
      <DataTablePage
        title={t("system.tools.title")}
        paged={false}
        loadData={load}
        hideKeyword
        searchFilters={[
          {
            key: "name",
            label: t("system.tools.taskName"),
            type: "text",
            width: 220,
          },
          {
            key: "handler",
            label: t("system.tools.handler"),
            placeholder: t("system.tools.allHandlers"),
            type: "select",
            width: 280,
            options: handlers.map((handler) => ({ label: handler, value: handler })),
          },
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
        ]}
        columns={[
          { title: t("system.tools.taskName"), dataIndex: "name" },
          // Keep the operator's wider handler column and compact cron column.
          { title: t("system.tools.handler"), dataIndex: "handler", width: 376 },
          { title: t("system.tools.cron"), dataIndex: "cronExpression", width: 128 },
          {
            title: t("system.tools.handlerParams"),
            dataIndex: "payload",
            width: 240,
            render: (value: unknown) => {
              const text = value == null || value === ""
                ? "{}"
                : typeof value === "string"
                  ? value
                  : JSON.stringify(value);
              return (
                <Typography.Text code title={text}>
                  {text}
                </Typography.Text>
              );
            },
          },
          {
            title: t("common.status"),
            dataIndex: "status",
            width: 100,
            ellipsis: false,
            render: (value: unknown, row: ResourceRecord) => (
              <Switch
                checked={Number(value ?? 0) === 1}
                checkedChildren={t("common.enabled")}
                loading={statusUpdatingId === row.id}
                disabled={statusUpdatingId === row.id}
                unCheckedChildren={t("common.disabled")}
                onChange={(checked) => void changeStatus(row, checked)}
              />
            ),
          },
          {
            title: t("system.tools.lastRunAt"),
            dataIndex: "lastRunAt",
            width: 180,
            ellipsis: false,
            onCell: () => ({ style: { whiteSpace: "nowrap" } }),
          },
        ]}
        showAllActions
        actions={[
          {
            icon: <Play size={16} />,
            label: t("system.tools.runNow"),
            onClick: async (row, reload) => {
              await runJobApi(row.id);
              void message.success(t("system.tools.jobSubmitted"));
              await reload();
              navigate(`${JOB_LOG_PATH}?jobId=${row.id}&v=${Date.now()}`);
            },
          },
          {
            icon: <ScrollText size={16} />,
            label: t("system.tools.logs"),
            onClick: (row) => {
              navigate(`${JOB_LOG_PATH}?jobId=${row.id}&v=${Date.now()}`);
            },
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
            confirmName: (row) => String(row.name ?? ""),
            onClick: async (row, reload) => {
              await deleteJobApi(row.id);
              void message.success(t("system.tools.jobDeleted"));
              await reload();
            },
          },
        ]}
        extra={
          <Space wrap>
            <Button
              aria-label={t("system.tools.createJob")}
              title={t("system.tools.createJob")}
              type="primary"
              icon={<Plus size={16} />}
              onClick={openCreate}
            />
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
          labelCol={{ span: 6 }}
          labelWrap={false}
          layout="horizontal"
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
            <Input maxLength={128} placeholder={t("system.tools.namePlaceholder")} />
          </Form.Item>
          <Form.Item
            name="handler"
            label={t("system.tools.handler")}
            rules={[{
              required: true,
              message: t("system.tools.fieldRequired", { field: t("system.tools.handler") }),
            }]}
          >
            <Select
              options={handlers.map((handler) => ({ label: handler, value: handler }))}
              placeholder={t("system.tools.handlerPlaceholder")}
              showSearch
              optionFilterProp="label"
            />
          </Form.Item>
          <Form.Item
            name="cronExpression"
            label={t("system.tools.cron")}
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
            <CronInput />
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
            <Input.TextArea
              autoSize={{ minRows: 4, maxRows: 10 }}
              placeholder={t("system.tools.payloadPlaceholder")}
            />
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
            <InputNumber
              suffix={t("system.tools.timeoutUnit")}
              min={1}
              max={3600}
              placeholder={t("system.tools.timeoutPlaceholder")}
              precision={0}
              style={{ width: "100%" }}
            />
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
            <InputNumber
              min={0}
              max={10}
              placeholder={t("system.tools.retriesPlaceholder")}
              precision={0}
              style={{ width: "100%" }}
            />
          </Form.Item>
          <Form.Item
            name="status"
            label={t("common.status")}
            valuePropName="checked"
            getValueFromEvent={(checked: boolean) => (checked ? 1 : 0)}
            getValueProps={(value: number) => ({ checked: Number(value) === 1 })}
            rules={[{ required: true }]}
          >
            <Switch
              checkedChildren={t("common.enabled")}
              unCheckedChildren={t("common.disabled")}
            />
          </Form.Item>
        </Form>
      </FormDrawer>
    </>
  );
}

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
  if (!text) return null;
  return (
    <Typography.Text
      copyable={{ text }}
      title={text}
      style={{
        display: "block",
        maxWidth: "100%",
        whiteSpace: "nowrap",
        overflow: "hidden",
        textOverflow: "ellipsis",
      }}
    >
      {text}
    </Typography.Text>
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
          placeholder: t("system.tools.allStatuses"),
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
              <Typography.Text code title={text}>
                {text}
              </Typography.Text>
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
