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
import { Eye, Pencil, RotateCcw, Send, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  getMailTemplateContentApi,
  listMailTemplatesApi,
  previewMailTemplateApi,
  resetMailTemplateApi,
  saveMailTemplateContentApi,
  setMailTemplateEnabledApi,
  testMailTemplateApi,
  type MailTemplate,
  type MailTemplateContent,
  type MailTemplatePreview,
} from '@/api/system';
import { FormDrawer } from '@/components/FormDrawer';
import { ListPagePanel } from '@/components/ListPagePanel';
import { Page } from '@/components/Page';
import { RichTextEditor } from '@/components/RichTextEditor';
import { TablePanel } from '@/components/TablePanel';
import { useMailGuard } from '@/hooks/useMailGuard';
import { hasAccessByCodes } from '@/stores/access';
import { formatDateTime } from '@/utils/format-time';
import { hasRichTextContent, richTextEquals } from '@/utils/rich-text';
import { normalizeListColumns } from '@/utils/table-columns';

const CONTENT_LANGS = ['zh', 'en'] as const;
type ContentLang = (typeof CONTENT_LANGS)[number];

interface TemplateDraft {
  subject: string;
  content: string;
  textContent: string;
}

type DraftMap = Record<ContentLang, TemplateDraft>;

const EMPTY_DRAFT: TemplateDraft = { subject: '', content: '', textContent: '' };

const EMPTY_DRAFTS: DraftMap = {
  zh: { ...EMPTY_DRAFT },
  en: { ...EMPTY_DRAFT },
};

const CATEGORY_COLORS: Record<string, string> = {
  security: 'blue',
  member: 'green',
  system: 'default',
};

function draftFromContent(content: MailTemplateContent): TemplateDraft {
  return {
    subject: content.subject,
    content: content.content,
    textContent: content.textContent,
  };
}

/** Rich text is compared semantically: Tiptap re-serializes the document
 * (attribute order, link rel/target, entity encoding), so a no-op edit or an
 * untouched editor can produce HTML that differs from the stored baseline by
 * bytes only. Both sides are canonicalized so byte-level churn never counts as
 * a change; an editor with no visible difference stays clean. */
function sameDraft(left: TemplateDraft, right: TemplateDraft) {
  return (
    left.subject === right.subject &&
    richTextEquals(left.content, right.content) &&
    left.textContent === right.textContent
  );
}

/**
 * 系统管理 → 邮件模板. The template catalogue is code-defined (codes,
 * categories, variables, HTML shell) and only the operator-editable fields live
 * in the database: per-language subject/body/text overrides. That is why this
 * page uses the custom list layout instead of ResourceCrudPage — rows can be
 * edited and reset, never created or deleted.
 */
export function MailTemplatePage({
  headerTabs,
}: {
  /** Group tabs supplied by 配置管理 when this page renders as a tab there. */
  headerTabs?: ReactNode;
} = {}) {
  const { t } = useTranslation();
  const canUpdate = hasAccessByCodes(['system:mail-template:update']);
  const canToggle = hasAccessByCodes(['system:mail-template:status']);
  const canReset = hasAccessByCodes(['system:mail-template:reset']);
  const canTest = hasAccessByCodes(['system:mail-template:test']);
  const canPreview =
    hasAccessByCodes(['system:mail-template:content']) &&
    hasAccessByCodes(['system:mail-template:preview']);
  const [items, setItems] = useState<MailTemplate[]>([]);
  const [loading, setLoading] = useState(false);
  const [toggling, setToggling] = useState<string | null>(null);

  const [editorRow, setEditorRow] = useState<MailTemplate | null>(null);
  const [editorOpen, setEditorOpen] = useState(false);
  const [editorLoading, setEditorLoading] = useState(false);
  const [drafts, setDrafts] = useState<DraftMap>(EMPTY_DRAFTS);
  const [baseline, setBaseline] = useState<DraftMap>(EMPTY_DRAFTS);
  const [overrides, setOverrides] = useState<Record<ContentLang, boolean>>({
    zh: false,
    en: false,
  });
  const [activeLang, setActiveLang] = useState<ContentLang>('zh');

  const [previewRow, setPreviewRow] = useState<MailTemplate | null>(null);
  const [previewLang, setPreviewLang] = useState<ContentLang>('zh');
  const [previewData, setPreviewData] = useState<MailTemplatePreview | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [sendOpen, setSendOpen] = useState(false);
  const [sendTo, setSendTo] = useState('');
  const [testing, setTesting] = useState(false);
  const { request: requestSendTest, modal: mailGuardModal } = useMailGuard({
    action: 'sendTest',
    onResume: () => setSendOpen(true),
  });

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const data = await listMailTemplatesApi();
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
    () => CONTENT_LANGS.filter((lang) => !sameDraft(drafts[lang], baseline[lang])),
    [baseline, drafts],
  );
  const isDirty = dirtyLangs.length > 0;

  const openEditor = async (row: MailTemplate) => {
    setEditorRow(row);
    setActiveLang('zh');
    setDrafts(EMPTY_DRAFTS);
    setBaseline(EMPTY_DRAFTS);
    setOverrides({ zh: false, en: false });
    setEditorOpen(true);
    setEditorLoading(true);
    try {
      const [zh, en] = await Promise.all([
        getMailTemplateContentApi(row.code, 'zh'),
        getMailTemplateContentApi(row.code, 'en'),
      ]);
      const nextDrafts: DraftMap = {
        zh: draftFromContent(zh),
        en: draftFromContent(en),
      };
      setDrafts(nextDrafts);
      setBaseline(nextDrafts);
      setOverrides({ zh: zh.overridden, en: en.overridden });
    } catch {
      message.error(t('system.mailTemplate.loadFailed'));
      setEditorOpen(false);
    } finally {
      setEditorLoading(false);
    }
  };

  const updateDraft = (lang: ContentLang, patch: Partial<TemplateDraft>) => {
    setDrafts((previous) => ({
      ...previous,
      [lang]: { ...previous[lang], ...patch },
    }));
  };

  const handleSave = async () => {
    if (!editorRow) return;
    if (dirtyLangs.length === 0) {
      setEditorOpen(false);
      return;
    }
    for (const lang of dirtyLangs) {
      const draft = drafts[lang];
      if (!draft.subject.trim()) {
        setActiveLang(lang);
        message.error(t('system.mailTemplate.subjectRequired'));
        return;
      }
      if (!hasRichTextContent(draft.content)) {
        setActiveLang(lang);
        message.error(t('system.mailTemplate.contentRequired'));
        return;
      }
    }
    try {
      for (const lang of dirtyLangs) {
        await saveMailTemplateContentApi(editorRow.code, {
          lang,
          subject: drafts[lang].subject.trim(),
          content: drafts[lang].content,
          textContent: drafts[lang].textContent,
        });
      }
      message.success(t('system.mailTemplate.saved'));
      setEditorOpen(false);
      await load();
    } catch {
      message.error(t('system.mailTemplate.saveFailed'));
    }
  };

  const handleToggle = async (row: MailTemplate, enabled: boolean) => {
    setToggling(row.code);
    try {
      await setMailTemplateEnabledApi(row.code, enabled);
      message.success(t('system.mailTemplate.enabledUpdated'));
      await load();
    } catch {
      // The request layer already surfaces the server's error message.
    } finally {
      setToggling(null);
    }
  };

  const handleReset = async (row: MailTemplate) => {
    try {
      await resetMailTemplateApi(row.code);
      message.success(t('system.mailTemplate.resetDone'));
      await load();
    } catch {
      // The request layer already surfaces the server's error message.
    }
  };

  const [resettingLang, setResettingLang] = useState(false);
  const handleResetLang = async (lang: ContentLang) => {
    if (!editorRow) return;
    setResettingLang(true);
    try {
      await resetMailTemplateApi(editorRow.code, lang);
      const content = await getMailTemplateContentApi(editorRow.code, lang);
      const draft = draftFromContent(content);
      setDrafts((previous) => ({ ...previous, [lang]: draft }));
      setBaseline((previous) => ({ ...previous, [lang]: draft }));
      setOverrides((previous) => ({ ...previous, [lang]: content.overridden }));
      message.success(t('system.mailTemplate.resetDone'));
      await load();
    } catch {
      message.error(t('system.mailTemplate.saveFailed'));
    } finally {
      setResettingLang(false);
    }
  };

  const loadPreview = useCallback(async (code: string, lang: ContentLang) => {
    setPreviewLoading(true);
    try {
      const data = await previewMailTemplateApi(code, lang);
      setPreviewData(data);
    } catch {
      setPreviewData(null);
    } finally {
      setPreviewLoading(false);
    }
  }, []);

  const openPreview = (row: MailTemplate) => {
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
    const to = sendTo.trim();
    if (!to) {
      message.error(t('system.mailTemplate.testEmailRequired'));
      return;
    }
    if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(to)) {
      message.error(t('system.mailTemplate.testEmailInvalid'));
      return;
    }
    setTesting(true);
    try {
      await testMailTemplateApi(previewRow.code, to, previewLang);
      message.success(t('system.mailTemplate.testSent'));
      setSendOpen(false);
    } catch {
      // The request layer already surfaces the server's error message.
    } finally {
      setTesting(false);
    }
  };

  const langLabel = (lang: string) =>
    t(`system.mailTemplate.langs.${lang}`, { defaultValue: lang });

  const categoryLabel = (category: string) =>
    t(`system.mailTemplate.categories.${category}`, { defaultValue: category });

  const switchTooltip = (row: MailTemplate) => {
    if (row.disableLocked) return t('system.mailTemplate.disableLockedHint');
    return t('system.mailTemplate.toggleSendHint');
  };

  const card = (
    <Card className="table-card fit-list">
      <ListPagePanel
        headerTabs={headerTabs}
        title={t('system.mailTemplate.title')}
      >
        <TablePanel
            bordered
            className="list-page-table"
            columns={normalizeListColumns<MailTemplate>([
              {
                title: t('system.mailTemplate.name'),
                dataIndex: 'name',
                width: 180,
                render: (value: string) => <span>{value}</span>,
              },
              {
                title: t('system.mailTemplate.code'),
                dataIndex: 'code',
                width: 200,
                render: (value: string) => (
                  <Typography.Text code>{value}</Typography.Text>
                ),
              },
              {
                title: t('system.mailTemplate.category'),
                dataIndex: 'category',
                width: 120,
                render: (value: string) => (
                  <Tag color={CATEGORY_COLORS[value] ?? 'default'}>
                    {categoryLabel(value)}
                  </Tag>
                ),
              },
              {
                title: t('system.mailTemplate.languages'),
                dataIndex: 'langs',
                width: 180,
                render: (_value: string[], row: MailTemplate) =>
                  row.langs.length ? (
                    <Space size={4} wrap>
                      {row.langs.map((lang) => (
                        <Tag color="blue" key={lang}>
                          {langLabel(lang)}
                        </Tag>
                      ))}
                    </Space>
                  ) : (
                    <Tag>{t('system.mailTemplate.defaultTag')}</Tag>
                  ),
              },
              {
                title: t('system.mailTemplate.status'),
                dataIndex: 'enabled',
                width: 120,
                align: 'center',
                render: (_value: boolean, row: MailTemplate) => (
                  <Tooltip title={switchTooltip(row)}>
                    <span>
                      <Switch
                        aria-label={t('system.mailTemplate.status')}
                        checked={row.enabled}
                        disabled={!canToggle || row.disableLocked}
                        loading={toggling === row.code}
                        onChange={(checked) => void handleToggle(row, checked)}
                      />
                    </span>
                  </Tooltip>
                ),
              },
              {
                title: t('system.mailTemplate.updatedAt'),
                dataIndex: 'updatedAt',
                width: 180,
                render: (value: string | null) => (value ? formatDateTime(value) : null),
              },
              {
                title: t('common.actions'),
                key: 'actions',
                width: 150,
                render: (_value: unknown, row: MailTemplate) => (
                  <Space size={4}>
                    <Tooltip title={t('system.mailTemplate.edit')}>
                      <Button
                        aria-label={t('system.mailTemplate.edit')}
                        disabled={!canUpdate}
                        icon={<Pencil size={16} />}
                        type="text"
                        onClick={() => void openEditor(row)}
                      />
                    </Tooltip>
                    <Tooltip title={t('system.mailTemplate.preview')}>
                      <Button
                        aria-label={t('system.mailTemplate.preview')}
                        disabled={!canPreview}
                        icon={<Eye size={16} />}
                        type="text"
                        onClick={() => openPreview(row)}
                      />
                    </Tooltip>
                    <Tooltip
                      title={
                        row.overridden
                          ? t('system.mailTemplate.reset')
                          : t('system.mailTemplate.defaultTag')
                      }
                    >
                      <span>
                        <Popconfirm
                          title={t('system.mailTemplate.resetTitle', { name: row.name })}
                          description={t('system.mailTemplate.resetDescription')}
                          okText={t('common.confirm')}
                          cancelText={t('common.cancel')}
                          okButtonProps={{ danger: true }}
                          disabled={!canReset || !row.overridden}
                          styles={{ root: { width: 400 } }}
                          onConfirm={() => void handleReset(row)}
                        >
                          <Button
                            aria-label={t('system.mailTemplate.reset')}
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
            <span>{t('system.mailTemplate.editorTitle')}</span>
            <Tag>{t('system.mailTemplate.systemTag')}</Tag>
          </Space>
        }
        width={600}
        onClose={() => setEditorOpen(false)}
        onOk={() => void handleSave()}
      >
        {editorRow ? (
          <Form layout="vertical">
            <Form.Item label={t('system.mailTemplate.name')}>
              <Input disabled value={editorRow.name} />
            </Form.Item>
            <Form.Item label={t('system.mailTemplate.code')}>
              <Input disabled value={editorRow.code} />
            </Form.Item>
            <Form.Item extra={t('system.mailTemplate.shellHint')}>
              <Tabs
                activeKey={activeLang}
                items={CONTENT_LANGS.map((lang) => ({
                  key: lang,
                  label: (
                    <Space size={4}>
                      <span>{langLabel(lang)}</span>
                      {overrides[lang] ? (
                        <Tag color="blue">{t('system.mailTemplate.overriddenTag')}</Tag>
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
                      title={t('system.mailTemplate.resetLangTitle', {
                        lang: langLabel(activeLang),
                      })}
                      description={t('system.mailTemplate.resetLangDescription')}
                      okText={t('common.confirm')}
                      cancelText={t('common.cancel')}
                      okButtonProps={{ danger: true }}
                      styles={{ root: { width: 400 } }}
                      onConfirm={() => void handleResetLang(activeLang)}
                    >
                      <Button
                        icon={<RotateCcw size={14} />}
                        loading={resettingLang}
                        size="small"
                      >
                        {t('system.mailTemplate.resetLang')}
                      </Button>
                    </Popconfirm>
                  </div>
                ) : null}
                <Form.Item
                  label={t('system.mailTemplate.subject')}
                  required
                >
                  <Input
                    aria-label={t('system.mailTemplate.subject')}
                    placeholder={t('system.mailTemplate.subjectPlaceholder')}
                    value={drafts[activeLang].subject}
                    onChange={(event) =>
                      updateDraft(activeLang, { subject: event.target.value })
                    }
                  />
                </Form.Item>
                <Form.Item label={t('system.mailTemplate.content')} required>
                  <RichTextEditor
                    label={t('system.mailTemplate.content')}
                    placeholder={t('system.mailTemplate.contentPlaceholder')}
                    value={drafts[activeLang].content}
                    onChange={(value) => updateDraft(activeLang, { content: value })}
                  />
                </Form.Item>
                <Form.Item
                  extra={t('system.mailTemplate.textContentHint')}
                  label={t('system.mailTemplate.textContent')}
                >
                  <Input.TextArea
                    aria-label={t('system.mailTemplate.textContent')}
                    placeholder={t('system.mailTemplate.textContentPlaceholder')}
                    rows={4}
                    value={drafts[activeLang].textContent}
                    onChange={(event) =>
                      updateDraft(activeLang, { textContent: event.target.value })
                    }
                  />
                </Form.Item>
                {editorRow.variables.length > 0 ? (
                  <Form.Item
                    extra={t('system.mailTemplate.variablesHint')}
                    label={t('system.mailTemplate.variables')}
                  >
                    <Space size={8} wrap>
                      {editorRow.variables.map((variable) => {
                        const description =
                          variable.description[activeLang] ??
                          variable.description.zh ??
                          '';
                        return (
                          <Tooltip
                            key={variable.name}
                            title={description}
                          >
                            <Button
                              size="small"
                              type="dashed"
                              onClick={() => {
                                const token = `{{${variable.name}}}`;
                                void navigator.clipboard?.writeText(token).catch(() => undefined);
                                message.success(
                                  t('system.mailTemplate.variableCopied', {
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

      {/* 预览窗口：深色画布直接嵌入真实邮件 HTML（与最终发送内容一致），
          顶部为语言切换 / 主题信息 / 发送测试，底部为关闭操作。 */}
      <Modal
        centered
        className="mail-template-preview-modal"
        closable={false}
        destroyOnHidden
        footer={null}
        open={previewRow !== null}
        width={880}
        onCancel={() => setPreviewRow(null)}
      >
        {previewRow ? (
          <div className="mail-template-preview">
            <div className="mail-template-preview-header">
              <div className="mail-template-preview-heading">
                <div className="mail-template-preview-title">
                  {t('system.mailTemplate.previewTitle')}
                </div>
                <div className="mail-template-preview-subtitle">
                  {previewRow.name} · {previewRow.code}
                </div>
              </div>
              <div className="mail-template-preview-header-actions">
                <Tooltip title={t('common.close')}>
                  <Button
                    aria-label={t('common.close')}
                    icon={<X size={16} />}
                    type="text"
                    onClick={() => setPreviewRow(null)}
                  />
                </Tooltip>
                <Tooltip title={t('system.mailTemplate.sendTest')}>
                  <Button
                    aria-label={t('system.mailTemplate.sendTest')}
                    disabled={!canTest}
                    icon={<Send size={16} />}
                    type="text"
                    onClick={() => requestSendTest(() => setSendOpen(true))}
                  />
                </Tooltip>
              </div>
            </div>
            <div className="mail-template-preview-toolbar">
              <Select
                aria-label={t('system.mailTemplate.previewLanguage')}
                options={CONTENT_LANGS.map((lang) => ({
                  label: langLabel(lang),
                  value: lang,
                }))}
                style={{ width: 140 }}
                value={previewLang}
                onChange={(value: ContentLang) => changePreviewLang(value)}
              />
              <span className="mail-template-preview-divider" />
              <span className="mail-template-preview-subject">
                {t('system.mailTemplate.previewSubject')}：{previewData?.subject ?? ''}
              </span>
              {previewLoading ? (
                <span className="mail-template-preview-loading-text">
                  {t('common.loading')}
                </span>
              ) : null}
            </div>
            <div className="mail-template-preview-body">
              {previewData ? (
                <iframe
                  sandbox=""
                  srcDoc={previewData.htmlBody}
                  className="mail-template-preview-frame"
                  title={t('system.mailTemplate.previewIframeTitle')}
                />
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
        okText={t('system.mailTemplate.send')}
        open={sendOpen}
        title={t('system.mailTemplate.sendTest')}
        width={420}
        onCancel={() => setSendOpen(false)}
        onOk={() => void handleSendTest()}
      >
        <Input
          aria-label={t('system.mailTemplate.testEmail')}
          placeholder={t('system.mailTemplate.testEmailPlaceholder')}
          value={sendTo}
          onChange={(event) => setSendTo(event.target.value)}
          onPressEnter={() => void handleSendTest()}
        />
      </Modal>
      {mailGuardModal}
    </>
  );
}
