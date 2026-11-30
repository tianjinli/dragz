import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FileUploadModal } from './FileUploadModal';

const apiMocks = vi.hoisted(() => ({ uploadFileApi: vi.fn() }));

vi.mock('@/api/system', () => ({ uploadFileApi: apiMocks.uploadFileApi }));

function fileFrom(name: string, type = 'application/pdf') {
  return new File(['content'], name, { type });
}

/** jsdom's ClipboardEvent ignores `clipboardData` in its init dict. */
function pasteFiles(files: File[], items: File[] = files) {
  const event = new Event('paste', { bubbles: true, cancelable: true }) as Event & {
    clipboardData: unknown;
  };
  event.clipboardData = {
    files,
    items: items.map((file) => ({ getAsFile: () => file, kind: 'file', type: file.type })),
  };
  document.dispatchEvent(event);
}

function renderModal() {
  const onClose = vi.fn();
  const onFinished = vi.fn();
  const view = render(
    <FileUploadModal open onClose={onClose} onFinished={onFinished} />,
  );
  return { ...view, onClose, onFinished };
}

describe('FileUploadModal', () => {
  beforeEach(() => {
    apiMocks.uploadFileApi.mockReset().mockResolvedValue(undefined);
  });

  afterEach(cleanup);

  it('stages pasted files and uploads them only after confirmation', async () => {
    const { onClose, onFinished } = renderModal();

    pasteFiles([fileFrom('报告.pdf')]);
    await waitFor(() => expect(screen.getAllByLabelText('文件名')).toHaveLength(1));
    expect(apiMocks.uploadFileApi).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: '确认上传' }));
    await waitFor(() => expect(apiMocks.uploadFileApi).toHaveBeenCalledTimes(1));
    expect(onFinished).toHaveBeenCalled();
    await waitFor(() => expect(onClose).toHaveBeenCalled());
  });

  it('stages an image taken from the clipboard', async () => {
    renderModal();

    const image = fileFrom('image.png', 'image/png');
    pasteFiles([], [image]);

    await waitFor(() => expect(screen.getAllByLabelText('文件名')).toHaveLength(1));
    expect(screen.getAllByLabelText('文件名')[0]).toHaveValue('image.png');
  });

  it('renames an item and uploads the new name', async () => {
    renderModal();

    pasteFiles([fileFrom('report.pdf')]);
    const nameField = await screen.findByLabelText('文件名');
    fireEvent.change(nameField, { target: { value: '季度报告' } });
    fireEvent.click(screen.getByRole('button', { name: '确认上传' }));

    await waitFor(() => expect(apiMocks.uploadFileApi).toHaveBeenCalledTimes(1));
    const body = apiMocks.uploadFileApi.mock.calls[0][0] as FormData;
    // The original extension is kept when the typed name drops it.
    expect((body.get('file') as File).name).toBe('季度报告.pdf');
  });

  it('respects an extension typed in the new name', async () => {
    renderModal();

    pasteFiles([fileFrom('1.txt', 'text/plain')]);
    const nameField = await screen.findByLabelText('文件名');
    fireEvent.change(nameField, { target: { value: '2.doc' } });
    fireEvent.click(screen.getByRole('button', { name: '确认上传' }));

    await waitFor(() => expect(apiMocks.uploadFileApi).toHaveBeenCalledTimes(1));
    const body = apiMocks.uploadFileApi.mock.calls[0][0] as FormData;
    // The typed extension wins; no 2.doc.txt suffix.
    expect((body.get('file') as File).name).toBe('2.doc');
  });

  it('removes an item from the staged list', async () => {
    renderModal();

    pasteFiles([fileFrom('a.pdf'), fileFrom('b.pdf')]);
    await waitFor(() => expect(screen.getAllByLabelText('文件名')).toHaveLength(2));

    fireEvent.click(screen.getAllByRole('button', { name: '删除' })[0]);
    await waitFor(() => expect(screen.getAllByLabelText('文件名')).toHaveLength(1));
    expect(screen.getByLabelText('文件名')).toHaveValue('b.pdf');
  });

  it('keeps at most five items in the staged list', async () => {
    renderModal();

    pasteFiles(['1.pdf', '2.pdf', '3.pdf', '4.pdf', '5.pdf', '6.pdf'].map((name) => fileFrom(name)));

    await waitFor(() => expect(screen.getAllByLabelText('文件名')).toHaveLength(5));
    expect(screen.queryByDisplayValue('6.pdf')).toBeNull();
  });

  it('disables confirmation while the list is empty', () => {
    renderModal();

    expect(screen.getByRole('button', { name: '确认上传' })).toBeDisabled();
  });
});
