import { useEffect, useState } from 'react';
import i18n from '@/i18n';
import {
  listDictionaryValuesApi,
  type DictionaryValueRecord,
} from '@/api/system';

export interface DictionaryView {
  items: DictionaryValueRecord[];
  displayType: string;
  loading: boolean;
}

const EMPTY: DictionaryView = { items: [], displayType: '', loading: true };

/** `user_sex` dictionary value → sys_user.gender SMALLINT. The dictionary
 * value stays the string code so operators can rename labels freely; the
 * code-to-number bridge lives here for every gender surface. */
export const GENDER_CODE_TO_NUMBER: Record<string, number> = {
  male: 1,
  female: 2,
  unknown: 0,
};

/**
 * Presentation values of one built-in dictionary, keyed by type code.
 *
 * The backend returns the stored Chinese label; the request-language label is
 * resolved here from the locale pack (`dict.<type>.<value>`), falling back to
 * the stored name when the key is absent. Each hook instance re-fetches on
 * mount: an administrator can edit dictionary items from 系统设置, and a
 * module-level cache that outlived the page would show stale labels.
 */
export function useDictionaryValues(code: string): DictionaryView {
  const [view, setView] = useState<DictionaryView>(EMPTY);

  useEffect(() => {
    let cancelled = false;
    setView(EMPTY);
    void listDictionaryValuesApi(code)
      .then(({ displayType, items }) => {
        if (cancelled) return;
        const localized = items.map((item) => {
          const key = `dict.${code}.${item.value}`;
          return i18n.exists(key)
            ? { ...item, label: i18n.t(key) }
            : item;
        });
        setView({ displayType, items: localized, loading: false });
      })
      .catch(() => {
        if (!cancelled) setView({ items: [], displayType: '', loading: false });
      });
    return () => {
      cancelled = true;
    };
  }, [code]);

  return view;
}

/** `value -> label` for a dictionary, used for table column label maps. */
export function dictionaryLabelMap(
  items: DictionaryValueRecord[],
): Record<string, string> {
  return Object.fromEntries(items.map((item) => [item.value, item.label]));
}
