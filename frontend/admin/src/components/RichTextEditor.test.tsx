import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { RichTextContent, RichTextEditor } from './RichTextEditor';

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe('RichTextEditor', () => {
  it('loads sanitized HTML and drops unsafe markup', () => {
    const { container } = render(
      <RichTextEditor
        label="正文"
        value={'<p>初始<strong>正文</strong></p><img src=x onerror="alert(1)"><script>alert(1)</script>'}
      />,
    );

    const editor = screen.getByRole('textbox', { name: '正文' });
    expect(editor).toHaveClass('rich-text-editor-input');
    expect(editor.innerHTML).toBe('<p>初始<strong>正文</strong></p>');
    expect(container.querySelector('img')).toBeNull();
    expect(container.querySelector('script')).toBeNull();
  });

  it('toggles a blockquote on and back off', async () => {
    const onChange = vi.fn();
    const { container } = render(
      <RichTextEditor label="正文" onChange={onChange} value="<p>正文</p>" />,
    );
    const quote = screen.getByRole('button', { name: '引用' });

    fireEvent.click(quote);
    await waitFor(() => expect(container.querySelector('blockquote')).not.toBeNull());
    expect(quote).toHaveAttribute('aria-pressed', 'true');
    expect(onChange).toHaveBeenLastCalledWith('<blockquote><p>正文</p></blockquote>');

    fireEvent.click(quote);
    await waitFor(() => expect(container.querySelector('blockquote')).toBeNull());
    expect(quote).toHaveAttribute('aria-pressed', 'false');
    expect(onChange).toHaveBeenLastCalledWith('<p>正文</p>');
  });

  it('shows the placeholder while the document is empty', () => {
    const { container } = render(<RichTextEditor label="正文" placeholder="请输入公告内容" />);

    const paragraph = container.querySelector('.rich-text-editor-input p');
    expect(paragraph).toHaveClass('is-editor-empty');
    expect(paragraph).toHaveAttribute('data-placeholder', '请输入公告内容');
  });

  it('sanitizes pasted HTML before inserting it', () => {
    const { container } = render(<RichTextEditor label="正文" />);
    const editor = screen.getByRole('textbox', { name: '正文' });

    fireEvent.paste(editor, {
      clipboardData: {
        getData: (type: string) =>
          type === 'text/html' ? '<p>粘贴<img src=x onerror="alert(1)"></p>' : '',
      },
    });

    expect(container.querySelector('img')).toBeNull();
    expect(editor.textContent).toContain('粘贴');
  });
});

describe('RichTextContent', () => {
  it('renders supported markup without executing embedded scripts', () => {
    const { container } = render(
      <RichTextContent html={'<h2>标题</h2><p>正文<script>alert(1)</script></p>'} />,
    );

    expect(screen.getByRole('heading', { name: '标题' })).toBeInTheDocument();
    expect(container).toHaveTextContent('正文');
    expect(container.querySelector('script')).toBeNull();
  });

  it('shows a placeholder for empty content', () => {
    render(<RichTextContent html="<p><br></p>" />);
    expect(screen.getByText('—')).toBeInTheDocument();
  });
});
