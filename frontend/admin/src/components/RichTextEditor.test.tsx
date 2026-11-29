import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { RichTextContent, RichTextEditor } from './RichTextEditor';

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe('RichTextEditor', () => {
  it('loads sanitized HTML and emits sanitized changes', () => {
    const onChange = vi.fn();
    const { container } = render(
      <RichTextEditor
        label="正文"
        onChange={onChange}
        value={'<p>初始<strong>正文</strong></p><img src=x onerror="alert(1)">'}
      />,
    );
    const editor = screen.getByRole('textbox', { name: '正文' });

    expect(editor.innerHTML).toBe('<p>初始<strong>正文</strong></p>');
    editor.innerHTML = '<p>修改<em>正文</em></p><script>alert(1)</script>';
    fireEvent.input(editor);

    expect(onChange).toHaveBeenLastCalledWith('<p>修改<em>正文</em></p>');
    expect(container.querySelector('script')).toBeNull();
  });

  it('sanitizes pasted HTML before inserting it', () => {
    const execCommand = vi.fn(() => true);
    Object.defineProperty(document, 'execCommand', {
      configurable: true,
      value: execCommand,
    });
    render(<RichTextEditor label="正文" />);

    fireEvent.paste(screen.getByRole('textbox', { name: '正文' }), {
      clipboardData: {
        getData: (type: string) =>
          type === 'text/html'
            ? '<p>粘贴<strong>正文</strong></p><img src=x onerror="alert(1)">'
            : '',
      },
    });

    expect(execCommand).toHaveBeenCalledWith(
      'insertHTML',
      false,
      '<p>粘贴<strong>正文</strong></p>',
    );
  });

  it('runs formatting commands from the toolbar', () => {
    const execCommand = vi.fn(() => true);
    Object.defineProperty(document, 'execCommand', {
      configurable: true,
      value: execCommand,
    });
    render(<RichTextEditor label="正文" />);

    fireEvent.click(screen.getByRole('button', { name: '加粗' }));

    expect(execCommand).toHaveBeenCalledWith('bold', false, undefined);
  });

  it('clears formatting-only content and reports an empty value', () => {
    const onChange = vi.fn();
    render(<RichTextEditor label="正文" onChange={onChange} />);
    const editor = screen.getByRole('textbox', { name: '正文' });

    editor.innerHTML = '<p><br></p>';
    fireEvent.input(editor);

    expect(onChange).toHaveBeenLastCalledWith('');
    expect(editor.innerHTML).toBe('');
  });
});

describe('RichTextContent', () => {
  it('renders supported markup without executing embedded scripts', () => {
    const { container } = render(
      <RichTextContent
        html={'<h2>标题</h2><p>正文<script>alert(1)</script></p>'}
      />,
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
