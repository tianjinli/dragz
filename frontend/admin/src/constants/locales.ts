import type { Locale } from 'antd/es/locale';
import enUS from 'antd/locale/en_US';
import zhCN from 'antd/locale/zh_CN';
import dayjs from 'dayjs';
import 'dayjs/locale/en';
import 'dayjs/locale/zh-cn';
import type { LocaleCode } from '@/types';

/**
 * Languages the admin runs in.
 *
 * The product ships exactly two interfaces, Chinese and English, so this list
 * is the same pair the backend renders preset data in
 * (backend/internal/pkg/i18n/languages.go). Each tag's primary subtag is what
 * goes out as `Accept-Language`, so switching language here also switches the
 * language of menus, roles and departments coming back from the API.
 */
export const LOCALE_CODES: LocaleCode[] = ['zh-CN', 'en-US'];

/** dayjs locale id paired with each UI language (calendar weekdays/months). */
const DAYJS_LOCALES: Record<LocaleCode, string> = {
  'zh-CN': 'zh-cn',
  'en-US': 'en',
};

/**
 * Ant Design ships resting Select / DatePicker copy like "请选择" /
 * "请选择日期". Form labels already name the field, so blank those defaults
 * while keeping range start/end hints that distinguish the two sides.
 */
function withoutSelectPlaceholders(locale: Locale): Locale {
  const dateLang = locale.DatePicker?.lang;
  const timeLocale = locale.TimePicker ?? locale.DatePicker?.timePickerLocale;
  return {
    ...locale,
    global: {
      ...locale.global,
      placeholder: '',
    },
    DatePicker: locale.DatePicker
      ? {
          ...locale.DatePicker,
          // Inside this branch lang and timePickerLocale are required, so read
          // them straight off the object: a ternary over an optional local made
          // them `| undefined`, which antd 6's PickerLocale rejects.
          lang: {
            ...locale.DatePicker.lang,
            placeholder: '',
            yearPlaceholder: '',
            quarterPlaceholder: '',
            monthPlaceholder: '',
            weekPlaceholder: '',
          },
          timePickerLocale: {
            ...locale.DatePicker.timePickerLocale,
            placeholder: '',
          },
        }
      : locale.DatePicker,
    TimePicker: timeLocale
      ? { ...timeLocale, placeholder: '' }
      : locale.TimePicker,
    Calendar: locale.Calendar
      ? {
          ...locale.Calendar,
          lang: locale.Calendar.lang
            ? {
                ...locale.Calendar.lang,
                placeholder: '',
                yearPlaceholder: '',
                quarterPlaceholder: '',
                monthPlaceholder: '',
                weekPlaceholder: '',
              }
            : locale.Calendar.lang,
        }
      : locale.Calendar,
  };
}

const ANTD_LOCALES: Record<LocaleCode, Locale> = {
  'zh-CN': withoutSelectPlaceholders(zhCN),
  'en-US': withoutSelectPlaceholders(enUS),
};

/** Ant Design's own locale bundle for the given code (component strings). */
export function antdLocale(code: LocaleCode): Locale {
  return ANTD_LOCALES[code] ?? ANTD_LOCALES['en-US'];
}

/**
 * Keep dayjs in sync with the UI language. Ant Design DatePicker / RangePicker
 * render weekday and month labels through dayjs; ConfigProvider alone is not
 * enough when the dayjs global locale stays English.
 */
export function applyDayjsLocale(code: LocaleCode) {
  dayjs.locale(DAYJS_LOCALES[code] ?? 'en');
}
