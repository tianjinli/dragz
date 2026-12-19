import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Button, Input, Popover, Space, Tooltip, Typography } from 'antd';
import { EditorContent, useEditor, useEditorState } from '@tiptap/react';
import StarterKit from '@tiptap/starter-kit';
import { Placeholder } from '@tiptap/extensions';
import {
  Bold,
  Heading2,
  Italic,
  Link2,
  List,
  ListOrdered,
  Quote,
  RemoveFormatting,
  Strikethrough,
  Underline,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { hasRichTextContent, sanitizeRichText } from '@/utils/rich-text';

interface ToolbarAction {
  key: string;
  icon: ReactNode;
  label: string;
  active?: boolean;
  disabled?: boolean;
  run: () => void;
}

export function RichTextEditor({
  disabled = false,
  label,
  onBlur,
  onChange,
  placeholder,
  value,
}: {
  disabled?: boolean;
  label: string;
  onBlur?: () => void;
  onChange?: (value: string) => void;
  placeholder?: string;
  value?: string;
}) {
  const { t } = useTranslation();
  const [linkOpen, setLinkOpen] = useState(false);
  const [linkUrl, setLinkUrl] = useState('');

  // The editor instance is created once, so callbacks/placeholder are read
  // through refs to always see the latest props.
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;
  const onBlurRef = useRef(onBlur);
  onBlurRef.current = onBlur;
  const placeholderRef = useRef(placeholder);
  placeholderRef.current = placeholder;
  const lastNotifiedRef = useRef(
    hasRichTextContent(value) ? sanitizeRichText(value) : '',
  );

  const extensions = useMemo(
    () => [
      StarterKit.configure({
        heading: { levels: [2, 3] },
        // StarterKit's trailing node would append an empty <p> to every
        // document that ends in a blockquote/list, and that empty paragraph
        // would be stored with the field value.
        trailingNode: false,
        link: {
          openOnClick: false,
          autolink: true,
          HTMLAttributes: { rel: 'noopener noreferrer', target: '_blank' },
        },
      }),
      Placeholder.configure({
        placeholder: () => placeholderRef.current ?? '',
      }),
    ],
    [],
  );

  const editor = useEditor({
    content: sanitizeRichText(value),
    editable: !disabled,
    extensions,
    editorProps: {
      attributes: {
        'aria-label': label,
        'aria-multiline': 'true',
        class: 'rich-text-editor-input',
        role: 'textbox',
      },
      transformPastedHTML: (html) => sanitizeRichText(html),
    },
    onUpdate: ({ editor: current }) => {
      const html = current.getHTML();
      const next = hasRichTextContent(html) ? html : '';
      if (next === lastNotifiedRef.current) return;
      lastNotifiedRef.current = next;
      onChangeRef.current?.(next);
    },
  });

  useEffect(() => {
    editor?.setEditable(!disabled);
  }, [disabled, editor]);

  useEffect(() => {
    if (!editor) return;
    const handleBlur = () => onBlurRef.current?.();
    editor.on('blur', handleBlur);
    return () => {
      editor.off('blur', handleBlur);
    };
  }, [editor]);

  // Keep the editor in sync with the form value without fighting the user:
  // while the editor is focused the document is the source of truth.
  useEffect(() => {
    if (!editor || editor.isFocused) return;
    const next = hasRichTextContent(value) ? sanitizeRichText(value) : '';
    const currentHtml = editor.getHTML();
    if (
      next === currentHtml ||
      (!hasRichTextContent(next) && !hasRichTextContent(currentHtml))
    )
      return;
    lastNotifiedRef.current = next;
    editor.commands.setContent(next, { emitUpdate: false });
  }, [editor, value]);

  const state = useEditorState({
    editor,
    selector: ({ editor: current }) =>
      current
        ? {
            bold: current.isActive('bold'),
            italic: current.isActive('italic'),
            underline: current.isActive('underline'),
            strike: current.isActive('strike'),
            heading: current.isActive('heading', { level: 2 }),
            bulletList: current.isActive('bulletList'),
            orderedList: current.isActive('orderedList'),
            blockquote: current.isActive('blockquote'),
            link: current.isActive('link'),
            canBold: current.can().toggleBold(),
            canItalic: current.can().toggleItalic(),
            canUnderline: current.can().toggleUnderline(),
            canStrike: current.can().toggleStrike(),
            canHeading: current.can().toggleHeading({ level: 2 }),
            canBulletList: current.can().toggleBulletList(),
            canOrderedList: current.can().toggleOrderedList(),
            canBlockquote: current.can().toggleBlockquote(),
          }
        : null,
  });

  const actions: ToolbarAction[] = editor && state
    ? [
        {
          key: 'bold',
          icon: <Bold size={15} />,
          label: t('richText.bold'),
          active: state.bold,
          disabled: !state.canBold,
          run: () => editor.chain().focus().toggleBold().run(),
        },
        {
          key: 'italic',
          icon: <Italic size={15} />,
          label: t('richText.italic'),
          active: state.italic,
          disabled: !state.canItalic,
          run: () => editor.chain().focus().toggleItalic().run(),
        },
        {
          key: 'underline',
          icon: <Underline size={15} />,
          label: t('richText.underline'),
          active: state.underline,
          disabled: !state.canUnderline,
          run: () => editor.chain().focus().toggleUnderline().run(),
        },
        {
          key: 'strike',
          icon: <Strikethrough size={15} />,
          label: t('richText.strikethrough'),
          active: state.strike,
          disabled: !state.canStrike,
          run: () => editor.chain().focus().toggleStrike().run(),
        },
        {
          key: 'heading',
          icon: <Heading2 size={15} />,
          label: t('richText.heading'),
          active: state.heading,
          disabled: !state.canHeading,
          run: () => editor.chain().focus().toggleHeading({ level: 2 }).run(),
        },
        {
          key: 'bulletList',
          icon: <List size={15} />,
          label: t('richText.unorderedList'),
          active: state.bulletList,
          disabled: !state.canBulletList,
          run: () => editor.chain().focus().toggleBulletList().run(),
        },
        {
          key: 'orderedList',
          icon: <ListOrdered size={15} />,
          label: t('richText.orderedList'),
          active: state.orderedList,
          disabled: !state.canOrderedList,
          run: () => editor.chain().focus().toggleOrderedList().run(),
        },
        {
          key: 'blockquote',
          icon: <Quote size={15} />,
          label: t('richText.quote'),
          active: state.blockquote,
          disabled: !state.canBlockquote,
          run: () => editor.chain().focus().toggleBlockquote().run(),
        },
        {
          key: 'removeFormat',
          icon: <RemoveFormatting size={15} />,
          label: t('richText.removeFormat'),
          run: () => editor.chain().focus().unsetAllMarks().clearNodes().run(),
        },
      ]
    : [];

  const applyLink = () => {
    if (!editor) return;
    const url = linkUrl.trim();
    const chain = editor.chain().focus().extendMarkRange('link');
    if (url) chain.setLink({ href: url }).run();
    else chain.unsetLink().run();
    setLinkOpen(false);
    setLinkUrl('');
  };

  const linkButton = (
    <Button
      aria-label={t('richText.link')}
      aria-pressed={Boolean(state?.link)}
      className={state?.link ? 'is-active' : undefined}
      disabled={disabled || !editor}
      icon={<Link2 size={15} />}
      onMouseDown={(event) => event.preventDefault()}
      onClick={() => {
        setLinkUrl(editor?.getAttributes('link').href ?? '');
        setLinkOpen(true);
      }}
      size="small"
      type="text"
    />
  );

  return (
    <div className={`rich-text-editor${disabled ? ' is-disabled' : ''}`}>
      <div className="rich-text-editor-toolbar" role="toolbar" aria-label={label}>
        {actions.map((action) => (
          <Tooltip key={action.key} title={action.label}>
            <Button
              aria-label={action.label}
              aria-pressed={Boolean(action.active)}
              className={action.active ? 'is-active' : undefined}
              disabled={disabled || action.disabled}
              icon={action.icon}
              onMouseDown={(event) => event.preventDefault()}
              onClick={action.run}
              size="small"
              type="text"
            />
          </Tooltip>
        ))}
        <Popover
          content={
            <div className="rich-text-link-popover">
              <Input
                aria-label={t('richText.linkUrl')}
                onChange={(event) => setLinkUrl(event.target.value)}
                onPressEnter={applyLink}
                value={linkUrl}
              />
              <Typography.Text className="rich-text-link-popover-extra" type="secondary">
                {t('richText.linkUrlPlaceholder')}
              </Typography.Text>
              <Space size={4}>
                <Button onClick={applyLink} size="small" type="primary">
                  {t('common.confirm')}
                </Button>
                <Button onClick={() => setLinkOpen(false)} size="small">
                  {t('common.cancel')}
                </Button>
              </Space>
            </div>
          }
          onOpenChange={setLinkOpen}
          open={linkOpen}
          trigger="click"
        >
          {linkButton}
        </Popover>
      </div>
      <EditorContent editor={editor} />
    </div>
  );
}

export function RichTextContent({ className, html }: { className?: string; html: unknown }) {
  const sanitized = useMemo(() => sanitizeRichText(html), [html]);
  if (!hasRichTextContent(html)) return <span className={className}>—</span>;
  return (
    <div
      className={`rich-text-content${className ? ` ${className}` : ''}`}
      dangerouslySetInnerHTML={{ __html: sanitized }}
    />
  );
}
