import { cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('./FileThumb', () => ({
  FileThumb: ({ row }: { row: Record<string, unknown> }) => (
    <span data-testid="file-thumb">{String(row.name ?? '')}</span>
  ),
}));

import { FilePreviewCell } from './FilePreviewCell';

describe('FilePreviewCell', () => {
  afterEach(cleanup);

  it('renders the thumb inside a labelled preview button', () => {
    const onPreview = vi.fn();
    const row = { id: 1, name: '设计稿.png' };
    const { getByLabelText } = render(<FilePreviewCell onPreview={onPreview} row={row} />);

    const button = getByLabelText('预览 设计稿.png');
    expect(button.getAttribute('title')).toBe('预览');
    expect(document.querySelector('[data-testid="file-thumb"]')?.textContent).toBe('设计稿.png');
  });

  it('uses originalName over name for the label', () => {
    const onPreview = vi.fn();
    render(
      <FilePreviewCell onPreview={onPreview} row={{ id: 1, name: 'a.png', originalName: '原始.png' }} />,
    );

    expect(document.querySelector('button')?.getAttribute('aria-label')).toBe('预览 原始.png');
  });

  it('falls back to the bare preview label for anonymous rows', () => {
    const onPreview = vi.fn();
    render(<FilePreviewCell onPreview={onPreview} row={{ id: 2 }} />);

    expect(document.querySelector('button')?.getAttribute('aria-label')).toBe('预览');
  });

  it('calls onPreview with the row on click', () => {
    const onPreview = vi.fn();
    const row = { id: 3, name: 'x.png' };
    const { getByLabelText } = render(<FilePreviewCell onPreview={onPreview} row={row} />);

    fireEvent.click(getByLabelText('预览 x.png'));
    expect(onPreview).toHaveBeenCalledWith(row);
  });
});
