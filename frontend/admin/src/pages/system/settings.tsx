import { ListPagePanel } from "@/components/ListPagePanel";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import {
  Button,
  Card,
  Checkbox,
  Empty,
  Form,
  Input,
  InputNumber,
  Modal,
  Popover,
  Segmented,
  Select,
  Spin,
  Switch,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  message,
} from "antd";
import dayjs from "dayjs";
import { CalendarClock, Check, Eye, Pencil, PlugZap, Plus, Save, Send, Trash2 } from "lucide-react";
import { useTranslation } from "react-i18next";
import i18n from "@/i18n";
import {
  createDictionaryItemApi,
  createDictionaryTypeApi,
  deleteDictionaryItemApi,
  deleteDictionaryTypeApi,
  listConfigsApi,
  listDictionaryItemsApi,
  listDictionaryTypesApi,
  sendTestMailApi,
  testStorageConfigApi,
  updateConfigApi,
  updateDictionaryItemApi,
  updateDictionaryTypeApi,
  type ResourceRecord,
} from "@/api/system";
import { Page } from "@/components/Page";
import { FormDrawer } from "@/components/FormDrawer";
import { FormFieldHintDisclosure, formFieldTooltip, ValidatedFormItem } from "@/components/FormItemLabel";
import { NumberStepper } from "@/components/NumberStepper";
import { ResourceCrudPage } from "@/components/ResourceCrudPage";
import { SCROLL_TO_FIRST_ERROR } from "@/constants/forms";
import { normalizeListColumns } from "@/utils/table-columns";
import {
  actionColumnWidth,
  TableActionGroup,
  type TableAction,
} from "@/components/TableActionGroup";
import { TablePanel } from "@/components/TablePanel";
import { formatDateTime } from "@/utils/format-time";

/** Config groups shown under each 配置管理 tab. */
const CONFIG_TAB_GROUPS = {
  website: ["basic", "security"],
  mail: ["mail"],
} as const;

const CONFIG_GROUP_LABELS: Record<string, string> = {
  basic: "system.settings.config.groups.basic",
  security: "system.settings.config.groups.security",
  mail: "system.settings.config.groups.mail",
};

/** Unit suffix after numeric inputs, matching the settings form mock. */
const CONFIG_UNITS: Record<string, string> = {
  "security.login.maxAttempts": "system.settings.config.units.times",
  "security.login.lockMinutes": "system.settings.config.units.minutes",
  "security.password.minLength": "system.settings.config.units.chars",
  "system.scheduledPurgeDays": "system.settings.config.units.days",
  "security.inviteTtlHours": "system.settings.config.units.hours",
};

/** Config keys rendered as a read-only Select (fixed enum, no free-text input). */
const CONFIG_SELECT_OPTIONS: Record<string, { labelKey: string; value: string }[]> = {
  // 0 = off; 1/2/3 = the three captcha styles.
  "security.captcha.type": [
    { labelKey: "system.settings.config.captchaTypes.off", value: "0" },
    { labelKey: "system.settings.config.captchaTypes.slide", value: "1" },
    { labelKey: "system.settings.config.captchaTypes.click", value: "2" },
    { labelKey: "system.settings.config.captchaTypes.rotate", value: "3" },
  ],
};

/** Config keys rendered as a segmented control (value is a fixed enum). */
const CONFIG_SEGMENTED_OPTIONS: Record<string, { labelKey: string; value: string }[]> = {
  // Matches platform/mailer: implicit TLS or STARTTLS upgrade. The port is
  // derived from this choice (465 / 587) when the operator switches.
  "mail.smtp.encryption": [
    { labelKey: "system.settings.config.mailEncryptions.tls", value: "tls" },
    { labelKey: "system.settings.config.mailEncryptions.starttls", value: "starttls" },
  ],
};

/** Placeholder examples for fields that need more than "please input". */
const CONFIG_PLACEHOLDERS: Record<string, string> = {
  "system.dateTimeFormat": "system.settings.config.placeholders.dateTimeFormat",
  "system.copyright": "system.settings.config.placeholders.copyright",
  "system.companyName": "system.settings.config.placeholders.companyName",
  "system.companySiteLink": "system.settings.config.placeholders.companySiteLink",
  "system.icp": "system.settings.config.placeholders.icp",
  "system.icpLink": "system.settings.config.placeholders.icpLink",
  "mail.smtp.host": "system.settings.config.mailPlaceholders.host",
  "mail.smtp.port": "system.settings.config.mailPlaceholders.port",
  "mail.smtp.username": "system.settings.config.mailPlaceholders.username",
  "mail.smtp.password": "system.settings.config.mailPlaceholders.password",
  "mail.smtp.testTo": "system.settings.config.mailPlaceholders.testTo",
};

/** Preferred field order: date-time + copyright, company pair, ICP pair. */
const CONFIG_KEY_ORDER = [
  "system.dateTimeFormat",
  "system.copyright",
  "system.companyName",
  "system.companySiteLink",
  "system.icp",
  "system.icpLink",
  "security.captcha.type",
  "security.password.minLength",
  "security.login.maxAttempts",
  "security.login.lockMinutes",
  "security.inviteTtlHours",
  "system.scheduledPurgeDays",
  "mail.smtp.encryption",
  "mail.smtp.host",
  "mail.smtp.port",
  "mail.smtp.username",
  "mail.smtp.password",
  "mail.smtp.testTo",
] as const;

/** Preset patterns offered beside the date-time format field. */
const DATE_TIME_FORMAT_PRESETS = [
  "YYYY-MM-DD HH:mm:ss",
  "YYYY/MM/DD HH:mm:ss",
  "YYYY-MM-DD HH:mm",
  "YYYY/MM/DD HH:mm",
  "DD/MM/YYYY HH:mm:ss",
  "MM/DD/YYYY HH:mm:ss",
  "YYYY-MM-DD HH:mm:ss Z",
  "YYYY/MM/DD HH:mm:ss Z",
] as const;

/** Config keys retired from the settings form; kept out of the UI even if a
 * legacy row still exists in an older database. */
const HIDDEN_CONFIG_KEYS = new Set([
  "security.captcha.enabled",
  "system.name",
  // Mail is enabled by a complete host + SMTP account; the old on/off switch,
  // invite-link origin and hand-entered sender fields are no longer exposed.
  "mail.smtp.enabled",
  "mail.invite.baseUrl",
  "mail.smtp.from",
  "mail.smtp.fromName",
]);

/** Self-explanatory fields whose backend description should not show a help icon. */
const CONFIG_NO_HELP_KEYS = new Set([
  "security.captcha.type",
  "security.login.maxAttempts",
  "security.login.lockMinutes",
  "security.password.minLength",
  "system.companyName",
  "system.companySiteLink",
  "system.copyright",
  "system.icp",
  "system.icpLink",
]);

/** Basic site fields are optional, so they do not carry the required asterisk. */
const CONFIG_NO_REQUIRED_KEYS = new Set([
  "system.dateTimeFormat",
  "system.copyright",
  "system.companyName",
  "system.companySiteLink",
  "system.icp",
  "system.icpLink",
]);

/** ICP filing fields only apply to Chinese deployments / UI locale. */
const CHINESE_ONLY_CONFIG_KEYS = new Set(["system.icp", "system.icpLink"]);

function isChineseUiLocale(language: string) {
  return language === "zh-CN" || language.startsWith("zh");
}

function sortConfigRows(rows: ResourceRecord[]) {
  const rank = new Map(CONFIG_KEY_ORDER.map((key, index) => [key, index]));
  return [...rows].sort((left, right) => {
    const leftKey = String(left.key ?? left.configKey ?? "");
    const rightKey = String(right.key ?? right.configKey ?? "");
    const leftRank = rank.get(leftKey as (typeof CONFIG_KEY_ORDER)[number]);
    const rightRank = rank.get(rightKey as (typeof CONFIG_KEY_ORDER)[number]);
    if (leftRank != null && rightRank != null) return leftRank - rightRank;
    if (leftRank != null) return -1;
    if (rightRank != null) return 1;
    return leftKey.localeCompare(rightKey);
  });
}

function configValue(row: ResourceRecord) {
  return String(row.value ?? row.configValue ?? "");
}

function configType(row: ResourceRecord) {
  return String(row.valueType ?? row.type ?? "string");
}

function isSecretConfig(row: ResourceRecord) {
  return (
    row.isSecret === true ||
    row.isSecret === 1 ||
    row.is_secret === true ||
    row.is_secret === 1 ||
    row.sensitive === true ||
    row.sensitive === 1
  );
}

function parseBooleanConfigValue(value: string) {
  return value === "true" || value === "1";
}

const dictionaryDisplayTypeKeys: Record<string, string> = {
  segmented: "system.settings.dict.displaySegmented",
  dropdown: "system.settings.dict.displayDropdown",
  checkbox: "system.settings.dict.displayCheckbox",
};

function dictionaryDisplayTypeOptions() {
  return Object.entries(dictionaryDisplayTypeKeys).map(([value, key]) => ({
    label: i18n.t(key),
    value,
  }));
}

const dictionaryColorOptions = [
  { value: "", color: "transparent", labelKey: "system.settings.dict.colorNone" },
  { value: "blue", color: "#1677ff", labelKey: "system.settings.dict.colorPrimary" },
  { value: "green", color: "#52c41a", labelKey: "system.settings.dict.colorSuccess" },
  { value: "orange", color: "#faad14", labelKey: "system.settings.dict.colorWarning" },
  { value: "red", color: "#ff4d4f", labelKey: "system.settings.dict.colorError" },
  { value: "default", color: "#8c8c8c", labelKey: "system.settings.dict.colorDefault" },
] as const;

function dictionaryColor(value: unknown) {
  const raw = String(value ?? "").toLowerCase();
  const aliases: Record<string, string> = {
    primary: "blue",
    processing: "blue",
    success: "green",
    warning: "orange",
    error: "red",
  };
  const normalized = aliases[raw] ?? raw;
  return dictionaryColorOptions.find((option) => option.value === normalized)
    ?? dictionaryColorOptions[0];
}

function dictionaryColorLabel(value: unknown) {
  return i18n.t(dictionaryColor(value).labelKey);
}

function DictionaryColorOption({ value }: { value: string }) {
  const option = dictionaryColor(value);
  return (
    <span className="dictionary-color-option">
      {option.value ? (
        <span
          className="dictionary-color-dot"
          style={{ backgroundColor: option.color }}
        />
      ) : null}
      <span>{i18n.t(option.labelKey)}</span>
    </span>
  );
}

/** Colored items keep a Tag; no-color items stay plain text (no gray box). */
function DictionaryItemLabel({
  label,
  color,
}: {
  label: string;
  color?: unknown;
}) {
  const option = dictionaryColor(color);
  if (!option.value) {
    return <span className="dictionary-label-plain">{label}</span>;
  }
  return <Tag color={option.value}>{label}</Tag>;
}

const dictionaryFormLayout = {
  labelCol: { flex: "92px" },
  wrapperCol: { flex: 1 },
};

export function DictionaryPage() {
  const { t } = useTranslation();
  const [types, setTypes] = useState<ResourceRecord[]>([]);
  const [selected, setSelected] = useState<ResourceRecord | null>(null);
  const [items, setItems] = useState<ResourceRecord[]>([]);
  const [typeOpen, setTypeOpen] = useState(false);
  const [itemOpen, setItemOpen] = useState(false);
  const [typeSaving, setTypeSaving] = useState(false);
  const [itemSaving, setItemSaving] = useState(false);
  const [statusUpdatingId, setStatusUpdatingId] = useState<number | null>(null);
  const [editingType, setEditingType] = useState<ResourceRecord | null>(null);
  const [editingItem, setEditingItem] = useState<ResourceRecord | null>(null);
  const [typeKeyword, setTypeKeyword] = useState("");
  const [previewingType, setPreviewingType] = useState<ResourceRecord | null>(null);
  const [previewItems, setPreviewItems] = useState<ResourceRecord[]>([]);
  const [previewValue, setPreviewValue] = useState<string[] | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [typeForm] = Form.useForm();
  const [itemForm] = Form.useForm();

  const loadTypes = useCallback(async () => {
    const data = await listDictionaryTypesApi({ page: 1, pageSize: 500 });
    setTypes(data);
    setSelected((current) => {
      if (!current) return data[0] ?? null;
      return data.find((item) => item.id === current.id) ?? data[0] ?? null;
    });
  }, []);
  const loadItems = useCallback(async () => {
    if (!selected) {
      setItems([]);
      return;
    }
    setItems(await listDictionaryItemsApi(selected.id));
  }, [selected]);

  useEffect(() => {
    void loadTypes();
  }, [loadTypes]);
  useEffect(() => {
    void loadItems();
  }, [loadItems]);
  useEffect(() => {
    if (!previewingType) {
      setPreviewItems([]);
      return;
    }
    if (previewingType.id === selected?.id) {
      setPreviewItems(items);
      return;
    }
    let cancelled = false;
    setPreviewLoading(true);
    void listDictionaryItemsApi(previewingType.id)
      .then((data) => {
        if (!cancelled) setPreviewItems(data);
      })
      .finally(() => {
        if (!cancelled) setPreviewLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [previewingType, selected?.id, items]);
  useEffect(() => {
    setPreviewValue(null);
  }, [previewingType?.id, previewItems]);

  const keyword = typeKeyword.trim().toLowerCase();
  const filteredTypes = types.filter((row) =>
    `${row.name ?? ""} ${row.code ?? ""}`.toLowerCase().includes(keyword),
  );
  const enabledPreviewItems = previewItems.filter(
    (row) => Number(row.status ?? 1) === 1,
  );

  const openTypeEditor = (row: ResourceRecord | null) => {
    setEditingType(row);
    setTypeOpen(true);
  };
  const openItemEditor = (row: ResourceRecord | null) => {
    setEditingItem(row);
    setItemOpen(true);
  };
  const saveType = async () => {
    let values: Record<string, unknown>;
    try {
      values = await typeForm.validateFields();
    } catch {
      // antd already marked the offending field and scrolled it into view.
      return;
    }
    const payload = {
      ...values,
      displayType: values.displayType ?? "segmented",
      status: values.status ? 1 : 0,
    };
    setTypeSaving(true);
    try {
      if (editingType) await updateDictionaryTypeApi(editingType.id, payload);
      else await createDictionaryTypeApi(payload);
      setTypeOpen(false);
      void message.success(t("common.saveSuccess"));
      await loadTypes();
    } finally {
      setTypeSaving(false);
    }
  };
  const saveItem = async () => {
    let values: Record<string, unknown>;
    try {
      values = await itemForm.validateFields();
    } catch {
      return;
    }
    const payload = {
      ...values,
      color: dictionaryColor(values.color).value,
      sort: Number(values.sort ?? 0),
      status: values.status ? 1 : 0,
      isDefault: !!values.isDefault,
    };
    if (!selected) return;
    setItemSaving(true);
    try {
      if (editingItem) await updateDictionaryItemApi(editingItem.id, payload);
      else await createDictionaryItemApi(selected.id, payload);
      setItemOpen(false);
      void message.success(t("common.saveSuccess"));
      await loadItems();
      await loadTypes();
    } finally {
      setItemSaving(false);
    }
  };
  // The backend refuses to delete a system dictionary or one that still has
  // items (409 + errors.dict.protected); the toast explains why.
  const removeType = async (row: ResourceRecord) => {
    await deleteDictionaryTypeApi(row.id);
    void message.success(t("common.deleteSuccess"));
    await loadTypes();
  };
  const changeItemStatus = async (row: ResourceRecord, checked: boolean) => {
    const next = checked ? 1 : 0;
    setStatusUpdatingId(Number(row.id));
    try {
      await updateDictionaryItemApi(row.id, {
        label: row.label ?? "",
        value: row.value ?? "",
        color: dictionaryColor(row.color).value,
        cssClass: row.cssClass ?? "",
        sort: Number(row.sort ?? 0),
        status: next,
        isDefault: !!row.isDefault,
        remark: row.remark ?? "",
      });
      setItems((current) =>
        current.map((item) => (item.id === row.id ? { ...item, status: next } : item)),
      );
      void message.success(t(checked ? "crud.enabledStatus" : "crud.disabledStatus"));
    } catch {
      // The request layer already reported the failure; the switch stays on the saved value.
    } finally {
      setStatusUpdatingId(null);
    }
  };
  const removeItem = async (row: ResourceRecord) => {
    if (selected?.isSystem) {
      void message.warning(t("system.settings.dict.systemItemProtected"));
      return;
    }
    await deleteDictionaryItemApi(row.id);
    void message.success(t("common.deleteSuccess"));
    await loadItems();
    await loadTypes();
  };

  const previewOptions = enabledPreviewItems.map((row) => {
    const label = String(row.label ?? row.value ?? "");
    return {
      label: <DictionaryItemLabel label={label} color={row.color} />,
      title: label,
      value: String(row.value ?? ""),
    };
  });
  const defaultPreviewValue = enabledPreviewItems.find((row) => row.isDefault)?.value;
  const selectedPreviewValue = previewValue ?? (
    defaultPreviewValue == null ? [] : [String(defaultPreviewValue)]
  );

  const previewControl = (() => {
    switch (String(previewingType?.displayType || "segmented")) {
      case "dropdown":
        return (
          <Select
            className="full-width"
            value={selectedPreviewValue[0]}
            onChange={(value) => setPreviewValue(value == null ? [] : [value])}
            options={previewOptions}
            optionRender={(option) => option.data.label}
            placeholder={t("common.select")}
          />
        );
      case "checkbox":
        return (
          <Checkbox.Group
            value={selectedPreviewValue}
            onChange={(values) => setPreviewValue(values.map(String))}
            options={previewOptions}
          />
        );
      default:
        return (
          <Segmented
            className="dictionary-preview-segmented"
            value={selectedPreviewValue[0]}
            onChange={(value) => setPreviewValue(value == null ? [] : [String(value)])}
            options={previewOptions}
          />
        );
    }
  })();

  return (
    <Page title={t("system.settings.dict.title")}>
      <div className="split-page dictionary-split-page">
        <Card className="split-master table-card dictionary-table-card fit-list dictionary-master-card">
          <div className="dictionary-type-toolbar">
            <Input
              allowClear
              aria-label={t("common.keyword")}
              placeholder={t("system.settings.dict.typeSearchPlaceholder")}
              value={typeKeyword}
              onChange={(event) => setTypeKeyword(event.target.value)}
            />
            <Button
              aria-label={t("common.add")}
              title={t("common.add")}
              type="primary"
              icon={<Plus size={16} />}
              onClick={() => openTypeEditor(null)}
            />
          </div>
          <div className="dictionary-type-list">
            {filteredTypes.length === 0 ? (
              <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} />
            ) : (
              filteredTypes.map((row) => {
                const actions: TableAction[] = [
                  {
                    icon: <Pencil size={16} />,
                    label: t("common.edit"),
                    onClick: () => openTypeEditor(row),
                  },
                  {
                    icon: <Eye size={16} />,
                    label: t("common.preview"),
                    onClick: () => setPreviewingType(row),
                  },
                  {
                    danger: true,
                    disabled: !!row.isSystem,
                    confirmName: String(row.name ?? row.code ?? ""),
                    icon: <Trash2 size={16} />,
                    label: t("common.delete"),
                    onClick: () => removeType(row),
                  },
                ];
                return (
                  <div
                    key={row.id}
                    className={`dictionary-type-row${row.id === selected?.id ? " is-selected" : ""}`}
                    role="button"
                    tabIndex={0}
                    onClick={() => setSelected(row)}
                    onKeyDown={(event) => {
                      if (event.key === "Enter" || event.key === " ") {
                        event.preventDefault();
                        setSelected(row);
                      }
                    }}
                  >
                    <div className="dictionary-type-main">
                      <div className="dictionary-type-name-line">
                        <Tooltip title={row.remark ? String(row.remark) : undefined}>
                          <span className="dictionary-type-name">{String(row.name ?? "")}</span>
                        </Tooltip>
                        {row.isSystem ? (
                          <Tag className="dictionary-system-tag" color="blue">
                            {t("system.settings.dict.builtin")}
                          </Tag>
                        ) : null}
                      </div>
                      <span className="dictionary-type-code">{String(row.code ?? "")}</span>
                    </div>
                    <span
                      className="dictionary-type-actions"
                      onClick={(event) => event.stopPropagation()}
                    >
                      <TableActionGroup actions={actions} showAll />
                    </span>
                  </div>
                );
              })
            )}
          </div>
        </Card>
        <Card className="split-detail table-card dictionary-table-card fit-list">
          <ListPagePanel
            title={
              selected ? (
                <div className="dictionary-detail-title">
                  <div className="dictionary-detail-name-line">
                    <span className="dictionary-detail-name">{String(selected.name ?? "")}</span>
                    <span className="dictionary-detail-code">({String(selected.code ?? "")})</span>
                    {selected.isSystem ? (
                      <Tag color="blue">{t("system.settings.dict.builtin")}</Tag>
                    ) : null}
                  </div>
                </div>
              ) : (
                t("system.settings.dict.itemList")
              )
            }
            toolbar={{
              actions: selected && !selected.isSystem ? (
                <Button
                  aria-label={t("system.settings.dict.createItem")}
                  title={t("system.settings.dict.createItem")}
                  type="primary"
                  icon={<Plus size={16} />}
                  onClick={() => openItemEditor(null)}
                />
              ) : undefined,
            }}
          >
            <TablePanel
              className="list-page-table"
              bordered
              sticky
              scroll={{ x: "max-content" }}
              rowKey="id"
              dataSource={items}
              pagination={{
                pageSize: 10,
                showSizeChanger: false,
                showTotal: (total) => t("common.total", { count: total }),
              }}
              columns={normalizeListColumns<ResourceRecord>([
                {
                  title: t("system.settings.dict.tag"),
                  dataIndex: "label",
                  width: 150,
                  render: (value, row) => (
                    <span className="dictionary-label-cell">
                      <DictionaryItemLabel
                        label={String(value ?? "")}
                        color={row.color}
                      />
                    </span>
                  ),
                },
                {
                  title: t("system.settings.dict.value"),
                  dataIndex: "value",
                  width: 140,
                },
                {
                  title: t("system.settings.dict.color"),
                  dataIndex: "color",
                  width: 110,
                  render: (value) => (
                    <span className="dictionary-color-cell">
                      {dictionaryColor(value).value ? (
                        <span
                          className="dictionary-color-dot"
                          style={{ backgroundColor: dictionaryColor(value).color }}
                        />
                      ) : null}
                      {dictionaryColorLabel(value)}
                    </span>
                  ),
                },
                {
                  title: t("system.settings.common.default"),
                  dataIndex: "isDefault",
                  width: 70,
                  ellipsis: false,
                  render: (value) =>
                    value ? (
                      <Check
                        aria-label={t("system.settings.common.default")}
                        size={16}
                      />
                    ) : null,
                },
                {
                  title: t("common.status"),
                  dataIndex: "status",
                  width: 100,
                  render: (value, row) => (
                    <Switch
                      aria-label={t("common.status")}
                      checked={Number(value) === 1}
                      checkedChildren={t("common.enabled")}
                      loading={statusUpdatingId === Number(row.id)}
                      unCheckedChildren={t("common.disabled")}
                      onChange={(checked) => void changeItemStatus(row, checked)}
                    />
                  ),
                },
                {
                  title: t("common.sort"),
                  dataIndex: "sort",
                  width: 90,
                },
                {
                  title: t("common.remark"),
                  dataIndex: "remark",
                  width: 180,
                  render: (value) =>
                    value == null || String(value).trim() === "" ? null : String(value),
                },
                {
                  title: t("common.createdAt"),
                  dataIndex: "createdAt",
                  width: 180,
                  render: (value) => value ? formatDateTime(value as string) : "—",
                },
                {
                  title: t("common.actions"),
                  key: "actions",
                  width: actionColumnWidth([{}, {}]),
                  render: (_, row) => {
                    const actions: TableAction[] = [
                      {
                        icon: <Pencil size={16} />,
                        label: t("common.edit"),
                        onClick: () => openItemEditor(row),
                      },
                      {
                        danger: true,
                        disabled: !!selected?.isSystem,
                        confirmName: String(row.label ?? row.value ?? ""),
                        icon: <Trash2 size={16} />,
                        label: t("common.delete"),
                        onClick: () => removeItem(row),
                      },
                    ];
                    return <TableActionGroup actions={actions} />;
                  },
                },
              ])}
            />
          </ListPagePanel>
        </Card>
      </div>
      <FormDrawer
        confirmLoading={typeSaving}
        form={typeForm}
        initialValues={
          editingType
            ? {
                ...editingType,
                displayType: editingType.displayType ?? "segmented",
                status: Number(editingType.status ?? 1) === 1,
              }
            : { displayType: "segmented", status: true }
        }
        onClose={() => setTypeOpen(false)}
        onOk={saveType}
        open={typeOpen}
        title={
          editingType
            ? t("system.settings.dict.editType")
            : t("system.settings.dict.createType")
        }
        width={520}
      >
        <Form
          key={
            typeOpen
              ? editingType
                ? `edit-type-${editingType.id}`
                : "create-type"
              : "closed-type"
          }
          form={typeForm}
          layout="horizontal"
          {...dictionaryFormLayout}
          preserve={false}
          scrollToFirstError={SCROLL_TO_FIRST_ERROR}
          initialValues={
            editingType
              ? {
                  ...editingType,
                  displayType: editingType.displayType ?? "segmented",
                  status: Number(editingType.status ?? 1) === 1,
                }
              : { displayType: "segmented", status: true }
          }
        >
          <ValidatedFormItem
            name="name"
            label={t("system.settings.dict.typeName")}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input />
          </ValidatedFormItem>
          <ValidatedFormItem
            name="code"
            label={t("system.settings.dict.typeCode")}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input disabled={!!editingType?.isSystem} />
          </ValidatedFormItem>
          <ValidatedFormItem
            name="displayType"
            label={t("system.settings.dict.displayType")}
            rules={[{ required: true }]}
          >
            <Segmented
              className="dictionary-display-type-segmented"
              options={dictionaryDisplayTypeOptions()}
            />
          </ValidatedFormItem>
          <Form.Item
            name="status"
            label={t("common.status")}
            valuePropName="checked"
          >
            <Switch
              checkedChildren={t("common.enabled")}
              unCheckedChildren={t("common.disabled")}
            />
          </Form.Item>
          <Form.Item name="remark" label={t("common.remark")}>
            <Input.TextArea
              placeholder={t("common.inputPlaceholder", {
                label: t("common.remark"),
              })}
            />
          </Form.Item>
        </Form>
      </FormDrawer>
      <FormDrawer
        confirmLoading={itemSaving}
        form={itemForm}
        initialValues={
          editingItem
            ? {
                ...editingItem,
                color: dictionaryColor(editingItem.color).value,
                status: Number(editingItem.status ?? 1) === 1,
              }
            : { color: "", status: true, sort: 0, isDefault: false }
        }
        onClose={() => setItemOpen(false)}
        onOk={saveItem}
        open={itemOpen}
        title={
          editingItem
            ? t("system.settings.dict.editItem")
            : t("system.settings.dict.createItem")
        }
        width={520}
      >
        <Form
          key={
            itemOpen
              ? editingItem
                ? `edit-item-${editingItem.id}`
                : "create-item"
              : "closed-item"
          }
          form={itemForm}
          layout="horizontal"
          {...dictionaryFormLayout}
          preserve={false}
          scrollToFirstError={SCROLL_TO_FIRST_ERROR}
          initialValues={
            editingItem
              ? {
                  ...editingItem,
                  color: dictionaryColor(editingItem.color).value,
                  status: Number(editingItem.status ?? 1) === 1,
                }
              : { color: "", status: true, sort: 0, isDefault: false }
          }
        >
          <ValidatedFormItem
            name="label"
            label={t("system.settings.dict.tag")}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input />
          </ValidatedFormItem>
          <ValidatedFormItem
            name="value"
            label={t("system.settings.dict.value")}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input disabled={!!editingItem} />
          </ValidatedFormItem>
          <Form.Item name="color" label={t("system.settings.dict.color")}>
            <Select
              classNames={{ popup: { root: "dictionary-color-popup" } }}
              popupMatchSelectWidth={360}
              options={dictionaryColorOptions.map((option) => ({
                value: option.value,
                label: i18n.t(option.labelKey),
              }))}
              optionRender={(option) => (
                <DictionaryColorOption value={String(option.value)} />
              )}
              labelRender={({ value }) => (
                <span className="dictionary-color-cell">
                  {dictionaryColor(value).value ? (
                    <span
                      className="dictionary-color-dot"
                      style={{ backgroundColor: dictionaryColor(value).color }}
                    />
                  ) : null}
                  {dictionaryColorLabel(value)}
                </span>
              )}
            />
          </Form.Item>
          <Form.Item name="sort" label={t("common.sort")}>
            <NumberStepper label={t("common.sort")} min={0} />
          </Form.Item>
          <Form.Item
            name="isDefault"
            label={t("system.settings.dict.isDefault")}
            tooltip={formFieldTooltip(t("system.settings.dict.isDefaultHint"))}
            valuePropName="checked"
          >
            <Switch
              checkedChildren={t("common.enabled")}
              unCheckedChildren={t("common.disabled")}
            />
          </Form.Item>
          <Form.Item
            name="status"
            label={t("common.status")}
            valuePropName="checked"
          >
            <Switch
              checkedChildren={t("common.enabled")}
              unCheckedChildren={t("common.disabled")}
            />
          </Form.Item>
          <Form.Item name="remark" label={t("common.remark")}>
            <Input.TextArea
              placeholder={t("common.inputPlaceholder", {
                label: t("common.remark"),
              })}
            />
          </Form.Item>
        </Form>
      </FormDrawer>
      <Modal
        open={!!previewingType}
        footer={null}
        title={
          previewingType
            ? `${previewingType.name} · ${t("system.settings.dict.preview")}`
            : undefined
        }
        onCancel={() => setPreviewingType(null)}
      >
        <Spin spinning={previewLoading}>
          {enabledPreviewItems.length > 0 ? (
            <div className="dictionary-preview-content">{previewControl}</div>
          ) : (
            <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} />
          )}
        </Spin>
      </Modal>
    </Page>
  );
}

function ConfigField({
  row,
  value,
  formValues,
  onChange,
  onChangeKey,
}: {
  row: ResourceRecord;
  value: string;
  formValues: Record<string, string>;
  onChange: (next: string) => void;
  onChangeKey?: (key: string, next: string) => void;
}) {
  const { t } = useTranslation();
  const [formatPresetsOpen, setFormatPresetsOpen] = useState(false);
  const [testingMail, setTestingMail] = useState(false);
  const key = String(row.key);
  const label = String(row.name || key);
  // Mail fields are self-explanatory; the password is the one exception —
  // enterprise mail providers usually require a client-specific password.
  const hint =
    key === "mail.smtp.password"
      ? t("system.settings.config.mailPasswordHint")
      : key.startsWith("mail.") || CONFIG_NO_HELP_KEYS.has(key)
        ? ""
        : String(row.remark || row.description || "");
  const inputId = `config-${key}`;
  const type = configType(row);
  const unit = CONFIG_UNITS[key];
  const placeholder = CONFIG_PLACEHOLDERS[key];
  const placeholderValues = { year: new Date().getFullYear() };
  const maskedSecret = /^\*+$/.test(value);
  const selectOptions = CONFIG_SELECT_OPTIONS[key];
  const segmentedOptions = CONFIG_SEGMENTED_OPTIONS[key];

  const sendTestMail = async () => {
    const to = value.trim();
    if (!to) return;
    setTestingMail(true);
    try {
      await sendTestMailApi({
        to,
        host: formValues["mail.smtp.host"] ?? "",
        port: formValues["mail.smtp.port"] ?? "",
        encryption: formValues["mail.smtp.encryption"] ?? "",
        username: formValues["mail.smtp.username"] ?? "",
        password: formValues["mail.smtp.password"] ?? "",
      });
      void message.success(t("system.settings.config.mailTestSent"));
    } catch {
      /* interceptor surfaces the localized backend error */
    } finally {
      setTestingMail(false);
    }
  };

  let control: ReactNode;
  if (type === "boolean") {
    control = (
      <Switch
        aria-label={label}
        checked={parseBooleanConfigValue(value)}
        checkedChildren={t("common.enabled")}
        id={inputId}
        unCheckedChildren={t("common.disabled")}
        onChange={(checked) => onChange(String(checked))}
      />
    );
  } else if (selectOptions) {
    // Read-only enum: a plain Select (no showSearch, no mode="tags") so the
    // value can only be picked from the fixed list, never typed in.
    control = (
      <Select
        aria-label={label}
        className="full-width"
        id={inputId}
        options={selectOptions.map((option) => ({
          value: option.value,
          label: t(option.labelKey),
        }))}
        value={value || selectOptions[0]?.value}
        onChange={(next) => onChange(String(next))}
      />
    );
  } else if (segmentedOptions) {
    // Segmented wins over the generic number input: a fixed enum stored as a
    // non-numeric value (e.g. SMTP encryption) is edited as a small choice set.
    control = (
      <Segmented
        aria-label={label}
        className="config-form-segmented"
        id={inputId}
        options={segmentedOptions.map((option) => ({
          value: option.value,
          label: t(option.labelKey),
        }))}
        value={value || segmentedOptions[0]?.value}
        onChange={(next) => {
          const choice = String(next);
          onChange(choice);
          // Encryption and port are one decision: TLS is implicit on 465,
          // STARTTLS upgrades on 587.
          if (key === "mail.smtp.encryption") {
            onChangeKey?.("mail.smtp.port", choice === "starttls" ? "587" : "465");
          }
        }}
      />
    );
  } else if (type === "number") {
    control = (
      <InputNumber
        addonAfter={unit ? t(unit) : undefined}
        aria-label={label}
        id={inputId}
        max={key === "mail.smtp.port" ? 65535 : undefined}
        min={key === "mail.smtp.port" ? 1 : 0}
        placeholder={placeholder ? t(placeholder, placeholderValues) : undefined}
        precision={0}
        style={{ width: "100%" }}
        value={value === "" ? null : Number(value)}
        onChange={(next) => onChange(next == null ? "" : String(next))}
      />
    );
  } else if (key === "mail.smtp.testTo") {
    control = (
      <Input
        aria-label={label}
        id={inputId}
        placeholder={placeholder ? t(placeholder, placeholderValues) : undefined}
        suffix={
          <Tooltip title={t("system.settings.config.mailTestSend")}>
            <button
              aria-label={t("system.settings.config.mailTestSend")}
              className="config-affix-icon-button"
              disabled={!value.trim() || testingMail}
              type="button"
              onClick={() => void sendTestMail()}
            >
              {testingMail ? <Spin size="small" /> : <Send size={16} />}
            </button>
          </Tooltip>
        }
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    );
  } else if (isSecretConfig(row)) {
    control = (
      <Input.Password
        aria-label={label}
        id={inputId}
        placeholder={placeholder ? t(placeholder, placeholderValues) : t("system.settings.common.keepUnchanged")}
        value={value}
        visibilityToggle={value !== "" && !maskedSecret}
        onClick={() => {
          // A masked placeholder is not a real value; clear it on first click
          // so typing replaces it instead of appending to the asterisks.
          if (maskedSecret) onChange("");
        }}
        onChange={(event) => onChange(event.target.value)}
      />
    );
  } else if (key === "system.dateTimeFormat") {
    const sample = dayjs();
    control = (
      <Input
        aria-label={label}
        id={inputId}
        placeholder={placeholder ? t(placeholder, placeholderValues) : undefined}
        suffix={
          <Popover
            content={
              <div className="config-format-presets">
                {DATE_TIME_FORMAT_PRESETS.map((preset) => (
                  <Button
                    key={preset}
                    block
                    type="text"
                    className="config-format-preset"
                    onClick={() => {
                      onChange(preset);
                      setFormatPresetsOpen(false);
                    }}
                  >
                    <Typography.Text code>{preset}</Typography.Text>
                    <span className="config-format-preset-sample">{sample.format(preset)}</span>
                  </Button>
                ))}
              </div>
            }
            open={formatPresetsOpen}
            onOpenChange={setFormatPresetsOpen}
            placement="bottomRight"
            title={t("system.settings.config.dateTimeFormatPresets")}
            trigger="click"
          >
            <button
              aria-label={t("system.settings.config.dateTimeFormatPresets")}
              className="config-affix-icon-button"
              type="button"
            >
              <CalendarClock size={16} />
            </button>
          </Popover>
        }
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    );
  } else {
    control = (
      <Input
        aria-label={label}
        id={inputId}
        placeholder={placeholder ? t(placeholder, placeholderValues) : undefined}
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    );
  }
  return (
    <div
      className={`config-form-field${key === "mail.smtp.encryption" ? " config-form-field--wide" : ""}`}
    >
      <div className="config-form-label-wrap">
        <span className="form-label-with-hint">
          <label className="config-form-label" htmlFor={inputId}>
            {type !== "boolean" &&
            key !== "mail.smtp.testTo" &&
            !CONFIG_NO_REQUIRED_KEYS.has(key) ? (
              <span aria-hidden className="config-form-required">*</span>
            ) : null}
            {label}
          </label>
          {hint ? <FormFieldHintDisclosure hint={hint} /> : null}
        </span>
      </div>
      <div className="config-form-control">{control}</div>
    </div>
  );
}

function ConfigFormPanel({
  groups,
  headerTabs,
}: {
  groups: readonly string[];
  headerTabs?: ReactNode;
}) {
  const { t, i18n } = useTranslation();
  const showIcpFields = isChineseUiLocale(i18n.language);
  const [items, setItems] = useState<ResourceRecord[]>([]);
  const [values, setValues] = useState<Record<string, string>>({});
  const [saving, setSaving] = useState(false);
  const savedValuesRef = useRef<Record<string, string>>({});
  const groupSet = useRef(new Set(groups));
  groupSet.current = new Set(groups);
  const load = useCallback(async () => {
    // One round-trip for every group the tab owns; empty group would return
    // every config including ones that belong to other tabs.
    const batches = await Promise.all(groups.map((group) => listConfigsApi(group)));
    const data = batches.flat().filter((item) => groupSet.current.has(String(item.group)));
    setItems(data);
    const next = Object.fromEntries(
      data.map((item) => [String(item.key), configValue(item)]),
    );
    setValues(next);
    savedValuesRef.current = next;
  }, [groups]);
  useEffect(() => {
    void load();
  }, [load]);
  const dirtyKeys = items
    .map((item) => String(item.key))
    .filter((key) => (savedValuesRef.current[key] ?? "") !== (values[key] ?? ""));
  const saveAll = async () => {
    if (dirtyKeys.length === 0) return;
    setSaving(true);
    try {
      for (const key of dirtyKeys) {
        const row = items.find((item) => String(item.key) === key);
        const value = values[key] ?? "";
        // A secret left untouched or cleared stays encrypted server-side.
        if (row && isSecretConfig(row) && (!value || value === "********")) continue;
        await updateConfigApi(key, value);
        savedValuesRef.current = { ...savedValuesRef.current, [key]: value };
      }
      const { useSystemConfigStore } = await import("@/stores/system-config");
      void useSystemConfigStore.getState().refresh();
      void message.success(i18n.t("common.saveSuccess"));
    } finally {
      setSaving(false);
    }
  };
  return (
    <Card className="table-card resource-grid-card fit-list config-form-card">
      <ListPagePanel
        headerTabs={headerTabs}
        toolbar={{
          afterTools: (
            <Tooltip title={t("common.save")}>
              <Button
                aria-label={t("common.save")}
                disabled={dirtyKeys.length === 0}
                icon={<Save size={15} />}
                loading={saving}
                type="text"
                onClick={() => void saveAll()}
              />
            </Tooltip>
          ),
        }}
      >
        <div className="config-form-body">
          {groups.map((group) => {
            const rows = items.filter((item) => {
              const key = String(item.key ?? item.configKey);
              if (String(item.group) !== group) return false;
              if (HIDDEN_CONFIG_KEYS.has(key)) return false;
              if (!showIcpFields && CHINESE_ONLY_CONFIG_KEYS.has(key)) return false;
              return true;
            });
            if (rows.length === 0) return null;
            return (
              <section className="config-form-section" id={`config-group-${group}`} key={group}>
                <h3 className="config-form-section-title">
                  {t(CONFIG_GROUP_LABELS[group] ?? group)}
                </h3>
                <div className="config-form-grid">
                  {sortConfigRows(rows).map((row) => {
                    const key = String(row.key);
                    return (
                      <ConfigField
                        key={key}
                        onChange={(next) =>
                          setValues((current) => ({ ...current, [key]: next }))
                        }
                        onChangeKey={(otherKey, next) =>
                          setValues((current) => ({ ...current, [otherKey]: next }))
                        }
                        row={row}
                        value={values[key] ?? ""}
                        formValues={values}
                      />
                    );
                  })}
                </div>
              </section>
            );
          })}
        </div>
      </ListPagePanel>
    </Card>
  );
}

export function ConfigPage() {
  const { t } = useTranslation();
  const [activeTab, setActiveTab] = useState<"website" | "mail" | "storage">("website");
  // Group switch sits flush atop the settings card.
  const groupTabs = (
    <Tabs
      activeKey={activeTab}
      items={[
        { key: "website", label: t("system.settings.config.tabs.website") },
        { key: "mail", label: t("system.settings.config.tabs.mail") },
        { key: "storage", label: t("system.settings.config.tabs.storage") },
      ]}
      onChange={(key) => setActiveTab(key as "website" | "mail" | "storage")}
      size="small"
      tabBarStyle={{ marginBottom: 0 }}
    />
  );
  return (
    <Page title={t("system.settings.config.title")}>
      {activeTab === "website" ? (
        <ConfigFormPanel groups={CONFIG_TAB_GROUPS.website} headerTabs={groupTabs} />
      ) : null}
      {activeTab === "mail" ? (
        <ConfigFormPanel groups={CONFIG_TAB_GROUPS.mail} headerTabs={groupTabs} />
      ) : null}
      {activeTab === "storage" ? <StorageConfigPage headerTabs={groupTabs} /> : null}
    </Page>
  );
}

export const AuthProviderPage = () => {
  const { t } = useTranslation();
  return (
    <ResourceCrudPage
      title={t("system.settings.authProvider.title")}
      endpoint="/system/auth-providers"
      createCode="system:config:auth-provider"
      updateCode="system:config:auth-provider"
      deleteCode="system:config:auth-provider"
      columns={[
        { title: t("common.name"), dataIndex: "name" },
        { title: t("common.type"), dataIndex: "type" },
        {
          title: t("system.settings.authProvider.clientId"),
          dataIndex: "clientId",
        },
        { title: t("common.status"), dataIndex: "status" },
      ]}
      fields={[
        { key: "name", label: t("common.name"), required: true },
        { key: "type", label: t("common.type"), required: true },
        {
          key: "clientId",
          label: t("system.settings.authProvider.clientId"),
          required: true,
        },
        {
          key: "clientSecret",
          label: t("system.settings.authProvider.clientSecret"),
          type: "password",
          placeholder: t("system.settings.common.keepUnchanged"),
        },
        {
          key: "authorizeUrl",
          label: t("system.settings.authProvider.authorizeUrl"),
        },
        { key: "tokenUrl", label: t("system.settings.authProvider.tokenUrl") },
        {
          key: "userInfoUrl",
          label: t("system.settings.authProvider.userInfoUrl"),
        },
        { key: "scopes", label: t("system.security.scopesLabel") },
        {
          key: "status",
          label: t("common.enabled"),
          type: "switch",
          numeric: true,
        },
      ]}
    />
  );
};

const BYTES_PER_MB = 1024 * 1024;

function bytesToMb(bytes: unknown) {
  const size = Number(bytes);
  if (!Number.isFinite(size) || size <= 0) return 0;
  return Math.max(1, Math.ceil(size / BYTES_PER_MB));
}

function requireWhenStorageType(type: "local" | "s3", label: string) {
  return ({ getFieldValue }: { getFieldValue: (name: string) => unknown }) => [
    {
      validator: async (_: unknown, value: unknown) => {
        if (getFieldValue("storageType") !== type) return;
        if (value == null || String(value).trim() === "") {
          throw new Error(
            i18n.t("system.settings.validation.required", { field: label }),
          );
        }
      },
    },
  ];
}

export function StorageConfigPage({
  headerTabs,
}: {
  headerTabs?: ReactNode;
} = {}) {
  const { t } = useTranslation();
  const storageTypeLabels: Record<string, string> = {
    local: t("system.settings.storage.local"),
    s3: "S3 / MinIO",
  };
  return (
    <ResourceCrudPage
      title={t("system.settings.storage.title")}
      endpoint="/system/storage-configs"
      createCode="system:config:storage"
      updateCode="system:config:storage"
      deleteCode="system:config:storage"
      headerTabs={headerTabs}
      paged={false}
      searchMode="none"
      mapRecordValues={(values) => ({
        ...values,
        maxFileSize: bytesToMb(values.maxFileSize),
      })}
      mapSubmitValues={(values) => ({
        ...values,
        maxFileSize: Number(values.maxFileSize || 0) * BYTES_PER_MB,
      })}
      defaultValues={{
        storageType: "local",
        endpoint: "",
        bucket: "",
        region: "",
        basePath: "./data/uploads",
        publicBaseUrl: "",
        useHttps: true,
        pathStyle: false,
        privateAccess: true,
        maxFileSize: 100,
        allowedExtensions: "",
        isDefault: false,
        status: 1,
      }}
      columns={[
        {
          title: t("common.name"),
          dataIndex: "name",
          width: 160,
          align: "left",
        },
        {
          title: t("common.type"),
          dataIndex: "storageType",
          width: 120,
          labelMap: storageTypeLabels,
        },
        {
          title: t("system.settings.storage.target"),
          dataIndex: "endpoint",
          width: 220,
          align: "left",
          render: (_value, record) => {
            const type = String(record.storageType || "");
            if (type === "local") return String(record.basePath || "—");
            const endpoint = String(record.endpoint || "");
            const bucket = String(record.bucket || "");
            return [endpoint, bucket].filter(Boolean).join(" / ") || "—";
          },
        },
        {
          title: t("system.settings.storage.maxFile"),
          dataIndex: "maxFileSize",
          width: 110,
          render: (value) => {
            const mb = bytesToMb(value);
            return mb > 0 ? `${mb} MB` : "—";
          },
        },
        {
          title: t("system.settings.common.default"),
          dataIndex: "isDefault",
          width: 90,
          render: (value) =>
            value === true || value === 1 ? (
              <Tag color="blue">{t("system.settings.common.default")}</Tag>
            ) : (
              "—"
            ),
        },
        {
          title: t("common.status"),
          dataIndex: "status",
          width: 90,
          render: (value) => (
            <Tag color={Number(value) === 1 ? "success" : "default"}>
              {Number(value) === 1
                ? t("common.enabled")
                : t("common.disabled")}
            </Tag>
          ),
        },
      ]}
      fields={[
        { key: "name", label: t("common.name"), required: true },
        {
          key: "storageType",
          label: t("system.settings.storage.storageType"),
          type: "select",
          required: true,
          options: [
            { label: t("system.settings.storage.local"), value: "local" },
            { label: "S3 / MinIO", value: "s3" },
          ],
        },
        {
          key: "basePath",
          label: t("system.settings.storage.path"),
          dependencies: ["storageType"],
          rules: requireWhenStorageType(
            "local",
            t("system.settings.storage.path"),
          ),
          placeholder: t("system.settings.storage.pathPlaceholder"),
        },
        {
          key: "endpoint",
          label: t("system.settings.storage.endpoint"),
          dependencies: ["storageType"],
          visibleWhen: (get) => get("storageType") === "s3",
          rules: requireWhenStorageType(
            "s3",
            t("system.settings.storage.endpoint"),
          ),
          placeholder: t("system.settings.storage.endpointPlaceholder"),
        },
        {
          key: "bucket",
          label: t("system.settings.storage.bucket"),
          dependencies: ["storageType"],
          visibleWhen: (get) => get("storageType") === "s3",
          rules: requireWhenStorageType(
            "s3",
            t("system.settings.storage.bucket"),
          ),
        },
        {
          key: "region",
          label: t("system.settings.storage.region"),
          dependencies: ["storageType"],
          visibleWhen: (get) => get("storageType") === "s3",
          placeholder: t("system.settings.storage.optional"),
        },
        {
          key: "accessKey",
          label: t("system.settings.storage.accessKey"),
          type: "password",
          dependencies: ["storageType"],
          visibleWhen: (get) => get("storageType") === "s3",
          placeholder: t("system.settings.common.keepUnchanged"),
          rules: ({ editing, getFieldValue }) => [
            {
              validator: async (_rule, value) => {
                if (getFieldValue("storageType") !== "s3") return;
                if (!editing && (!value || String(value).trim() === "")) {
                  throw new Error(
                    t("system.settings.validation.accessKeyRequired"),
                  );
                }
              },
            },
          ],
        },
        {
          key: "secretKey",
          label: t("system.settings.storage.secretKey"),
          type: "password",
          dependencies: ["storageType"],
          visibleWhen: (get) => get("storageType") === "s3",
          placeholder: t("system.settings.common.keepUnchanged"),
          rules: ({ editing, getFieldValue }) => [
            {
              validator: async (_rule, value) => {
                if (getFieldValue("storageType") !== "s3") return;
                if (!editing && (!value || String(value).trim() === "")) {
                  throw new Error(
                    t("system.settings.validation.secretKeyRequired"),
                  );
                }
              },
            },
          ],
        },
        {
          key: "publicBaseUrl",
          label: t("system.settings.storage.publicBaseUrl"),
          placeholder: "https://cdn.example.com",
        },
        {
          key: "useHttps",
          label: t("system.settings.storage.useHttps"),
          type: "switch",
        },
        {
          key: "pathStyle",
          label: t("system.settings.storage.pathStyle"),
          type: "switch",
          dependencies: ["storageType"],
          visibleWhen: (get) => get("storageType") === "s3",
          hint: t("system.settings.storage.pathStyleHint"),
        },
        {
          key: "privateAccess",
          label: t("system.settings.storage.privateAccess"),
          type: "switch",
        },
        {
          key: "maxFileSize",
          label: t("system.settings.storage.maxFileSizeMb"),
          type: "number",
          required: true,
        },
        {
          key: "allowedExtensions",
          label: t("system.settings.storage.allowedExtensions"),
          placeholder: t(
            "system.settings.storage.allowedExtensionsPlaceholder",
          ),
        },
        {
          key: "isDefault",
          label: t("system.settings.storage.setDefault"),
          type: "switch",
        },
        {
          key: "status",
          label: t("common.status"),
          type: "switch",
          numeric: true,
        },
      ]}
      rowActions={[
        {
          icon: <PlugZap size={16} />,
          label: t("system.settings.storage.testConnection"),
          reload: false,
          onClick: async (row) => {
            await testStorageConfigApi(row.id);
            void message.success(t("system.settings.storage.testSuccess"));
          },
        },
      ]}
    />
  );
}
