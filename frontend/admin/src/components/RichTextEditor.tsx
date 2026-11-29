import { useEffect, useMemo, useRef, useState, type ClipboardEvent, type ReactNode } from 'react';
import { Button, Input, Popover, Space, Tooltip } from 'antd';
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
  command: string;
  icon: ReactNode;
  label: string;
  value?: string;
}

function captureSelectionOffsets(editor: HTMLDivElement): [number, number] | null {
  const selection = window.getSelection();
  if (!selection?.rangeCount) return null;
  const range = selection.getRangeAt(0);
  if (!editor.contains(range.commonAncestorContainer)) return null;
  const before = document.createRange();
  before.selectNodeContents(editor);
  before.setEnd(range.startContainer, range.startOffset);
  const end = document.createRange();
  end.selectNodeContents(editor);
  end.setEnd(range.endContainer, range.endOffset);
  return [before.toString().length, end.toString().length];
}

function restoreSelectionOffsets(editor: HTMLDivElement, offsets: [number, number]) {
  const walker = document.createTreeWalker(editor, NodeFilter.SHOW_TEXT);
  const points: Array<{ node: Text; start: number; end: number }> = [];
  let length = 0;
  let node = walker.nextNode();
  while (node) {
    const text = node as Text;
    const start = length;
    length += text.length;
    points.push({ node: text, start, end: length });
    node = walker.nextNode();
  }
  const locate = (offset: number): [Node, number] => {
    const point = points.find((item) => offset <= item.end) || points.at(-1);
    if (!point) return [editor, 0];
    return [point.node, Math.min(offset - point.start, point.node.length)];
  };
  const range = document.createRange();
  const [startNode, startOffset] = locate(Math.min(offsets[0], length));
  range.setStart(startNode, startOffset);
  const [endNode, endOffset] = locate(Math.min(offsets[1], length));
  range.setEnd(endNode, endOffset);
  const selection = window.getSelection();
  selection?.removeAllRanges();
  selection?.addRange(range);
}

export function RichTextEditor({
  disabled = false,
  label,
  onChange,
  placeholder,
  value,
}: {
  disabled?: boolean;
  label: string;
  onChange?: (value: string) => void;
  placeholder?: string;
  value?: string;
}) {
  const { t } = useTranslation();
  const editorRef = useRef<HTMLDivElement>(null);
  const selectionRef = useRef<Range | null>(null);
  const [linkOpen, setLinkOpen] = useState(false);
  const [linkUrl, setLinkUrl] = useState('');

  useEffect(() => {
    const editor = editorRef.current;
    const next = sanitizeRichText(value);
    if (editor && editor.innerHTML !== next) editor.innerHTML = next;
  }, [value]);

  const emitChange = () => {
    const editor = editorRef.current;
    if (!editor) return;
    const sanitized = sanitizeRichText(editor.innerHTML);
    if (!hasRichTextContent(sanitized)) {
      if (editor.innerHTML) editor.innerHTML = '';
      onChange?.('');
      return;
    }
    if (editor.innerHTML !== sanitized) {
      const offsets = captureSelectionOffsets(editor);
      editor.innerHTML = sanitized;
      if (offsets) restoreSelectionOffsets(editor, offsets);
    }
    onChange?.(sanitized);
  };

  const runCommand = (command: string, commandValue?: string) => {
    editorRef.current?.focus();
    document.execCommand(command, false, commandValue);
    emitChange();
  };

  const actions: ToolbarAction[] = [
    { command: 'bold', icon: <Bold size={15} />, label: t('richText.bold') },
    { command: 'italic', icon: <Italic size={15} />, label: t('richText.italic') },
    { command: 'underline', icon: <Underline size={15} />, label: t('richText.underline') },
    { command: 'strikeThrough', icon: <Strikethrough size={15} />, label: t('richText.strikethrough') },
    { command: 'formatBlock', icon: <Heading2 size={15} />, label: t('richText.heading'), value: 'h2' },
    { command: 'insertUnorderedList', icon: <List size={15} />, label: t('richText.unorderedList') },
    { command: 'insertOrderedList', icon: <ListOrdered size={15} />, label: t('richText.orderedList') },
    { command: 'formatBlock', icon: <Quote size={15} />, label: t('richText.quote'), value: 'blockquote' },
    { command: 'removeFormat', icon: <RemoveFormatting size={15} />, label: t('richText.removeFormat') },
  ];

  const captureSelection = () => {
    const selection = window.getSelection();
    if (!selection?.rangeCount || !editorRef.current) return;
    const range = selection.getRangeAt(0);
    if (editorRef.current.contains(range.commonAncestorContainer)) selectionRef.current = range.cloneRange();
  };

  const applyLink = () => {
    const editor = editorRef.current;
    const range = selectionRef.current;
    const url = linkUrl.trim();
    editor?.focus();
    if (range) {
      const selection = window.getSelection();
      selection?.removeAllRanges();
      selection?.addRange(range);
    }
    if (!url) {
      document.execCommand('unlink');
    } else if (window.getSelection()?.isCollapsed) {
      const anchor = document.createElement('a');
      anchor.href = url;
      anchor.textContent = url;
      range?.insertNode(anchor);
      range?.setStartAfter(anchor);
      range?.collapse(true);
      if (range) window.getSelection()?.removeAllRanges();
      if (range) window.getSelection()?.addRange(range);
    } else {
      document.execCommand('createLink', false, url);
    }
    setLinkOpen(false);
    setLinkUrl('');
    emitChange();
  };

  const handlePaste = (event: ClipboardEvent<HTMLDivElement>) => {
    event.preventDefault();
    const html = event.clipboardData.getData('text/html');
    if (html) document.execCommand('insertHTML', false, sanitizeRichText(html));
    else document.execCommand('insertText', false, event.clipboardData.getData('text/plain'));
    emitChange();
  };

  const linkButton = (
    <Button
      aria-label={t('richText.link')}
      disabled={disabled}
      icon={<Link2 size={15} />}
      onMouseDown={(event) => event.preventDefault()}
      onClick={() => {
        captureSelection();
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
          <Tooltip key={action.label} title={action.label}>
            <Button
              aria-label={action.label}
              disabled={disabled}
              icon={action.icon}
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => runCommand(action.command, action.value)}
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
                placeholder={t('richText.linkUrlPlaceholder')}
                value={linkUrl}
              />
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
      <div
        aria-label={label}
        aria-multiline="true"
        className="rich-text-editor-input"
        contentEditable={!disabled}
        data-placeholder={placeholder}
        onBlur={emitChange}
        onInput={emitChange}
        onPaste={handlePaste}
        ref={editorRef}
        role="textbox"
        spellCheck
        suppressContentEditableWarning
      />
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
