import { describe, expect, it } from 'vitest';
import {
  hasRichTextContent,
  richTextEquals,
  richTextToPlainText,
  sanitizeRichText,
} from './rich-text';

describe('sanitizeRichText', () => {
  it('keeps supported formatting and removes scripts and event handlers', () => {
    const html = sanitizeRichText(
      '<h2>标题</h2><p onclick="alert(1)">粗体<strong>正文</strong></p><script>alert(1)</script>',
    );

    expect(html).toContain('<h2>标题</h2>');
    expect(html).toContain('<strong>正文</strong>');
    expect(html).not.toContain('onclick');
    expect(html).not.toContain('<script');
  });

  it('removes unsafe link protocols and hardens new-tab links', () => {
    const html = sanitizeRichText(
      '<a href="javascript:alert(1)">bad</a><a href="https://example.com" target="_blank">safe</a>',
    );
    const container = document.createElement('div');
    container.innerHTML = html;

    expect(container.querySelector('a')?.hasAttribute('href')).toBe(false);
    expect(container.querySelectorAll('a')[1]).toHaveAttribute(
      'rel',
      'noopener noreferrer',
    );
  });
});

describe('richTextToPlainText', () => {
  it('converts paragraphs, line breaks and inline formatting to readable text', () => {
    expect(
      richTextToPlainText(
        '<p>第一段<strong>粗体</strong></p><p>第二行<br>第三行</p>',
      ),
    ).toBe('第一段粗体\n第二行\n第三行');
  });

  it('drops markup from empty content', () => {
    expect(richTextToPlainText('<p><br></p>')).toBe('');
    expect(hasRichTextContent('<ul><li><br></li></ul>')).toBe(false);
    expect(hasRichTextContent('<p>正文</p>')).toBe(true);
  });
});

describe('richTextEquals', () => {
  it('treats editor link re-serialization as unchanged', () => {
    // 租户成员邀请模板：默认正文是裸 href，Tiptap 会重排属性并补 target/rel。
    const stored =
      '<h2>您收到一份加入邀请</h2><p><a href="{{invite_url}}">接受邀请</a></p>';
    const fromEditor =
      '<h2>您收到一份加入邀请</h2><p><a target="_blank" rel="noopener noreferrer" href="{{invite_url}}">接受邀请</a></p>';
    expect(richTextEquals(stored, fromEditor)).toBe(true);
  });

  it('detects real content changes and treats empty markup as equal', () => {
    expect(richTextEquals('<p>正文</p>', '<p>修改后</p>')).toBe(false);
    expect(richTextEquals('<p><br></p>', '')).toBe(true);
  });
});
