import { useCallback, useRef, useState, type ReactNode } from "react";
import {
  ClearOutlined,
  DownloadOutlined,
  TranslationOutlined,
  UploadOutlined,
} from "@ant-design/icons";
import {
  Button,
  Popconfirm,
  Space,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  Upload,
  message,
} from "antd";
import { useTranslation } from "react-i18next";
import {
  ResourceCrudPage,
  type ColumnConfig,
  type FieldConfig,
} from "@/components/ResourceCrudPage";
import { hasAccessByCodes } from "@/stores/access";
import {
  deleteTranslationByCodeApi,
  exportTranslationsApi,
  importTranslationsApi,
  listTranslationCandidatesApi,
  purgeOrphansApi,
  translatePresetTextApi,
} from "@/api/system";

/**
 * Translation management: one row per preset entity, identified by its code,
 * with the Chinese source from the owning table and the English value from
 * sys_translation alongside it.
 *
 * The list API returns exactly code / zhCN / en. Rows are addressed by code —
 * there is no synthetic numeric id — so both the edit form and the delete
 * action use the business code. Deleting a row drops every translation filed
 * under that code; the preset entity itself is never removed here.
 *
 * Each text field carries a translate button that fills the other language.
 * Translation is explicit only: typing never triggers a request, and results
 * land in editable fields so the operator can correct them.
 */
const ALL_LANGS = ["zhCN", "en"] as const;

/**
 * Form fields use the list's column names (`zhCN`, `en`). The translate API
 * speaks language codes (`zh`, `en`); `zhCN` is not one of them and the
 * endpoint answers "unsupported language".
 */
const apiLang = (field: string) => (field === "zhCN" ? "zh" : field);

const fieldKeyOf = (lang: string) => lang;

const languageLabel = (lang: string, t: (key: string) => string) => {
  const shortKey = `system.settings.translation.languages.${lang}`;
  const short = t(shortKey);
  if (short !== shortKey) return short;
  const localeKey = `locale.${lang}-${lang.toUpperCase()}`;
  const label = t(localeKey);
  return label === localeKey ? lang : label;
};

type SetFieldValue = (name: string, value: unknown) => void;
type GetFieldValue = (name: string) => unknown;

export function TranslationPage() {
  const { t } = useTranslation();
  // Chinese texts of the entities the create form offers, so picking one can
  // fill the source column without a second round trip.
  const candidateSources = useRef(new Map<string, string>());
  // Monotonic id: only the newest answer may write the fields, so a slow reply
  // to an earlier click cannot overwrite a newer one.
  const translateSeq = useRef(0);
  // One warning per form session: a blocked service must not toast on every key.
  const warned = useRef(false);
  const [translatingField, setTranslatingField] = useState<string | null>(null);
  // Bumped after import/purge so the list reloads without touching filters.
  const [reloadToken, setReloadToken] = useState(0);
  const canManage = hasAccessByCodes(["system:translation:manage"]);

  const namespaces = ["menu", "perm", "dict"] as const;
  // 标识分组改为列表上方的 tab 切换，不再作为搜索条件
  const [namespace, setNamespace] = useState("");

  const handleExport = useCallback(() => {
    // Keep the export scoped to the same group the list is showing.
    void exportTranslationsApi(namespace ? { namespace } : undefined).catch(() => {
      void message.error(t("system.settings.translation.exportFailed"));
    });
  }, [namespace, t]);

  /**
   * Uploads the exported workbook. Returning false from `beforeUpload` keeps
   * antd from doing its own POST — the request goes through the api client,
   * which carries the auth token and unwraps the result.
   */
  const handleImport = useCallback(
    (file: File) => {
      void importTranslationsApi(file)
        .then((result) => {
          void message.success(
            t("system.settings.translation.importResult", {
              imported: result?.imported ?? 0,
              skipped: result?.skipped ?? 0,
            }),
          );
          setReloadToken((token) => token + 1);
        })
        .catch(() => {
          void message.error(t("system.settings.translation.importFailed"));
        });
      return false;
    },
    [t],
  );

  const handlePurge = useCallback(() => {
    void purgeOrphansApi()
      .then((result) => {
        void message.success(
          t("system.settings.translation.purgeResult", {
            removed: result?.removed ?? 0,
          }),
        );
        setReloadToken((token) => token + 1);
      })
      .catch(() => {
        void message.error(t("system.settings.translation.purgeFailed"));
      });
  }, [t]);

  /** Translates one text into the other language, explicitly. */
  const translateIntoFields = useCallback(
    async (
      fromLang: string,
      text: string,
      setFieldValue: SetFieldValue,
      seq = ++translateSeq.current,
    ) => {
      const trimmed = text.trim();
      if (!trimmed) return;
      const destinations = ALL_LANGS.filter((code) => code !== fromLang);
      await Promise.all(
        destinations.map(async (to) => {
          try {
            const result = await translatePresetTextApi({
              text: trimmed,
              source: apiLang(fromLang),
              target: apiLang(to),
            });
            if (seq !== translateSeq.current) return;
            if (!result?.text) return;
            setFieldValue(fieldKeyOf(to), result.text);
          } catch {
            if (seq !== translateSeq.current || warned.current) return;
            warned.current = true;
            void message.warning(
              t("system.settings.translation.autoTranslateFailed"),
            );
          }
        }),
      );
    },
    [t],
  );

  /**
   * The trailing control each language field carries: same icon and place in
   * each field, with the direction in the tooltip (and the accessible name).
   */
  const translateButton = (
    fromLang: string,
    getFieldValue: GetFieldValue,
    setFieldValue: SetFieldValue,
  ) => {
    const label = t("system.settings.translation.translateAll", {
      language: languageLabel(fromLang, t),
    });
    const field = fieldKeyOf(fromLang);
    return (
      <Tooltip title={label}>
        <Button
          aria-label={label}
          htmlType="button"
          icon={<TranslationOutlined />}
          loading={translatingField === field}
          onClick={() => {
            const text = String(getFieldValue(field) ?? "").trim();
            if (!text) {
              void message.warning(
                t("system.settings.translation.translateEmpty"),
              );
              return;
            }
            warned.current = false;
            setTranslatingField(field);
            const seq = ++translateSeq.current;
            void translateIntoFields(fromLang, text, setFieldValue, seq).finally(
              () => {
                // Only the newest click may clear the spinner; an earlier
                // request finishing must not hide a later one still in flight.
                if (seq === translateSeq.current) setTranslatingField(null);
              },
            );
          }}
          size="small"
          type="text"
        />
      </Tooltip>
    );
  };

  const iconAction = (
    key: "export" | "import" | "purge",
    icon: ReactNode,
    onClick?: () => void,
  ) => {
    const label = t(`system.settings.translation.${key}`);
    return (
      <Tooltip title={label}>
        <Button
          aria-label={label}
          htmlType="button"
          icon={icon}
          onClick={onClick}
          type="text"
        />
      </Tooltip>
    );
  };

  const namespaceTabs = (
    <Tabs
      activeKey={namespace || "all"}
      items={[
        { key: "all", label: t("system.settings.translation.allNamespaces") },
        ...namespaces.map((value) => ({
          key: value,
          label: t(`system.settings.translation.namespaces.${value}`),
        })),
      ]}
      onChange={(key) => setNamespace(key === "all" ? "" : key)}
      size="small"
      tabBarStyle={{ marginBottom: 0 }}
    />
  );

  const columns: ColumnConfig[] = [
    {
      title: t("system.settings.translation.key"),
      dataIndex: "code",
      align: "left",
      width: 320,
      render: (value) => {
        const code = String(value ?? "");
        const dot = code.indexOf(".");
        // A key without a namespace prefix is still shown; slicing at -1 would
        // just chop the last character and invent a tag.
        const prefix = dot > 0 ? code.slice(0, dot) : code;
        return (
          <>
            {prefix ? <Tag>{prefix}</Tag> : null}
            <Typography.Text type="secondary" style={{ fontSize: "0.75rem" }}>
              {code}
            </Typography.Text>
          </>
        );
      },
    },
    {
      title: t("system.settings.translation.languages.zhCN"),
      dataIndex: "zhCN",
      align: "left",
      width: 320,
      wrap: true,
    },
    {
      title: languageLabel("en", t),
      dataIndex: "en",
      align: "left",
      width: 320,
      wrap: true,
      render: (value) =>
        value ? (
          String(value)
        ) : (
          <Typography.Text type="secondary">
            {t("system.settings.translation.untranslated")}
          </Typography.Text>
        ),
    },
  ];

  const fields: FieldConfig[] = [
    {
      key: "code",
      label: t("system.settings.translation.key"),
      type: "input",
      // On create the entity is picked from the ones still untranslated;
      // afterwards the code identifies the row and is locked.
      typeOnCreate: "select",
      required: true,
      remoteSearch: true,
      disabledOnEdit: true,
      placeholder: t("system.settings.translation.selectEntity"),
      optionLoader: ({ editing, keyword }) => {
        if (editing) return Promise.resolve([]);
        return listTranslationCandidatesApi({ keyword }).then((items) => {
          candidateSources.current = new Map(
            items.map((item) => [item.code, item.source]),
          );
          return items.map((item) => ({
            label: item.code,
            value: item.code,
          }));
        });
      },
      // Picking an entity brings its Chinese text along; the English column is
      // filled only when the operator presses a translate button.
      onChange: (value, { setFieldValue }) => {
        const source = candidateSources.current.get(String(value ?? ""));
        if (source === undefined) return;
        setFieldValue("zhCN", source);
      },
    },
    {
      key: "zhCN",
      label: languageLabel("zhCN", t),
      type: "input",
      required: true,
      suffix: ({ getFieldValue, setFieldValue }) =>
        translateButton("zhCN", getFieldValue, setFieldValue),
    },
    {
      key: "en",
      label: languageLabel("en", t),
      type: "input",
      // Empty English clears the translation on save (entity falls back to
      // Chinese). Requiring it would block editing Chinese alone, and would
      // make "clear this translation" impossible from the drawer.
      required: false,
      suffix: ({ getFieldValue, setFieldValue }) =>
        translateButton("en", getFieldValue, setFieldValue),
    },
  ];

  return (
    <ResourceCrudPage
      title={t("system.settings.translation.title")}
      createTitle={t("system.settings.translation.createTitle")}
      editTitle={t("system.settings.translation.editTitle")}
      endpoint="/system/translations"
      paged
      createCode="system:translation:manage"
      updateCode="system:translation:manage"
      deleteCode="system:translation:manage"
      searchMode="none"
      extraQuery={namespace ? { namespace } : undefined}
      headerTabs={namespaceTabs}
      reloadToken={reloadToken}
      rowKey="code"
      toolbarExtra={
        <Space size={8} wrap>
          {iconAction("export", <DownloadOutlined />, handleExport)}
          {canManage ? (
            <Upload
              accept=".xlsx"
              showUploadList={false}
              beforeUpload={handleImport}
            >
              {iconAction("import", <UploadOutlined />)}
            </Upload>
          ) : null}
          {canManage ? (
            <Popconfirm
              title={t("system.settings.translation.purgeConfirm")}
              okText={t("common.confirm")}
              cancelText={t("common.cancel")}
              onConfirm={handlePurge}
            >
              {iconAction("purge", <ClearOutlined />)}
            </Popconfirm>
          ) : null}
        </Space>
      }
      columns={columns}
      fields={fields}
      mapRecordValues={(values, record) => ({
        ...values,
        code: String(record.code ?? ""),
        zhCN: String(record.zhCN ?? ""),
        en: String(record.en ?? ""),
      })}
      // The save API speaks code/source/values, matching the list response.
      mapSubmitValues={(values) => ({
        code: values.code,
        source: values.zhCN ?? "",
        values: { en: String(values.en ?? "") },
      })}
      rowLabel={(record) => String(record.code ?? "")}
      onDelete={(record) => deleteTranslationByCodeApi(String(record.code ?? ""))}
    />
  );
}
