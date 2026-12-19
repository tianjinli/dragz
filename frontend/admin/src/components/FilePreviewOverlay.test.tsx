import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { filePreviewKind, FilePreviewOverlay } from './FilePreviewOverlay';

const apiMocks = vi.hoisted(() => ({
  downloadFileApi: vi.fn(),
  getFileContentBlobApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  downloadFileApi: apiMocks.downloadFileApi,
  getFileContentBlobApi: apiMocks.getFileContentBlobApi,
  storageFileContentUrl: (id: number) => `/api/system/files/${id}/content`,
}));

describe('filePreviewKind', () => {
  it('classifies mime types and extensions', () => {
    expect(filePreviewKind({ id: 1, mimeType: 'image/png' })).toBe('image');
    expect(filePreviewKind({ id: 8, mimeType: 'audio/mpeg' })).toBe('audio');
    expect(filePreviewKind({ id: 10, mimeType: 'video/mp4' })).toBe('video');
    expect(filePreviewKind({ id: 11, extension: 'mp3' })).toBe('audio');
    expect(filePreviewKind({ id: 12, extension: 'mp4' })).toBe('video');
    expect(filePreviewKind({ id: 2, mimeType: 'application/pdf' })).toBe('pdf');
    expect(filePreviewKind({ id: 3, mimeType: 'text/plain' })).toBe('text');
    expect(filePreviewKind({ id: 4, mimeType: 'application/json' })).toBe('text');
    expect(filePreviewKind({ id: 5, extension: 'md' })).toBe('text');
    expect(filePreviewKind({ id: 6, extension: 'pdf' })).toBe('pdf');
    expect(filePreviewKind({ id: 7, mimeType: 'application/zip' })).toBe('other');
  });
});

describe('FilePreviewOverlay', () => {
  const baseFile = { id: 9, originalName: 'report.txt', mimeType: 'text/plain', size: 12 };
  const publicFile = { ...baseFile, accessType: 'public' };

  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn(async () => ({
      ok: true,
      text: async () => 'hello overlay',
    })));
    // jsdom 没有 createObjectURL，blob 预览需要它。
    vi.stubGlobal('URL', Object.assign(URL, {
      createObjectURL: vi.fn(() => 'blob:preview'),
      revokeObjectURL: vi.fn(),
    }));
    apiMocks.getFileContentBlobApi.mockResolvedValue(
      new Blob(['hello private blob'], { type: 'text/plain' }),
    );
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
    vi.unstubAllGlobals();
  });

  it('renders a public image through the direct content URL', () => {
    render(
      <FilePreviewOverlay
        file={{ ...publicFile, mimeType: 'image/png' }}
        onClose={vi.fn()}
      />,
    );
    expect(screen.getByRole('img')).toHaveAttribute(
      'src',
      '/api/system/files/9/content',
    );
    expect(apiMocks.getFileContentBlobApi).not.toHaveBeenCalled();
  });

  it('renders public audio and video through the direct content URL', () => {
    const { container } = render(
      <FilePreviewOverlay
        file={{ ...publicFile, mimeType: 'audio/mpeg' }}
        onClose={vi.fn()}
      />,
    );
    expect(container.querySelector('audio[controls]')).toHaveAttribute(
      'src',
      '/api/system/files/9/content',
    );

    cleanup();
    const videoView = render(
      <FilePreviewOverlay
        file={{ ...publicFile, mimeType: 'video/mp4' }}
        onClose={vi.fn()}
      />,
    );
    expect(videoView.container.querySelector('video[controls]')).toHaveAttribute(
      'src',
      '/api/system/files/9/content',
    );
  });

  it('renders a public pdf in an unsandboxed iframe', () => {
    const { container } = render(
      <FilePreviewOverlay
        file={{ ...publicFile, mimeType: 'application/pdf' }}
        onClose={vi.fn()}
      />,
    );
    const frame = container.querySelector('iframe');
    expect(frame).toHaveAttribute('src', '/api/system/files/9/content');
    // Chrome blocks its PDF viewer plugin inside any sandboxed frame.
    expect(frame).not.toHaveAttribute('sandbox');
  });

  it('renders a private pdf from the authenticated blob in an unsandboxed iframe', async () => {
    apiMocks.getFileContentBlobApi.mockResolvedValue(
      new Blob(['%PDF-1.4'], { type: 'application/pdf' }),
    );
    const { container } = render(
      <FilePreviewOverlay
        file={{ ...baseFile, mimeType: 'application/pdf', accessType: 'private' }}
        onClose={vi.fn()}
      />,
    );
    await waitFor(() => {
      const frame = container.querySelector('iframe');
      expect(frame).toHaveAttribute('src', 'blob:preview');
      expect(frame).not.toHaveAttribute('sandbox');
    });
    expect(apiMocks.getFileContentBlobApi).toHaveBeenCalledWith(9);
  });

  it('fetches and shows public text content', async () => {
    render(<FilePreviewOverlay file={publicFile} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByText('hello overlay')).toBeInTheDocument());
    expect(fetch).toHaveBeenCalledWith('/api/system/files/9/content');
  });

  it('previews private files via the authenticated inline blob', async () => {
    apiMocks.getFileContentBlobApi.mockResolvedValue(
      new Blob(['x'], { type: 'image/png' }),
    );
    const { container } = render(
      <FilePreviewOverlay
        file={{ ...baseFile, mimeType: 'image/png', accessType: 'private' }}
        onClose={vi.fn()}
      />,
    );
    await waitFor(() =>
      expect(container.querySelector('img')).toHaveAttribute('src', 'blob:preview'),
    );
    expect(apiMocks.getFileContentBlobApi).toHaveBeenCalledWith(9);
  });

  it('shows private text content from the blob', async () => {
    // jsdom 的 Blob 没有 text()，用带 text() 的替身模拟浏览器 Blob。
    apiMocks.getFileContentBlobApi.mockResolvedValue({
      text: async () => 'hello private blob',
    });
    render(
      <FilePreviewOverlay
        file={{ ...baseFile, accessType: 'private' }}
        onClose={vi.fn()}
      />,
    );
    await waitFor(() => expect(screen.getByText('hello private blob')).toBeInTheDocument());
    expect(fetch).not.toHaveBeenCalled();
  });

  it('offers download for other types', async () => {
    render(
      <FilePreviewOverlay
        file={{ ...baseFile, mimeType: 'application/zip' }}
        onClose={vi.fn()}
      />,
    );
    expect(screen.getByText(/暂不支持在线预览/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /下载/ }));
    expect(apiMocks.downloadFileApi).toHaveBeenCalledWith(9, 'report.txt');
  });

  it('toggles maximize and restores the preview panel', () => {
    const { container } = render(
      <FilePreviewOverlay
        file={{ ...publicFile, mimeType: 'application/pdf' }}
        onClose={vi.fn()}
      />,
    );
    const dialog = screen.getByRole('dialog');
    const frame = container.querySelector('iframe') as HTMLElement;
    expect(dialog).toHaveAttribute('data-maximized', 'false');
    expect(screen.getByRole('button', { name: '最大化' })).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '最大化' }));
    expect(dialog).toHaveAttribute('data-maximized', 'true');
    expect(frame.style.width).toBe('100%');
    expect(frame.style.height).toBe('calc(100vh - 80px)');

    fireEvent.click(screen.getByRole('button', { name: '还原' }));
    expect(dialog).toHaveAttribute('data-maximized', 'false');
    expect(screen.getByRole('button', { name: '最大化' })).toBeInTheDocument();
  });

  it('resets maximize when the previewed file changes', () => {
    const { rerender } = render(
      <FilePreviewOverlay
        file={{ ...publicFile, id: 1, mimeType: 'image/png' }}
        onClose={vi.fn()}
      />,
    );
    fireEvent.click(screen.getByRole('button', { name: '最大化' }));
    expect(screen.getByRole('dialog')).toHaveAttribute('data-maximized', 'true');

    rerender(
      <FilePreviewOverlay
        file={{ ...publicFile, id: 2, mimeType: 'image/png' }}
        onClose={vi.fn()}
      />,
    );
    expect(screen.getByRole('dialog')).toHaveAttribute('data-maximized', 'false');
  });

  it('closes on backdrop click and ESC but not on content click', () => {
    const onClose = vi.fn();
    const { container } = render(
      <FilePreviewOverlay
        file={{ ...baseFile, mimeType: 'application/zip' }}
        onClose={onClose}
      />,
    );
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));
    expect(onClose).toHaveBeenCalledTimes(1);
    // 点击内容面板不关闭
    const panel = container.querySelector('[role="dialog"] > div > div');
    fireEvent.click(panel as Element);
    expect(onClose).toHaveBeenCalledTimes(1);
    // 点击遮罩空白处关闭
    fireEvent.click(screen.getByRole('dialog'));
    expect(onClose).toHaveBeenCalledTimes(2);
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(onClose).toHaveBeenCalledTimes(3);
  });

  it('renders nothing without a file', () => {
    const { container } = render(<FilePreviewOverlay file={null} onClose={vi.fn()} />);
    expect(container).toBeEmptyDOMElement();
  });
});
