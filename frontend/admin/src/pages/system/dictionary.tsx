import { ListPagePanel } from "@/components/ListPagePanel";
import { useCallback, useEffect, useState } from "react";
import {
  Button,
  Card,
  Checkbox,
  Empty,
  Form,
  Input,
  Modal,
  Segmented,
  Select,
  Spin,
  Switch,
  Tag,
  message,
} from "antd";
import { Check, Eye, Pencil, Plus, Star, StarOff, Trash2 } from "lucide-react";
import { useTranslation } from "react-i18next";
import i18n from "@/i18n";
import { dictItemLabel, dictTypeLabel } from "@/utils/preset-labels";
import {
  createDictionaryItemApi,
  createDictionaryTypeApi,
  deleteDictionaryItemApi,
  deleteDictionaryTypeApi,
  listDictionaryItemsApi,
  listDictionaryTypesApi,
  updateDictionaryItemApi,
  updateDictionaryTypeApi,
  type ResourceRecord,
} from "@/api/system";
import { Page } from "@/components/Page";
import { FormDrawer } from "@/components/FormDrawer";
import { ValidatedFormItem } from "@/components/FormItemLabel";
import { NumberStepper } from "@/components/NumberStepper";
import { isEnabled } from "@/components/ResourceCrudPage";
import { TableEllipsisTip } from "@/components/TableEllipsisTip";
import { SCROLL_TO_FIRST_ERROR } from "@/constants/forms";
import { normalizeListColumns } from "@/utils/table-columns";
import {
  actionColumnWidth,
  TableActionGroup,
  type TableAction,
} from "@/components/TableActionGroup";
import { TablePanel } from "@/components/TablePanel";
import { formatDateTime } from "@/utils/format-time";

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

function dictionaryItemDrawerValues(item: ResourceRecord | null) {
  if (!item) {
    return { color: "", sort: 0, remark: "" };
  }
  return {
    label: item.label ?? "",
    value: item.value ?? "",
    color: dictionaryColor(item.color).value,
    sort: Number(item.sort ?? 0),
    remark: item.remark ?? "",
  };
}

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
    `${row.name ?? ""} ${dictTypeLabel(row.code, String(row.name ?? ""), row.isSystem)} ${row.code ?? ""}`
      .toLowerCase()
      .includes(keyword),
  );
  const enabledPreviewItems = previewItems.filter((row) => isEnabled(row.enabled));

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
      enabled: editingType ? isEnabled(editingType.enabled) : true,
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
      enabled: editingItem ? isEnabled(editingItem.enabled) : true,
      isDefault: editingItem ? !!editingItem.isDefault : false,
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
  const changeItemDefault = async (row: ResourceRecord, checked: boolean) => {
    setStatusUpdatingId(Number(row.id));
    try {
      await updateDictionaryItemApi(row.id, {
        label: row.label ?? "",
        value: row.value ?? "",
        color: dictionaryColor(row.color).value,
        cssClass: row.cssClass ?? "",
        sort: Number(row.sort ?? 0),
        enabled: isEnabled(row.enabled),
        isDefault: checked,
        remark: row.remark ?? "",
      });
      // Clearing the only default is allowed: a dictionary with no default is
      // a normal state. Setting one still clears every other row at once.
      setItems((current) =>
        current.map((item) =>
          checked
            ? { ...item, isDefault: item.id === row.id }
            : item.id === row.id
              ? { ...item, isDefault: false }
              : item,
        ),
      );
      void message.success(t("common.saveSuccess"));
    } catch {
      /* request layer */
    } finally {
      setStatusUpdatingId(null);
    }
  };
  const changeItemStatus = async (row: ResourceRecord, checked: boolean) => {
    setStatusUpdatingId(Number(row.id));
    try {
      await updateDictionaryItemApi(row.id, {
        label: row.label ?? "",
        value: row.value ?? "",
        color: dictionaryColor(row.color).value,
        cssClass: row.cssClass ?? "",
        sort: Number(row.sort ?? 0),
        enabled: checked,
        isDefault: !!row.isDefault,
        remark: row.remark ?? "",
      });
      setItems((current) =>
        current.map((item) => (item.id === row.id ? { ...item, enabled: checked } : item)),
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
    const label = dictItemLabel(
      previewingType?.code,
      String(row.value ?? ""),
      String(row.label ?? row.value ?? ""),
      previewingType?.isSystem,
    );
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
                    confirmName: dictTypeLabel(
                      row.code,
                      String(row.name ?? row.code ?? ""),
                      row.isSystem,
                    ),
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
                        <TableEllipsisTip
                          className="dictionary-type-name"
                          title={dictTypeLabel(row.code, String(row.name ?? ""), row.isSystem)}
                        >
                          {dictTypeLabel(row.code, String(row.name ?? ""), row.isSystem)}
                        </TableEllipsisTip>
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
                    <span className="dictionary-detail-name">
                      {dictTypeLabel(selected.code, String(selected.name ?? ""), selected.isSystem)}
                    </span>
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
                        label={dictItemLabel(
                          selected?.code,
                          String(row.value ?? ""),
                          String(value ?? ""),
                          selected?.isSystem,
                        )}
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
                  width: 90,
                  align: "center",
                  ellipsis: false,
                  render: (value) =>
                    value ? (
                      <span
                        aria-label={t("system.settings.common.default")}
                        className="dictionary-default-mark"
                        role="img"
                      >
                        <Check size={16} />
                      </span>
                    ) : null,
                },
                {
                  title: t("common.status"),
                  dataIndex: "enabled",
                  width: 120,
                  align: "center",
                  render: (value, row) => (
                    <Switch
                      aria-label={t("common.status")}
                      checked={isEnabled(value)}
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
                  width: actionColumnWidth([{}, {}, {}], true),
                  render: (_, row) => {
                    // The default row offers "clear default" instead of
                    // "set default"; a disabled non-default cannot be promoted.
                    const actions: TableAction[] = [
                      {
                        disabled: !row.isDefault && !isEnabled(row.enabled),
                        icon: row.isDefault ? (
                          <StarOff size={16} />
                        ) : (
                          <Star size={16} />
                        ),
                        label: t(
                          row.isDefault
                            ? "system.settings.dict.clearDefault"
                            : "system.settings.dict.setDefault",
                        ),
                        onClick: () => changeItemDefault(row, !row.isDefault),
                      },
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
                    return <TableActionGroup actions={actions} showAll />;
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
              }
            : { displayType: "segmented" }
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
          layout="vertical"
          preserve={false}
          scrollToFirstError={SCROLL_TO_FIRST_ERROR}
          initialValues={
            editingType
              ? {
                  ...editingType,
                  displayType: editingType.displayType ?? "segmented",
                }
              : { displayType: "segmented" }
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
          <Form.Item name="remark" label={t("common.remark")}>
            <Input.TextArea />
          </Form.Item>
        </Form>
      </FormDrawer>
      <FormDrawer
        confirmLoading={itemSaving}
        form={itemForm}
        initialValues={dictionaryItemDrawerValues(editingItem)}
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
          layout="vertical"
          preserve={false}
          scrollToFirstError={SCROLL_TO_FIRST_ERROR}
          initialValues={dictionaryItemDrawerValues(editingItem)}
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
          <Form.Item name="remark" label={t("common.remark")}>
            <Input.TextArea />
          </Form.Item>
        </Form>
      </FormDrawer>
      <Modal
        open={!!previewingType}
        footer={null}
        title={
          previewingType
            ? `${dictTypeLabel(previewingType.code, String(previewingType.name ?? ""), previewingType.isSystem)} · ${t("system.settings.dict.preview")}`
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
