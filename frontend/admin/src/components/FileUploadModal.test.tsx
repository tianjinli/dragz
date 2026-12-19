import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { message } from 'antd';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FileUploadModal } from './FileUploadModal';
import type { UploadFn, UploadRequest } from '@/utils/upload';

const apiMocks = vi.hoisted(() => ({
  deleteFileApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  deleteFileApi: apiMocks.deleteFileApi,
}));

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

function fileFrom(name: string, size = 5, type = 'application/pdf') {
  const file = new File(['content'], name, { type });
  if (size !== 5) {
    // 避免为「超大文件」分配真实的大数组，只需 size 参与校验与展示。
    Object.defineProperty(file, 'size', { value: size });
  }
  return file;
}

/** 可手动放行的上传器，用来观察「上传中」状态。 */
function deferredUploader(onCall?: (req: UploadRequest) => void) {
  let release!: () => void;
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  const uploader: UploadFn = vi.fn(async (req) => {
    req.onProgress(50);
    onCall?.(req);
    await gate;
  });
  return { uploader, release };
}

function renderModal(
  uploader: UploadFn = vi.fn(async () => undefined),
  maxFileSizeMb?: number,
) {
  const onClose = vi.fn();
  const onFinished = vi.fn();
  const view = render(
    <FileUploadModal
      maxFileSizeMb={maxFileSizeMb}
      open
      onClose={onClose}
      onFinished={onFinished}
      uploader={uploader}
    />,
  );
  return { ...view, onClose, onFinished };
}

const rows = () => Array.from(document.querySelectorAll('.upload-row'));
const rowTexts = () => rows().map((row) => row.textContent ?? '');

describe('FileUploadModal', () => {
  beforeEach(() => {
    apiMocks.deleteFileApi.mockReset();
    apiMocks.deleteFileApi.mockResolvedValue(undefined);
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it('uploads a pasted file immediately with no confirm or cancel buttons', async () => {
    const uploader = vi.fn(async () => ({ id: 1 }));
    const { onClose, onFinished } = renderModal(uploader);

    expect(screen.queryByRole('button', { name: /确认上传/ })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /取\s*消/ })).not.toBeInTheDocument();

    pasteFiles([fileFrom('报告.pdf')]);
    await waitFor(() => expect(uploader).toHaveBeenCalledTimes(1));
    expect(uploader.mock.calls[0]?.[0]?.fileName).toBe('报告.pdf');
    await waitFor(() => expect(onFinished).toHaveBeenCalled());
    expect(await screen.findByText('已上传 1 个文件')).toBeInTheDocument();
    // 不自动关闭，用户能看到完成状态。
    expect(onClose).not.toHaveBeenCalled();
  });

  it('uploads files chosen through the hidden file input without confirmation', async () => {
    const uploader = vi.fn(async () => ({ id: 2 }));
    renderModal(uploader);
    const input = document.querySelector('input[type="file"]') as HTMLInputElement;
    expect(input).not.toBeNull();

    fireEvent.change(input, { target: { files: [fileFrom('picked.pdf')] } });
    await waitFor(() => expect(uploader).toHaveBeenCalledTimes(1));
    expect(uploader.mock.calls[0]?.[0]?.fileName).toBe('picked.pdf');
  });

  it('stages an image taken from the clipboard', async () => {
    renderModal();
    pasteFiles([], [fileFrom('image.png', 5, 'image/png')]);
    await waitFor(() => expect(rows()).toHaveLength(1));
    expect(rowTexts()[0]).toContain('image.png');
  });

  it('appends pasted files without dropping the existing ones', async () => {
    renderModal();
    pasteFiles([fileFrom('a.pdf')]);
    await waitFor(() => expect(rows()).toHaveLength(1));
    pasteFiles([fileFrom('b.pdf')]);
    await waitFor(() => expect(rows()).toHaveLength(2));
  });

  it('ignores a file with the same name and size that has not finished', async () => {
    const { uploader } = deferredUploader();
    renderModal(uploader);
    pasteFiles([fileFrom('dup.pdf')]);
    await waitFor(() => expect(rows()).toHaveLength(1));
    pasteFiles([fileFrom('dup.pdf')]);
    expect(rows()).toHaveLength(1);

    // 同名但大小不同仍可作为新条目加入。
    pasteFiles([fileFrom('dup.pdf', 99)]);
    await waitFor(() => expect(rows()).toHaveLength(2));
  });

  it('marks oversized files as failed and never uploads them', async () => {
    const uploader = vi.fn(async () => undefined);
    renderModal(uploader);

    pasteFiles([fileFrom('big.zip', 20 * 1024 * 1024 + 1)]);
    await waitFor(() =>
      expect(screen.getByText(/超过 20 MB/)).toBeInTheDocument(),
    );
    expect(uploader).not.toHaveBeenCalled();
    expect(screen.getByText('失败')).toBeInTheDocument();
  });

  it('uses the configured limit in the hint and the oversize check', async () => {
    const uploader = vi.fn(async () => undefined);
    renderModal(uploader, 7);

    // 副文案显示配置值，而不是写死的 20 MB。
    expect(
      screen.getByText(/单个文件不超过 7 MB/),
    ).toBeInTheDocument();
    expect(screen.queryByText(/20 MB/)).not.toBeInTheDocument();

    // 校验阈值同样跟随配置：8 MB 判超限，6 MB 自动上传。
    pasteFiles([fileFrom('over.zip', 7 * 1024 * 1024 + 1)]);
    await waitFor(() =>
      expect(screen.getByText(/超过 7 MB/)).toBeInTheDocument(),
    );
    pasteFiles([fileFrom('ok.pdf', 6 * 1024 * 1024)]);
    await waitFor(() => expect(uploader).toHaveBeenCalledTimes(1));
  });

  it('deletes the uploaded file when its row delete button is clicked', async () => {
    const uploader = vi.fn(async () => ({ id: 101 }));
    const { onFinished } = renderModal(uploader);
    pasteFiles([fileFrom('a.pdf')]);
    await waitFor(() => expect(screen.getByText('已完成')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(apiMocks.deleteFileApi).toHaveBeenCalledWith(101));
    expect(rows()).toHaveLength(0);
    // 上传成功 + 删除成功各通知一次列表刷新。
    await waitFor(() => expect(onFinished).toHaveBeenCalledTimes(2));
  });

  it('aborts an in-flight upload when its row is deleted', async () => {
    let signal: AbortSignal | undefined;
    const { uploader } = deferredUploader((req) => {
      signal = req.signal;
    });
    renderModal(uploader);
    pasteFiles([fileFrom('a.pdf')]);
    await waitFor(() =>
      expect(screen.getAllByText(/上传中/).length).toBeGreaterThan(0),
    );

    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(signal?.aborted).toBe(true));
    expect(rows()).toHaveLength(0);
    expect(apiMocks.deleteFileApi).not.toHaveBeenCalled();
  });

  it('clear list deletes every uploaded file and aborts pending uploads', async () => {
    let call = 0;
    const uploader = vi.fn(async () => {
      call += 1;
      return { id: 200 + call };
    });
    renderModal(uploader);
    pasteFiles([fileFrom('a.pdf'), fileFrom('b.pdf')]);
    await waitFor(() => expect(screen.getAllByText('已完成')).toHaveLength(2));

    fireEvent.click(screen.getByRole('button', { name: '清空列表' }));
    await waitFor(() => expect(apiMocks.deleteFileApi).toHaveBeenCalledTimes(2));
    expect(apiMocks.deleteFileApi).toHaveBeenCalledWith(201);
    expect(apiMocks.deleteFileApi).toHaveBeenCalledWith(202);
    expect(rows()).toHaveLength(0);
    expect(screen.queryByText(/共 2 个文件/)).not.toBeInTheDocument();
  });

  it('clear list aborts an uploading row without calling delete', async () => {
    let signal: AbortSignal | undefined;
    const { uploader } = deferredUploader((req) => {
      signal = req.signal;
    });
    renderModal(uploader);
    pasteFiles([fileFrom('a.pdf')]);
    await waitFor(() =>
      expect(screen.getAllByText(/上传中/).length).toBeGreaterThan(0),
    );

    fireEvent.click(screen.getByRole('button', { name: '清空列表' }));
    await waitFor(() => expect(signal?.aborted).toBe(true));
    expect(rows()).toHaveLength(0);
    expect(apiMocks.deleteFileApi).not.toHaveBeenCalled();
  });

  it('keeps a failed row after an upload error without a success toast', async () => {
    const uploader: UploadFn = vi.fn(async () => {
      throw new Error('network down');
    });
    renderModal(uploader);

    pasteFiles([fileFrom('a.pdf')]);
    await waitFor(() => expect(screen.getByText(/上传失败/)).toBeInTheDocument());
    expect(screen.queryByText(/已上传/)).not.toBeInTheDocument();
    expect(screen.queryByText(/network down/i)).not.toBeInTheDocument();
  });

  it('shows the server error message once instead of Network Error', async () => {
    const errorSpy = vi
      .spyOn(message, 'error')
      .mockImplementation((() => undefined) as never);
    const uploader: UploadFn = vi.fn(async () => {
      throw {
        isAxiosError: true,
        message: 'Network Error',
        response: { data: { code: 40005, message: '文件类型不允许上传' } },
      };
    });
    renderModal(uploader);

    pasteFiles([fileFrom('bad.exe')]);
    await waitFor(() =>
      expect(screen.getByText(/文件类型不允许上传/)).toBeInTheDocument(),
    );
    expect(errorSpy).toHaveBeenCalledTimes(1);
    expect(errorSpy).toHaveBeenCalledWith('文件类型不允许上传');
    expect(screen.queryByText(/Network Error/)).not.toBeInTheDocument();
  });

  it('explains a network failure instead of showing Network Error', async () => {
    const errorSpy = vi
      .spyOn(message, 'error')
      .mockImplementation((() => undefined) as never);
    const uploader: UploadFn = vi.fn(async () => {
      throw { isAxiosError: true, code: 'ERR_NETWORK', message: 'Network Error' };
    });
    renderModal(uploader);

    pasteFiles([fileFrom('a.pdf')]);
    await waitFor(() =>
      expect(screen.getByText(/网络异常，请检查网络连接后重试/)).toBeInTheDocument(),
    );
    expect(errorSpy).toHaveBeenCalledTimes(1);
    expect(screen.queryByText(/Network Error/)).not.toBeInTheDocument();
  });

  it('maps timeout and HTTP status failures to accurate messages', async () => {
    vi.spyOn(message, 'error').mockImplementation((() => undefined) as never);

    const timeoutUploader: UploadFn = vi.fn(async () => {
      throw { code: 'ECONNABORTED', message: 'timeout of 0ms exceeded' };
    });
    renderModal(timeoutUploader);
    pasteFiles([fileFrom('slow.pdf')]);
    await waitFor(() =>
      expect(screen.getByText(/上传超时，请重试/)).toBeInTheDocument(),
    );
    cleanup();

    const serverUploader: UploadFn = vi.fn(async () => {
      throw { message: 'Request failed', response: { status: 500, data: {} } };
    });
    renderModal(serverUploader);
    pasteFiles([fileFrom('boom.pdf')]);
    await waitFor(() =>
      expect(screen.getByText(/服务异常，请稍后重试/)).toBeInTheDocument(),
    );
    cleanup();

    const sessionUploader: UploadFn = vi.fn(async () => {
      throw { message: 'Unauthorized', response: { status: 401, data: {} } };
    });
    renderModal(sessionUploader);
    pasteFiles([fileFrom('expired.pdf')]);
    await waitFor(() =>
      expect(screen.getByText(/登录状态已失效，请重新登录后上传/)).toBeInTheDocument(),
    );
  });

  it('closing the modal keeps uploaded files and only clears the local list', async () => {
    const uploader = vi.fn(async () => ({ id: 301 }));
    const { onClose } = renderModal(uploader);
    pasteFiles([fileFrom('a.pdf')]);
    await waitFor(() => expect(screen.getByText('已完成')).toBeInTheDocument());

    const closeButton = document.querySelector('.ant-modal-close');
    expect(closeButton).not.toBeNull();
    fireEvent.click(closeButton!);
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(apiMocks.deleteFileApi).not.toHaveBeenCalled();
  });
});
