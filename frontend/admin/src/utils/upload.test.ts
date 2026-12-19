import { afterEach, describe, expect, it, vi } from 'vitest';
import { requestClient } from '@/api/request';
import { uploadFile } from './upload';

describe('uploadFile', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('posts the file to /system/files/upload with the renamed filename', async () => {
    let received: FormData | undefined;
    let receivedConfig: Record<string, unknown> | undefined;
    vi.spyOn(requestClient, 'post').mockImplementation(
      async (url, data, config) => {
        expect(url).toBe('/system/files/upload');
        received = data as FormData;
        receivedConfig = config as Record<string, unknown>;
        return { id: 42 } as never;
      },
    );

    const onProgress = vi.fn();
    const controller = new AbortController();
    const file = new File(['hello'], 'orig.pdf', { type: 'application/pdf' });
    const result = await uploadFile({
      file,
      fileName: '改名.pdf',
      onProgress,
      signal: controller.signal,
    });

    expect(result).toEqual({ id: 42 });
    const sent = received?.get('file');
    expect(sent).toBeInstanceOf(File);
    expect((sent as File).name).toBe('改名.pdf');
    expect(receivedConfig?.signal).toBe(controller.signal);
    expect(receivedConfig?.silent).toBe(true);
    expect(receivedConfig?.timeout).toBe(0);
    const emit = receivedConfig?.onUploadProgress as (event: {
      loaded: number;
      total: number;
    }) => void;
    emit({ loaded: 25, total: 100 });
    expect(onProgress).toHaveBeenCalledWith(25);
  });
});
