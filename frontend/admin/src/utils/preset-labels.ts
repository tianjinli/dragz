import i18n from '@/i18n';

/**
 * Locale fallback chain for code-defined preset entities (menus, permission
 * buttons, built-in dictionary types and items).
 *
 * The Chinese source text lives inline in the owning table's column and is
 * always the fallback; the English (or any future target language) label comes
 * from the locale packs under a stable key — `menu.<code>`, `perm.<code>`,
 * `dict.<code>` / `dict.<type>.<value>`. A missing key keeps the stored name,
 * so a freshly seeded row is readable before its locale entry lands.
 *
 * nsSeparator is disabled in i18n.ts: permission codes contain colons, which
 * i18next would otherwise read as namespace separators.
 */
export function presetLabel(key: string, fallback: string): string {
  if (!key) return fallback;
  return i18n.exists(key) ? i18n.t(key) : fallback;
}

/** Sidebar / breadcrumb title of a menu row; `code` is sys_menu.code. */
export function menuLabel(code: unknown, fallback: string): string {
  return presetLabel(typeof code === 'string' && code ? `menu.${code}` : '', fallback);
}

/** Label of a permission button in grant trees; `code` is the permission code. */
export function permLabel(code: unknown, fallback: string): string {
  return presetLabel(typeof code === 'string' && code ? `perm.${code}` : '', fallback);
}

/** Name of a built-in scheduled job; `handler` is the stable job handler. */
export function jobLabel(handler: unknown, fallback: string): string {
  return presetLabel(typeof handler === 'string' && handler ? `job.${handler}` : '', fallback);
}

/** Name of a built-in dictionary type. Custom types keep their stored name. */
export function dictTypeLabel(code: unknown, fallback: string, isSystem?: unknown): string {
  if (!isSystem) return fallback;
  return presetLabel(typeof code === 'string' && code ? `dict.${code}` : '', fallback);
}

/** Label of a built-in dictionary item. Custom items keep their stored label. */
export function dictItemLabel(
  typeCode: unknown,
  value: unknown,
  fallback: string,
  isSystem?: unknown,
): string {
  if (!isSystem) return fallback;
  if (typeof typeCode !== 'string' || !typeCode) return fallback;
  if (typeof value !== 'string' || !value) return fallback;
  return presetLabel(`dict.${typeCode}.${value}`, fallback);
}
