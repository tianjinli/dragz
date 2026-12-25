import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import {
  Button,
  Card,
  Form,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  message,
} from 'antd';
import { Eye, Pencil, PlugZap, RotateCcw, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  getSmsTemplateContentApi,
  listSmsTemplatesApi,
  previewSmsTemplateApi,
  resetSmsTemplateApi,
  saveSmsTemplateContentApi,
  setSmsTemplateEnabledApi,
  testSmsTemplateApi,
  type SmsTemplate,
  type SmsTemplateContent,
  type SmsTemplatePreview,
} from '@/api/system';
import { FormDrawer } from '@/components/FormDrawer';
import { ListPagePanel } from '@/components/ListPagePanel';
import { Page } from '@/components/Page';
import { TablePanel } from '@/components/TablePanel';
import { hasAccessByCodes } from '@/stores/access';
import { formatDateTime } from '@/utils/format-time';
import { normalizeListColumns } from '@/utils/table-columns';

const CONTENT_LANGS = ['zh', 'en'] as const;
type ContentLang = (typeof CONTENT_LANGS)[number];

/** Provider-side template ids look like Aliyun SMS_… codes or Tencent numeric
 * ids; the field is free-form so a custom gateway relay can use anything. */
const PHONE_MAINLAND = /^1[3-9]\d{9}$/;
const PHONE_E164 = /^\+[1-9]\d{7,14}$/;

interface ContentDraft {
  content: string;
}

type DraftMap = Record<ContentLang, ContentDraft>;

const EMPTY_DRAFT: ContentDraft = { content: '' };

const EMPTY_DRAFTS: DraftMap = {
  zh: { ...EMPTY_DRAFT },
  en: { ...EMPTY_DRAFT },
};

const CATEGORY_COLORS: Record<string, string> = {
  security: 'blue',
  member: 'green',
  system: 'default',
};

function draftFromContent(content: SmsTemplateContent): ContentDraft {
  return { content: content.content };
}

/**
 * 租户中心 → 配置管理 → 短信模板. Like the mail catalogue, the scene list is code-defined
 * (codes, categories, variables, default text) and the operator-editable state
 * lives in the database: per-scene provider template id, per-language content
 * overrides and the enabled flag. The provider template id belongs here — to
 * the scene — not to the gateway, so every verification flow can target its
 * own provider-approved template.
 */
export function SmsTemplatePage({
  headerTabs,
}: {
  /** Group tabs supplied by 配置管理 when this page renders as a tab there. */
  headerTabs?: ReactNode;
} = {}) {
  const { t } = useTranslation();
  const canUpdate = hasAccessByCodes(['system:sms-template:update']);
  const canToggle = hasAccessByCodes(['system:sms-template:status']);
  const canReset = hasAccessByCodes(['system:sms-template:reset']);
  const canTest = hasAccessByCodes(['system:sms-template:test']);
  const canPreview =
    hasAccessByCodes(['system:sms-template:content']) &&
    hasAccessByCodes(['system:sms-template:preview']);
  const [items, setItems] = useState<SmsTemplate[]>([]);
  const [loading, setLoading] = useState(false);
  const [toggling, setToggling] = useState<string | null>(null);

  const [editorRow, setEditorRow] = useState<SmsTemplate | null>(null);
  const [editorOpen, setEditorOpen] = useState(false);
  const [editorLoading, setEditorLoading] = useState(false);
  const [drafts, setDrafts] = useState<DraftMap>(EMPTY_DRAFTS);
  const [baseline, setBaseline] = useState<DraftMap>(EMPTY_DRAFTS);
  const [overrides, setOverrides] = useState<Record<ContentLang, boolean>>({
    zh: false,
    en: false,
  });
  const [activeLang, setActiveLang] = useState<ContentLang>('zh');
  const [providerTemplateId, setProviderTemplateId] = useState('');
  const [providerTemplateIdBaseline, setProviderTemplateIdBaseline] =
    useState('');

  const [previewRow, setPreviewRow] = useState<SmsTemplate | null>(null);
  const [previewLang, setPreviewLang] = useState<ContentLang>('zh');
  const [previewData, setPreviewData] = useState<SmsTemplatePreview | null>(
    null,
  );
  const [sendOpen, setSendOpen] = useState(false);
  const [sendTo, setSendTo] = useState('');
  const [testing, setTesting] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const data = await listSmsTemplatesApi();
      setItems(data ?? []);
    } catch {
      setItems([]);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const dirtyLangs = useMemo(
    () =>
      CONTENT_LANGS.filter(
        (lang) => drafts[lang].content.trim() !== baseline[lang].content.trim(),
      ),
    [baseline, drafts],
  );
  const providerIdDirty =
    providerTemplateId.trim() !== providerTemplateIdBaseline.trim();
  const isDirty = dirtyLangs.length > 0 || providerIdDirty;

  const openEditor = async (row: SmsTemplate) => {
    setEditorRow(row);
    setActiveLang('zh');
    setDrafts(EMPTY_DRAFTS);
    setBaseline(EMPTY_DRAFTS);
    setOverrides({ zh: false, en: false });
    setProviderTemplateId(row.providerTemplateId);
    setProviderTemplateIdBaseline(row.providerTemplateId);
    setEditorOpen(true);
    setEditorLoading(true);
    try {
      const [zh, en] = await Promise.all([
        getSmsTemplateContentApi(row.code, 'zh'),
        getSmsTemplateContentApi(row.code, 'en'),
      ]);
      const nextDrafts: DraftMap = {
        zh: draftFromContent(zh),
        en: draftFromContent(en),
      };
      setDrafts(nextDrafts);
      setBaseline(nextDrafts);
      setOverrides({ zh: zh.overridden, en: en.overridden });
    } catch {
      message.error(t('system.smsTemplate.loadFailed'));
      setEditorOpen(false);
    } finally {
      setEditorLoading(false);
    }
  };

  const updateDraft = (lang: ContentLang, patch: Partial<ContentDraft>) => {
    setDrafts((previous) => ({
      ...previous,
      [lang]: { ...previous[lang], ...patch },
    }));
  };

  /** The provider template id is scene-level and rides along with a content
   * save; when only the id changed, one save with the effective content of
   * the active language persists it. A save that normalizes to the code
   * default keeps the id — the backend only deletes the override row when no
   * provider id is supplied at all. */
  const saveProviderTemplateIdWith = (row: SmsTemplate, lang: ContentLang) =>
    saveSmsTemplateContentApi(row.code, {
      lang,
      content: drafts[lang].content,
      providerTemplateId: providerTemplateId.trim(),
    });

  const handleSave = async () => {
    if (!editorRow) return;
    if (!isDirty) {
      setEditorOpen(false);
      return;
    }
    for (const lang of dirtyLangs) {
      if (!drafts[lang].content.trim()) {
        setActiveLang(lang);
        message.error(t('system.smsTemplate.contentRequired'));
        return;
      }
    }
    try {
      if (dirtyLangs.length === 0) {
        // Only the provider template id changed.
        await saveProviderTemplateIdWith(editorRow, activeLang);
      } else {
        for (let index = 0; index < dirtyLangs.length; index += 1) {
          const lang = dirtyLangs[index];
          const payload = { lang, content: drafts[lang].content };
          // Attach the id to the first save so it lands atomically with a
          // content write; subsequent saves leave it untouched.
          await saveSmsTemplateContentApi(
            editorRow.code,
            index === 0 && providerIdDirty
              ? { ...payload, providerTemplateId: providerTemplateId.trim() }
              : payload,
          );
        }
      }
      message.success(t('system.smsTemplate.saved'));
      setEditorOpen(false);
      await load();
    } catch {
      message.error(t('system.smsTemplate.saveFailed'));
    }
  };

  const handleToggle = async (row: SmsTemplate, enabled: boolean) => {
    setToggling(row.code);
    try {
      await setSmsTemplateEnabledApi(row.code, enabled);
      message.success(t('system.smsTemplate.enabledUpdated'));
      await load();
    } catch {
      // The request layer already surfaces the server's error message.
    } finally {
      setToggling(null);
    }
  };

  const handleReset = async (row: SmsTemplate) => {
    try {
      await resetSmsTemplateApi(row.code);
      message.success(t('system.smsTemplate.resetDone'));
      await load();
    } catch {
      // The request layer already surfaces the server's error message.
    }
  };

  const handleResetLang = async (lang: ContentLang) => {
    if (!editorRow) return;
    try {
      await resetSmsTemplateApi(editorRow.code, lang);
      const content = await getSmsTemplateContentApi(editorRow.code, lang);
      const draft = draftFromContent(content);
      setDrafts((previous) => ({ ...previous, [lang]: draft }));
      setBaseline((previous) => ({ ...previous, [lang]: draft }));
      setOverrides((previous) => ({ ...previous, [lang]: content.overridden }));
      message.success(t('system.smsTemplate.resetDone'));
      await load();
    } catch {
      message.error(t('system.smsTemplate.saveFailed'));
    }
  };

  const loadPreview = useCallback(async (code: string, lang: ContentLang) => {
    try {
      const data = await previewSmsTemplateApi(code, lang);
      setPreviewData(data);
    } catch {
      setPreviewData(null);
    }
  }, []);

  const openPreview = (row: SmsTemplate) => {
    setPreviewRow(row);
    setPreviewLang('zh');
    setPreviewData(null);
    setSendTo('');
    setSendOpen(false);
    void loadPreview(row.code, 'zh');
  };

  const changePreviewLang = (lang: ContentLang) => {
    setPreviewLang(lang);
    if (previewRow) void loadPreview(previewRow.code, lang);
  };

  const handleSendTest = async () => {
    if (!previewRow) return;
    const phone = sendTo.trim();
    if (!phone) {
      message.error(t('system.smsTemplate.testPhoneRequired'));
      return;
    }
    if (!PHONE_MAINLAND.test(phone) && !PHONE_E164.test(phone)) {
      message.error(t('system.smsTemplate.testPhoneInvalid'));
      return;
    }
    setTesting(true);
    try {
      await testSmsTemplateApi(previewRow.code, phone, previewLang);
      message.success(t('system.smsTemplate.testSent'));
      setSendOpen(false);
    } catch {
      // The request layer already surfaces the server's error message.
    } finally {
      setTesting(false);
    }
  };

  const langLabel = (lang: string) =>
    t(`system.smsTemplate.langs.${lang}`, { defaultValue: lang });

  const categoryLabel = (category: string) =>
    t(`system.smsTemplate.categories.${category}`, { defaultValue: category });

  const switchTooltip = (row: SmsTemplate) => {
    if (row.disableLocked) return t('system.smsTemplate.disableLockedHint');
    return t('system.smsTemplate.toggleSendHint');
  };

  const card = (
    <Card className="table-card fit-list">
      <ListPagePanel headerTabs={headerTabs} title={t('system.smsTemplate.title')}>
        <TablePanel
          bordered
          className="list-page-table"
          columns={normalizeListColumns<SmsTemplate>([
            {
              title: t('system.smsTemplate.name'),
              dataIndex: 'name',
              width: 180,
              render: (value: string) => <span>{value}</span>,
            },
            {
              title: t('system.smsTemplate.code'),
              dataIndex: 'code',
              width: 200,
              render: (value: string) => (
                <Typography.Text code>{value}</Typography.Text>
              ),
            },
            {
              title: t('system.smsTemplate.category'),
              dataIndex: 'category',
              width: 120,
              render: (value: string) => (
                <Tag color={CATEGORY_COLORS[value] ?? 'default'}>
                  {categoryLabel(value)}
                </Tag>
              ),
            },
            {
              title: t('system.smsTemplate.providerTemplateId'),
              dataIndex: 'providerTemplateId',
              width: 160,
              render: (value: string) =>
                value ? (
                  <Typography.Text code>{value}</Typography.Text>
                ) : (
                  <Tag>{t('system.smsTemplate.defaultTag')}</Tag>
                ),
            },
            {
              title: t('system.smsTemplate.languages'),
              dataIndex: 'langs',
              width: 180,
              render: (_value: string[], row: SmsTemplate) =>
                row.langs.length ? (
                  <Space size={4} wrap>
                    {row.langs.map((lang) => (
                      <Tag color="blue" key={lang}>
                        {langLabel(lang)}
                      </Tag>
                    ))}
                  </Space>
                ) : (
                  <Tag>{t('system.smsTemplate.defaultTag')}</Tag>
                ),
            },
            {
              title: t('system.smsTemplate.status'),
              dataIndex: 'enabled',
              width: 120,
              align: 'center',
              ellipsis: false,
              render: (_value: boolean, row: SmsTemplate) => (
                <Tooltip title={switchTooltip(row)}>
                  <span>
                    <Switch
                      aria-label={t('system.smsTemplate.status')}
                      checked={row.enabled}
                      checkedChildren={t('common.enabled')}
                      disabled={!canToggle || row.disableLocked}
                      loading={toggling === row.code}
                      unCheckedChildren={t('common.disabled')}
                      onChange={(checked) => void handleToggle(row, checked)}
                    />
                  </span>
                </Tooltip>
              ),
            },
            {
              title: t('system.smsTemplate.updatedAt'),
              dataIndex: 'updatedAt',
              width: 180,
              render: (value: string | null) => (value ? formatDateTime(value) : null),
            },
            {
              title: t('common.actions'),
              key: 'actions',
              width: 150,
              render: (_value: unknown, row: SmsTemplate) => (
                <Space size={4}>
                  <Tooltip title={t('system.smsTemplate.edit')}>
                    <Button
                      aria-label={t('system.smsTemplate.edit')}
                      disabled={!canUpdate}
                      icon={<Pencil size={16} />}
                      type="text"
                      onClick={() => void openEditor(row)}
                    />
                  </Tooltip>
                  <Tooltip title={t('system.smsTemplate.preview')}>
                    <Button
                      aria-label={t('system.smsTemplate.preview')}
                      disabled={!canPreview}
                      icon={<Eye size={16} />}
                      type="text"
                      onClick={() => openPreview(row)}
                    />
                  </Tooltip>
                  <Tooltip
                    title={
                      row.overridden
                        ? t('system.smsTemplate.reset')
                        : t('system.smsTemplate.defaultTag')
                    }
                  >
                    <span>
                      <Popconfirm
                        title={t('system.smsTemplate.resetTitle', { name: row.name })}
                        description={t('system.smsTemplate.resetDescription')}
                        okText={t('common.confirm')}
                        cancelText={t('common.cancel')}
                        okButtonProps={{ danger: true }}
                        styles={{ root: { width: 400 } }}
                        onConfirm={() => void handleReset(row)}
                      >
                        <Button
                          aria-label={t('system.smsTemplate.reset')}
                          disabled={!canReset || !row.overridden}
                          icon={<RotateCcw size={16} />}
                          type="text"
                        />
                      </Popconfirm>
                    </span>
                  </Tooltip>
                </Space>
              ),
            },
          ])}
          dataSource={items}
          loading={loading}
          pagination={false}
          rowKey="code"
          scroll={{ x: 'max-content' }}
          sticky
        />
      </ListPagePanel>
    </Card>
  );

  return (
    <>
      {headerTabs ? card : <Page>{card}</Page>}

      <FormDrawer
        dirty={isDirty}
        okText={t('common.save')}
        open={editorOpen}
        title={
          <Space size={8}>
            <span>{t('system.smsTemplate.editorTitle')}</span>
            <Tag>{t('system.smsTemplate.systemTag')}</Tag>
          </Space>
        }
        width={600}
        onClose={() => setEditorOpen(false)}
        onOk={() => void handleSave()}
      >
        {editorRow ? (
          <Form layout="vertical">
            <Form.Item label={t('system.smsTemplate.name')}>
              <Input disabled value={editorRow.name} />
            </Form.Item>
            <Form.Item label={t('system.smsTemplate.code')}>
              <Input disabled value={editorRow.code} />
            </Form.Item>
            <Form.Item
              extra={t('system.smsTemplate.providerTemplateIdHint')}
              label={t('system.smsTemplate.providerTemplateId')}
            >
              <Input
                aria-label={t('system.smsTemplate.providerTemplateId')}
                placeholder="SMS_12345678"
                value={providerTemplateId}
                onChange={(event) => setProviderTemplateId(event.target.value)}
              />
            </Form.Item>
            <Form.Item>
              <Tabs
                activeKey={activeLang}
                items={CONTENT_LANGS.map((lang) => ({
                  key: lang,
                  label: (
                    <Space size={4}>
                      <span>{langLabel(lang)}</span>
                      {overrides[lang] ? (
                        <Tag color="blue">{t('system.smsTemplate.overriddenTag')}</Tag>
                      ) : null}
                    </Space>
                  ),
                }))}
                onChange={(key) => setActiveLang(key as ContentLang)}
              />
            </Form.Item>
            {!editorLoading ? (
              <>
                {overrides[activeLang] ? (
                  <div style={{ marginBottom: 12, textAlign: 'right' }}>
                    <Popconfirm
                      title={t('system.smsTemplate.resetLangTitle', {
                        lang: langLabel(activeLang),
                      })}
                      description={t('system.smsTemplate.resetLangDescription')}
                      okText={t('common.confirm')}
                      cancelText={t('common.cancel')}
                      okButtonProps={{ danger: true }}
                      styles={{ root: { width: 400 } }}
                      onConfirm={() => void handleResetLang(activeLang)}
                    >
                      <Button
                        icon={<RotateCcw size={14} />}
                        size="small"
                      >
                        {t('system.smsTemplate.resetLang')}
                      </Button>
                    </Popconfirm>
                  </div>
                ) : null}
                <Form.Item label={t('system.smsTemplate.content')} required>
                  <Input.TextArea
                    aria-label={t('system.smsTemplate.content')}
                    placeholder={t('system.smsTemplate.contentPlaceholder')}
                    rows={4}
                    value={drafts[activeLang].content}
                    onChange={(event) =>
                      updateDraft(activeLang, { content: event.target.value })
                    }
                  />
                </Form.Item>
                {editorRow.variables.length > 0 ? (
                  <Form.Item
                    extra={t('system.smsTemplate.variablesHint')}
                    label={t('system.smsTemplate.variables')}
                  >
                    <Space size={8} wrap>
                      {editorRow.variables.map((variable) => {
                        const description =
                          variable.description[activeLang] ??
                          variable.description.zh ??
                          '';
                        return (
                          <Tooltip key={variable.name} title={description}>
                            <Button
                              size="small"
                              type="dashed"
                              onClick={() => {
                                const token = `{{${variable.name}}}`;
                                void navigator.clipboard?.writeText(token).catch(() => undefined);
                                message.success(
                                  t('system.smsTemplate.variableCopied', {
                                    name: token,
                                  }),
                                );
                              }}
                            >
                              {`{{${variable.name}}}`}
                            </Button>
                          </Tooltip>
                        );
                      })}
                    </Space>
                  </Form.Item>
                ) : null}
              </>
            ) : null}
          </Form>
        ) : null}
      </FormDrawer>

      {/* 预览窗口：短信是纯文本，直接展示渲染后的内容（与服务商下发一致）。
          布局与邮件预览一致：只有一行工具栏（语言切换 / 发送测试 / 关闭）加
          正文，不显示模板名、编码等短信内容以外的信息；复用邮件预览弹窗的
          紧凑容器样式（贴合内容 + 底部一线留白衬圆角）。 */}
      <Modal
        centered
        className="mail-template-preview-modal"
        closable={false}
        destroyOnHidden
        footer={null}
        open={previewRow !== null}
        width={520}
        onCancel={() => setPreviewRow(null)}
      >
        {previewRow ? (
          <div className="mail-template-preview">
            <div className="mail-template-preview-toolbar">
              <Select
                aria-label={t('system.smsTemplate.previewLanguage')}
                options={CONTENT_LANGS.map((lang) => ({
                  label: langLabel(lang),
                  value: lang,
                }))}
                style={{ width: 140 }}
                value={previewLang}
                onChange={(value: ContentLang) => changePreviewLang(value)}
              />
              {/* 短信没有「主题」概念（纯文本下发），这里不放邮件预览的
                  主题栏；加载状态由正文区的 loading 占位承担。 */}
              <div className="mail-template-preview-header-actions">
                <Tooltip title={t('system.smsTemplate.sendTest')}>
                  <Button
                    aria-label={t('system.smsTemplate.sendTest')}
                    disabled={!canTest}
                    icon={<PlugZap size={16} />}
                    type="text"
                    onClick={() => setSendOpen(true)}
                  />
                </Tooltip>
                <Tooltip title={t('common.close')}>
                  <Button
                    aria-label={t('common.close')}
                    icon={<X size={16} />}
                    type="text"
                    onClick={() => setPreviewRow(null)}
                  />
                </Tooltip>
              </div>
            </div>
            <div className="mail-template-preview-body">
              {previewData ? (
                <div className="sms-template-preview-text">{previewData.content}</div>
              ) : (
                <div className="mail-template-preview-loading">{t('common.loading')}</div>
              )}
            </div>
          </div>
        ) : null}
      </Modal>

      <Modal
        destroyOnHidden
        okButtonProps={{ loading: testing }}
        okText={t('system.smsTemplate.send')}
        open={sendOpen}
        title={t('system.smsTemplate.sendTest')}
        width={420}
        onCancel={() => setSendOpen(false)}
        onOk={() => void handleSendTest()}
      >
        <Input
          aria-label={t('system.smsTemplate.testPhone')}
          placeholder={t('system.smsTemplate.testPhonePlaceholder')}
          value={sendTo}
          onChange={(event) => setSendTo(event.target.value)}
          onPressEnter={() => void handleSendTest()}
        />
      </Modal>
    </>
  );
}
