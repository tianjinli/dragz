import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  apiGet: vi.fn(),
  apiPost: vi.fn(),
  apiPut: vi.fn(),
  apiDelete: vi.fn(),
  clientGet: vi.fn(),
}));

vi.mock('./request', () => ({
  apiGet: mocks.apiGet,
  apiPost: mocks.apiPost,
  apiPut: mocks.apiPut,
  apiDelete: mocks.apiDelete,
  requestClient: { get: mocks.clientGet },
  rawClient: {},
}));

import {
  createDictionaryItemApi,
  createDictionaryTypeApi,
  deleteFileApi,
  deleteResourceApi,
  getMailStatusApi,
  getSmsStatusApi,
  getUploadLimitApi,
  listDictionaryValuesApi,
  listPublicConfigsApi,
  listResourceApi,
  parseStorageFileId,
  publicApiOrigin,
  renameFileApi,
  revokeSessionsBatchApi,
  saveRoleGrantsApi,
  storageFileContentUrl,
  toAbsoluteHttpUrl,
  uninstallPluginApi,
  updateResourceApi,
  updateResourceEnabledApi,
  updateResourceStatusApi,
  updateResourceVisibleApi,
  uploadStorageFileApi,
} from './system';

describe('generic resource endpoints', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('maps CRUD onto the resource path with id suffixes', () => {
    listResourceApi('/system/users', { page: 1 });
    expect(mocks.apiGet).toHaveBeenCalledWith('/system/users', { params: { page: 1 } });

    updateResourceApi('/system/users', 3, { nickname: 'n' });
    expect(mocks.apiPut).toHaveBeenCalledWith('/system/users/3', { nickname: 'n' });

    updateResourceEnabledApi('/system/users', 3, true);
    expect(mocks.apiPut).toHaveBeenCalledWith('/system/users/3/enabled', { enabled: true });

    updateResourceVisibleApi('/system/menus', 4, false);
    expect(mocks.apiPut).toHaveBeenCalledWith('/system/menus/4/visible', { visible: false });

    deleteResourceApi('/system/users', 3);
    expect(mocks.apiDelete).toHaveBeenCalledWith('/system/users/3');

    // Deprecated alias must stay the same function.
    expect(updateResourceStatusApi).toBe(updateResourceEnabledApi);
  });

  it('saves role grants on the grants subresource', () => {
    saveRoleGrantsApi(2, { menuIds: [1] });
    expect(mocks.apiPut).toHaveBeenCalledWith('/system/roles/2/grants', { menuIds: [1] });
  });

  it('reads dictionary values with the silent flag and encoded code', () => {
    listDictionaryValuesApi('gender/type');
    expect(mocks.apiGet).toHaveBeenCalledWith('/system/dictionary-values/gender%2Ftype', { silent: true });
  });

  it('writes dictionary types and items on their own paths', () => {
    createDictionaryTypeApi({ name: 'g' });
    expect(mocks.apiPost).toHaveBeenCalledWith('/system/dictionaries', { name: 'g' });

    createDictionaryItemApi(5, { label: 'L' });
    expect(mocks.apiPost).toHaveBeenCalledWith('/system/dictionaries/5/items', { label: 'L' });
  });

  it('reads public configs and probes with silent flags', () => {
    listPublicConfigsApi('system');
    expect(mocks.apiGet).toHaveBeenCalledWith('/system/configs/public', { params: { group: 'system' } });

    getUploadLimitApi();
    expect(mocks.apiGet).toHaveBeenCalledWith('/system/upload-limit');

    getMailStatusApi();
    expect(mocks.apiGet).toHaveBeenCalledWith('/system/mail-status', { silent: true });

    getSmsStatusApi();
    expect(mocks.apiGet).toHaveBeenCalledWith('/system/sms-status', { silent: true });
  });

  it('uninstalls a plugin with the typed confirmation echoed in the body', () => {
    uninstallPluginApi('blog');
    expect(mocks.apiDelete).toHaveBeenCalledWith('/system/plugins/blog', { data: { confirm: 'blog' } });
  });

  it('batch-revokes sessions with the id list body', () => {
    revokeSessionsBatchApi([1, 2, 3]);
    expect(mocks.apiPost).toHaveBeenCalledWith('/system/sessions/revoke-batch', { ids: [1, 2, 3] });
  });

  it('uploads storage files as multipart with the default public access', () => {
    const file = new Blob(['x-bytes'], { type: 'text/plain' });
    uploadStorageFileApi(file);
    let form = mocks.apiPost.mock.calls[0][1] as FormData;
    expect(mocks.apiPost).toHaveBeenCalledWith('/system/files/upload', form);
    expect(form.get('accessType')).toBe('public');
    // jsdom wraps the appended blob in a File entry; compare the bytes.
    expect((form.get('file') as File).size).toBe(file.size);

    uploadStorageFileApi(file, { accessType: 'private' });
    form = mocks.apiPost.mock.calls[1][1] as FormData;
    expect(form.get('accessType')).toBe('private');
  });

  it('renames and purges files on their subresources', () => {
    renameFileApi(9, 'new-name');
    expect(mocks.apiPut).toHaveBeenCalledWith('/system/files/9/name', { name: 'new-name' });

    deleteFileApi(9);
    expect(mocks.apiDelete).toHaveBeenCalledWith('/system/files/9');
  });
});

describe('file url helpers', () => {
  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it('derives the api origin from an absolute VITE_GLOB_API_URL', () => {
    vi.stubEnv('VITE_GLOB_API_URL', 'https://api.dragz.io/v1');
    expect(publicApiOrigin()).toBe('https://api.dragz.io');
  });

  it('falls back to the page origin for the relative default base', () => {
    vi.stubEnv('VITE_GLOB_API_URL', '/api');
    expect(publicApiOrigin()).toBe(window.location.origin);
  });

  it('leaves absolute urls untouched and upgrades protocol-relative ones', () => {
    expect(toAbsoluteHttpUrl('https://a.io/x.png')).toBe('https://a.io/x.png');
    expect(toAbsoluteHttpUrl('http://a.io/x.png')).toBe('http://a.io/x.png');

    vi.stubEnv('VITE_GLOB_API_URL', 'https://api.dragz.io');
    expect(toAbsoluteHttpUrl('//cdn.io/x.png')).toBe(`${window.location.protocol}//cdn.io/x.png`);
    expect(toAbsoluteHttpUrl('files/1.png')).toBe(`https://api.dragz.io/files/1.png`);
    expect(toAbsoluteHttpUrl('/files/1.png')).toBe('https://api.dragz.io/files/1.png');
    expect(toAbsoluteHttpUrl('')).toBe('');
    expect(toAbsoluteHttpUrl(null)).toBe('');
  });

  it('builds the public content url for a file id', () => {
    vi.stubEnv('VITE_GLOB_API_URL', 'https://api.dragz.io');
    expect(storageFileContentUrl(7)).toBe('https://api.dragz.io/api/system/files/7/content');
  });

  it('parses file ids from numbers, numeric strings and known url shapes', () => {
    expect(parseStorageFileId(undefined)).toBeUndefined();
    expect(parseStorageFileId(null)).toBeUndefined();
    expect(parseStorageFileId('')).toBeUndefined();
    expect(parseStorageFileId(5)).toBe(5);
    // Quirk: the numeric guard rejects 0 but the numeric-string branch
    // accepts "0", so a 0 id round-trips. Flag if this contract changes.
    expect(parseStorageFileId(0)).toBe(0);
    expect(parseStorageFileId('42')).toBe(42);
    expect(parseStorageFileId('/api/system/files/3/content')).toBe(3);
    expect(parseStorageFileId('/system/files/4/download')).toBe(4);
    expect(parseStorageFileId('https://a.io/api/system/files/8/content?x=1')).toBe(8);
    expect(parseStorageFileId('/api/wx/files/6/content')).toBe(6);
    expect(parseStorageFileId('/other/files/9/content')).toBeUndefined();
    expect(parseStorageFileId('not-a-url')).toBeUndefined();
  });
});
