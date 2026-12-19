import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FileThumb } from './FileThumb';

const apiMocks = vi.hoisted(() => ({
  getFileContentBlobApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  getFileContentBlobApi: apiMocks.getFileContentBlobApi,
  storageFileContentUrl: (id: number) => `/api/system/files/${id}/content`,
}));

beforeEach(() => {
  apiMocks.getFileContentBlobApi.mockReset();
  // jsdom 没有实现 object URL API，这里给出可断言的替身。
  let seq = 0;
  Object.defineProperty(URL, 'createObjectURL', {
    configurable: true,
    value: vi.fn(() => `blob:mock-${(seq += 1)}`),
  });
  Object.defineProperty(URL, 'revokeObjectURL', {
    configurable: true,
    value: vi.fn(),
  });
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe('FileThumb', () => {
  it('lazy-loads a public image from the content endpoint', () => {
    const { container } = render(
      <FileThumb
        row={{
          id: 7,
          originalName: 'photo.png',
          extension: 'png',
          mimeType: 'image/png',
          accessType: 'public',
        }}
      />,
    );
    const img = container.querySelector('img.file-thumb__img');
    expect(img).not.toBeNull();
    expect(img).toHaveAttribute('src', '/api/system/files/7/content');
    expect(img).toHaveAttribute('loading', 'lazy');
    expect(container.querySelector('.file-thumb__ext')).toBeNull();
    expect(apiMocks.getFileContentBlobApi).not.toHaveBeenCalled();
  });

  it('falls back to icon + extension when a public image fails to load', () => {
    const { container } = render(
      <FileThumb
        row={{
          id: 7,
          originalName: 'photo.png',
          extension: 'png',
          mimeType: 'image/png',
          accessType: 'public',
        }}
      />,
    );
    const img = container.querySelector('img.file-thumb__img');
    expect(img).not.toBeNull();
    fireEvent.error(img!);
    expect(container.querySelector('img')).toBeNull();
    expect(container.querySelector('.file-thumb__ext')?.textContent).toBe('PNG');
    expect(container.querySelector('.file-thumb')).toHaveAttribute('data-kind', 'image');
  });

  it('renders private images via an authenticated blob and revokes it on unmount', async () => {
    apiMocks.getFileContentBlobApi.mockResolvedValue(new Blob(['img'], { type: 'image/jpeg' }));
    const { container, unmount } = render(
      <FileThumb
        row={{
          id: 8,
          originalName: 'secret.jpg',
          extension: 'jpg',
          mimeType: 'image/jpeg',
          accessType: 'private',
        }}
      />,
    );
    await waitFor(() =>
      expect(container.querySelector('img.file-thumb__img')).not.toBeNull(),
    );
    expect(apiMocks.getFileContentBlobApi).toHaveBeenCalledWith(8);
    expect(container.querySelector('img.file-thumb__img')).toHaveAttribute('src', 'blob:mock-1');
    unmount();
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:mock-1');
  });

  it('falls back to icon + extension when the private blob request fails', async () => {
    apiMocks.getFileContentBlobApi.mockRejectedValue(new Error('nope'));
    const { container } = render(
      <FileThumb
        row={{
          id: 8,
          originalName: 'secret.jpg',
          extension: 'jpg',
          mimeType: 'image/jpeg',
          accessType: 'private',
        }}
      />,
    );
    await waitFor(() =>
      expect(apiMocks.getFileContentBlobApi).toHaveBeenCalledWith(8),
    );
    expect(container.querySelector('img')).toBeNull();
    expect(container.querySelector('.file-thumb__ext')?.textContent).toBe('JPG');
  });

  it('does not render an image for non-image public files', () => {
    const { container } = render(
      <FileThumb
        row={{
          id: 9,
          originalName: 'report.pdf',
          extension: 'pdf',
          mimeType: 'application/pdf',
          accessType: 'public',
        }}
      />,
    );
    expect(container.querySelector('img')).toBeNull();
    expect(container.querySelector('.file-thumb__ext')?.textContent).toBe('PDF');
    expect(container.querySelector('.file-thumb')).toHaveAttribute('data-kind', 'pdf');
    expect(apiMocks.getFileContentBlobApi).not.toHaveBeenCalled();
  });

  it('derives the extension label from originalName when extension is absent', () => {
    const { container } = render(
      <FileThumb
        row={{
          id: 10,
          originalName: 'notes.md',
          mimeType: 'text/markdown',
          accessType: 'public',
        }}
      />,
    );
    expect(container.querySelector('img')).toBeNull();
    expect(container.querySelector('.file-thumb__ext')?.textContent).toBe('MD');
  });

  it('treats octet-stream images by extension and omits the label when unknown', () => {
    const { container, rerender } = render(
      <FileThumb
        row={{
          id: 11,
          originalName: 'scan.webp',
          extension: 'webp',
          mimeType: 'application/octet-stream',
          accessType: 'public',
        }}
      />,
    );
    expect(container.querySelector('img')?.getAttribute('src')).toBe(
      '/api/system/files/11/content',
    );

    rerender(<FileThumb row={{ id: 12, originalName: 'README', accessType: 'public' }} />);
    expect(container.querySelector('img')).toBeNull();
    expect(container.querySelector('.file-thumb__ext')).toBeNull();
  });
});
