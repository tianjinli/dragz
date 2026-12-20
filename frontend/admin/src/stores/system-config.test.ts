import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  listPublicConfigsApi: vi.fn(),
}));

vi.mock('@/api/system', () => mocks);

import {
  DEFAULT_DATE_TIME_FORMAT,
  DEFAULT_INVITE_TTL_HOURS,
  getCopyrightInfo,
  getDateTimeFormat,
  getInviteTtlHours,
  useSystemConfigStore,
} from './system-config';

function row(configKey: string, value: string) {
  return { id: 1, configKey, value } as never;
}

describe('system-config store refresh', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useSystemConfigStore.setState({ loaded: false, values: {} });
  });

  it('maps config rows into the values record', async () => {
    mocks.listPublicConfigsApi.mockResolvedValue([
      row('system.dateTimeFormat', 'YYYY/MM/DD'),
      row('system.copyright', '© Dragz'),
    ]);

    await useSystemConfigStore.getState().refresh();

    expect(mocks.listPublicConfigsApi).toHaveBeenCalledWith();
    expect(useSystemConfigStore.getState().loaded).toBe(true);
    expect(useSystemConfigStore.getState().values).toEqual({
      'system.dateTimeFormat': 'YYYY/MM/DD',
      'system.copyright': '© Dragz',
    });
  });

  it('accepts legacy key/configValue row shapes and skips empty keys', async () => {
    mocks.listPublicConfigsApi.mockResolvedValue([
      { id: 1, key: 'legacy.key', configValue: 'legacy-value' } as never,
      { id: 2, configKey: '', value: 'dropped' } as never,
    ]);

    await useSystemConfigStore.getState().refresh();

    expect(useSystemConfigStore.getState().get('legacy.key')).toBe('legacy-value');
    expect(Object.keys(useSystemConfigStore.getState().values)).toEqual(['legacy.key']);
  });

  it('marks loaded even when the API call fails', async () => {
    mocks.listPublicConfigsApi.mockRejectedValue(new Error('network down'));

    await useSystemConfigStore.getState().refresh();

    const state = useSystemConfigStore.getState();
    expect(state.loaded).toBe(true);
    expect(state.values).toEqual({});
  });
});

describe('get', () => {
  beforeEach(() => {
    useSystemConfigStore.setState({ loaded: true, values: { 'empty.key': '' } });
  });

  it('returns the stored value or the fallback', () => {
    useSystemConfigStore.setState({ values: { 'a.key': 'v' } });
    expect(useSystemConfigStore.getState().get('a.key')).toBe('v');
    expect(useSystemConfigStore.getState().get('missing.key', 'fb')).toBe('fb');
    expect(useSystemConfigStore.getState().get('missing.key')).toBe('');
  });

  it('treats an empty stored value as missing', () => {
    expect(useSystemConfigStore.getState().get('empty.key', 'fb')).toBe('fb');
  });
});

describe('config accessors', () => {
  beforeEach(() => {
    useSystemConfigStore.setState({ loaded: true, values: {} });
  });

  it('getDateTimeFormat falls back to the default for unset or blank values', () => {
    expect(getDateTimeFormat()).toBe(DEFAULT_DATE_TIME_FORMAT);

    useSystemConfigStore.setState({ values: { 'system.dateTimeFormat': '   ' } });
    expect(getDateTimeFormat()).toBe(DEFAULT_DATE_TIME_FORMAT);
  });

  it('getDateTimeFormat returns the configured format', () => {
    useSystemConfigStore.setState({ values: { 'system.dateTimeFormat': 'YYYY/MM/DD' } });
    expect(getDateTimeFormat()).toBe('YYYY/MM/DD');
  });

  it('getInviteTtlHours falls back to the default outside the valid range', () => {
    expect(getInviteTtlHours()).toBe(DEFAULT_INVITE_TTL_HOURS);
    expect(DEFAULT_INVITE_TTL_HOURS).toBe(72);

    for (const invalid of ['0', '-5', '721', 'abc', '']) {
      useSystemConfigStore.setState({ values: { 'security.inviteTtlHours': invalid } });
      expect(getInviteTtlHours()).toBe(DEFAULT_INVITE_TTL_HOURS);
    }
  });

  it('getInviteTtlHours accepts in-range values and truncates fractions', () => {
    useSystemConfigStore.setState({ values: { 'security.inviteTtlHours': '24' } });
    expect(getInviteTtlHours()).toBe(24);

    useSystemConfigStore.setState({ values: { 'security.inviteTtlHours': '72.9' } });
    expect(getInviteTtlHours()).toBe(72);

    useSystemConfigStore.setState({ values: { 'security.inviteTtlHours': '720' } });
    expect(getInviteTtlHours()).toBe(720);
  });

  it('getCopyrightInfo maps the five footer keys with blank fallbacks', () => {
    expect(getCopyrightInfo()).toEqual({
      companyName: '', companySiteLink: '', copyright: '', icp: '', icpLink: '',
    });

    useSystemConfigStore.setState({
      values: {
        'system.companyName': 'Dragz',
        'system.copyright': '© 2026 Dragz',
        'system.icp': 'ICP-123',
      },
    });
    expect(getCopyrightInfo()).toEqual({
      companyName: 'Dragz', companySiteLink: '', copyright: '© 2026 Dragz',
      icp: 'ICP-123', icpLink: '',
    });
  });
});
