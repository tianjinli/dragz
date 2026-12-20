import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  listDictionaryValuesApi: vi.fn(),
  i18nExists: vi.fn(),
  i18nT: vi.fn((key: string) => `localized:${key}`),
}));

vi.mock('@/api/system', () => ({
  listDictionaryValuesApi: mocks.listDictionaryValuesApi,
}));

vi.mock('@/i18n', () => ({
  default: { exists: mocks.i18nExists, t: mocks.i18nT },
}));

import { dictionaryLabelMap, useDictionaryValues } from './useDictionary';

describe('useDictionaryValues', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.i18nExists.mockReturnValue(false);
  });

  afterEach(cleanup);

  it('starts in the loading state with no items', () => {
    mocks.listDictionaryValuesApi.mockReturnValue(new Promise(() => undefined));

    const { result } = renderHook(() => useDictionaryValues('user_sex'));

    expect(result.current).toEqual({ items: [], displayType: '', loading: true });
    expect(mocks.listDictionaryValuesApi).toHaveBeenCalledWith('user_sex');
  });

  it('resolves display type and items, keeping stored labels when no locale key exists', async () => {
    mocks.listDictionaryValuesApi.mockResolvedValue({
      displayType: 'segmented',
      items: [
        { id: 1, label: '男', value: 'male' },
        { id: 2, label: '女', value: 'female' },
      ],
    });

    const { result } = renderHook(() => useDictionaryValues('user_sex'));

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.displayType).toBe('segmented');
    expect(result.current.items.map((item) => item.label)).toEqual(['男', '女']);
    expect(mocks.i18nExists).toHaveBeenCalledWith('dict.user_sex.male');
    expect(mocks.i18nT).not.toHaveBeenCalled();
  });

  it('replaces labels with the locale pack when the dict key exists', async () => {
    mocks.i18nExists.mockReturnValue(true);
    mocks.listDictionaryValuesApi.mockResolvedValue({
      displayType: 'dropdown',
      items: [{ id: 1, label: '男', value: 'male' }],
    });

    const { result } = renderHook(() => useDictionaryValues('user_sex'));

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.items[0].label).toBe('localized:dict.user_sex.male');
  });

  it('falls back to empty values when the request fails', async () => {
    mocks.listDictionaryValuesApi.mockRejectedValue(new Error('network down'));

    const { result } = renderHook(() => useDictionaryValues('user_sex'));

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current).toEqual({ items: [], displayType: '', loading: false });
  });

  it('re-fetches when the dictionary code changes and resets to loading', async () => {
    mocks.listDictionaryValuesApi.mockResolvedValue({ displayType: 'dropdown', items: [] });

    const { result, rerender } = renderHook(({ code }) => useDictionaryValues(code), {
      initialProps: { code: 'user_sex' },
    });
    await waitFor(() => expect(result.current.loading).toBe(false));

    rerender({ code: 'notice_level' });

    expect(result.current.loading).toBe(true);
    await waitFor(() => expect(mocks.listDictionaryValuesApi).toHaveBeenLastCalledWith('notice_level'));
    await waitFor(() => expect(result.current.loading).toBe(false));
  });

  it('ignores a resolved request after unmount', async () => {
    let resolveApi: ((value: unknown) => void) | undefined;
    mocks.listDictionaryValuesApi.mockReturnValue(
      new Promise((resolve) => { resolveApi = resolve; }),
    );

    const { result, unmount } = renderHook(() => useDictionaryValues('user_sex'));
    unmount();

    await act(async () => {
      resolveApi?.({ displayType: 'dropdown', items: [{ id: 1, label: 'x', value: 'x' }] });
    });

    // The cancelled flag keeps the unmounted hook's state untouched.
    expect(result.current.loading).toBe(true);
    expect(result.current.items).toEqual([]);
  });
});

describe('dictionaryLabelMap', () => {
  it('builds a value -> label map', () => {
    expect(dictionaryLabelMap([
      { id: 1, label: '男', value: 'male' },
      { id: 2, label: '女', value: 'female' },
    ])).toEqual({ male: '男', female: '女' });
  });

  it('returns an empty map for no items', () => {
    expect(dictionaryLabelMap([])).toEqual({});
  });
});

describe('GENDER_CODE_TO_NUMBER', () => {
  it('bridges dictionary values to the gender SMALLINT', async () => {
    const { GENDER_CODE_TO_NUMBER } = await import('./useDictionary');
    expect(GENDER_CODE_TO_NUMBER).toEqual({ male: 1, female: 2, unknown: 0 });
  });
});
