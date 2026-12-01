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
  Segmented,
  Select,
  Spin,
  Switch,
  Tabs,
  Tag,
  Tooltip,
  message,
} from "antd";
import { Check, Eye, Pencil, PlugZap, Plus, Search, Trash2 } from "lucide-react";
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
  testStorageConfigApi,
  updateConfigApi,
  updateDictionaryItemApi,
  updateDictionaryTypeApi,
  type ResourceRecord,
} from "@/api/system";
import { NumberStepper } from "@/components/NumberStepper";
import { Page } from "@/components/Page";
import { FormDrawer } from "@/components/FormDrawer";
import { formFieldTooltip, ValidatedFormItem } from "@/components/FormItemLabel";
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
  website: ["basic", "feature"],
  mail: ["mail"],
  security: ["security"],
} as const;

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
              prefix={<Search size={16} />}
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
              onRefresh: () => void loadItems(),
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
                  width: 80,
                  render: (value, row) => (
                    <Switch
                      aria-label={t("common.status")}
                      checked={Number(value) === 1}
                      loading={statusUpdatingId === Number(row.id)}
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
            <Switch />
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
            <InputNumber className="full-width" min={0} precision={0} />
          </Form.Item>
          <Form.Item
            name="isDefault"
            label={t("system.settings.dict.isDefault")}
            tooltip={formFieldTooltip(t("system.settings.dict.isDefaultHint"))}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
          <Form.Item
            name="status"
            label={t("common.status")}
            valuePropName="checked"
          >
            <Switch />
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

function ConfigGroupPanel({
  groups,
  headerTabs,
}: {
  groups: readonly string[];
  headerTabs?: ReactNode;
}) {
  const { t } = useTranslation();
  const [items, setItems] = useState<ResourceRecord[]>([]);
  const [values, setValues] = useState<Record<string, string>>({});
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
  const saveConfig = useCallback(async (key: string, value: string) => {
    if ((savedValuesRef.current[key] ?? "") === value) return;
    await updateConfigApi(key, value);
    savedValuesRef.current = { ...savedValuesRef.current, [key]: value };
    const { useSystemConfigStore } = await import("@/stores/system-config");
    void useSystemConfigStore.getState().refresh();
    void message.success(i18n.t("common.saveSuccess"));
  }, []);
  const renderValue = (row: ResourceRecord) => {
    const key = String(row.key);
    const value = values[key] ?? "";
    const setValue = (next: string) =>
      setValues((current) => ({ ...current, [key]: next }));
    const save = () => {
      if (isSecretConfig(row) && (!value || value === "********")) return;
      void saveConfig(key, value);
    };
    let control;
    switch (configType(row)) {
      case "number":
        control = (
          <NumberStepper
            className="config-value-stepper"
            label={String(row.name || row.key)}
            value={Number(value)}
            onChange={(next) => setValue(String(next))}
            onCommit={(next) => void saveConfig(key, String(next))}
            onBlur={save}
            onKeyDown={(event) => {
              if (event.key === "Enter") save();
            }}
          />
        );
        break;
      case "boolean":
        control = (
          <Switch
            checked={parseBooleanConfigValue(value)}
            onChange={(checked) => {
              setValue(String(checked));
              void saveConfig(key, String(checked));
            }}
          />
        );
        break;
      case "string":
      default:
        control = isSecretConfig(row) ? (
          <Input.Password
            className="config-value-input"
            visibilityToggle
            aria-label={String(row.name || row.key)}
            value={value}
            placeholder={t("system.settings.common.keepUnchanged")}
            onChange={(e) => setValue(e.target.value)}
            onPressEnter={save}
            onBlur={save}
          />
        ) : (
          <Input
            className="config-value-input"
            aria-label={String(row.name || row.key)}
            value={value}
            onChange={(e) => setValue(e.target.value)}
            onPressEnter={save}
            onBlur={save}
          />
        );
    }
    return <div className="config-value-cell">{control}</div>;
  };
  return (
    <Card className="table-card resource-grid-card fit-list">
      <ListPagePanel
        title={t("system.settings.config.list")}
        headerTabs={headerTabs}
        toolbar={{ onRefresh: () => void load() }}
      >
        <TablePanel
          className="list-page-table"
          bordered
          sticky
          scroll={{ x: "max-content" }}
          rowKey="id"
          pagination={false}
          dataSource={items}
          columns={normalizeListColumns<ResourceRecord>([
            { title: t("system.settings.config.group"), dataIndex: "group" },
            { title: t("common.name"), dataIndex: "name" },
            { title: t("system.settings.config.key"), dataIndex: "key" },
            {
              title: t("system.settings.config.value"),
              width: 220,
              ellipsis: false,
              render: (_, row) => renderValue(row),
            },
          ])}
        />
      </ListPagePanel>
    </Card>
  );
}

export function ConfigPage() {
  const { t } = useTranslation();
  const [activeTab, setActiveTab] = useState("website");
  // Group switch sits flush atop the list card, matching the translation page.
  const groupTabs = (
    <Tabs
      activeKey={activeTab}
      items={[
        { key: "website", label: t("system.settings.config.tabs.website") },
        { key: "security", label: t("system.settings.config.tabs.security") },
        { key: "mail", label: t("system.settings.config.tabs.mail") },
        { key: "storage", label: t("system.settings.config.tabs.storage") },
      ]}
      onChange={setActiveTab}
      size="small"
      tabBarStyle={{ marginBottom: 0 }}
    />
  );
  return (
    <Page title={t("system.settings.config.title")}>
      {activeTab === "website" ? (
        <ConfigGroupPanel
          groups={CONFIG_TAB_GROUPS.website}
          headerTabs={groupTabs}
        />
      ) : null}
      {activeTab === "security" ? (
        <ConfigGroupPanel
          groups={CONFIG_TAB_GROUPS.security}
          headerTabs={groupTabs}
        />
      ) : null}
      {activeTab === "mail" ? (
        <ConfigGroupPanel
          groups={CONFIG_TAB_GROUPS.mail}
          headerTabs={groupTabs}
        />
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
          label: t("common.enabled"),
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
