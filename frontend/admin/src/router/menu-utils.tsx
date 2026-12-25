import {
  Bell,
  BookKey,
  BriefcaseBusiness,
  Clock3,
  DatabaseZap,
  Files,
  FolderOpen,
  History,
  KeyRound,
  Layers,
  LayoutDashboard,
  ListTree,
  LogIn,
  Mail,
  Megaphone,
  Menu as MenuIcon,
  MonitorSmartphone,
  Network,
  Settings,
  Shield,
  ShieldCheck,
  SlidersHorizontal,
  Trash2,
  TriangleAlert,
  Unplug,
  UserRound,
  UserRoundCog,
  Users,
  Wrench,
} from 'lucide-react';
import { icons as lucideIconsSource } from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import type { MenuProps } from 'antd';
import type { MenuRoute } from '@/types';

const iconMap: Record<string, React.ComponentType<{ size?: number }>> = {
  bell: Bell,
  'book-key': BookKey,
  'briefcase-business': BriefcaseBusiness,
  'clock-3': Clock3,
  'database-zap': DatabaseZap,
  files: Files,
  'folder-open': FolderOpen,
  history: History,
  'key-round': KeyRound,
  layers: Layers,
  'layout-dashboard': LayoutDashboard,
  'list-tree': ListTree,
  'log-in': LogIn,
  mail: Mail,
  megaphone: Megaphone,
  'monitor-smartphone': MonitorSmartphone,
  network: Network,
  settings: Settings,
  shield: Shield,
  'shield-check': ShieldCheck,
  'sliders-horizontal': SlidersHorizontal,
  'trash-2': Trash2,
  'triangle-alert': TriangleAlert,
  unplug: Unplug,
  'users-round': Users,
  'user-round': UserRound,
  'user-round-cog': UserRoundCog,
  users: Users,
  wrench: Wrench,
};

const rootIconByPath: Record<string, string> = {
  '/analytics': 'layout-dashboard',
  '/organization': 'shield-check',
  '/settings': 'settings',
  '/operations': 'shield',
  '/platform': 'building-2',
};

/* i18n-exempt-start: these needles match backend menu titles (data, not UI copy) */
const rootIconHints: Array<[string, string]> = [
  ['工作台', 'layout-dashboard'],
  ['analytics', 'layout-dashboard'],
  ['dashboard', 'layout-dashboard'],
  ['组织', 'shield-check'],
  ['权限', 'shield-check'],
  ['organization', 'shield-check'],
  ['租户中心', 'settings'],
  ['系统管理', 'settings'],
  ['设置', 'settings'],
  ['settings', 'settings'],
  ['运维', 'shield'],
  ['审计', 'shield'],
  ['operations', 'shield'],
  ['平台', 'building-2'],
  ['platform', 'building-2'],
];
/* i18n-exempt-end */

function iconKey(name?: string) {
  return (name || '').replace(/^lucide:/, '');
}

function mappedIcon(name?: string) {
  const key = iconKey(name);
  if (!key) return undefined;
  // The curated iconMap covers the common built-ins, while lucideIcons is the
  // full catalogue the icon picker offers. Both must count as a resolved icon;
  // otherwise a root menu with a valid but non-curated icon (e.g. 平台管理's
  // lucide:building-2) falls back to a different icon than 菜单管理 renders.
  if (iconMap[key] || lucideIcons[kebabToPascal(key)]) return key;
  return undefined;
}

function pascalToKebab(name: string) {
  return name.replace(/([a-z0-9])([A-Z])/g, '$1-$2').replace(/([A-Z])([A-Z][a-z])/g, '$1-$2').toLowerCase();
}

function kebabToPascal(name: string) {
  return name.replace(/(^|-)([a-z0-9])/g, (_, __, ch) => ch.toUpperCase());
}

export interface LucideIconOption { Component: LucideIcon; search: string; value: string }

const lucideIcons = lucideIconsSource as Record<string, LucideIcon>;

// 全量 lucide 图标清单（供图标选择器使用，值为 `lucide:<kebab-case>`）。
const lucideIconOptions: LucideIconOption[] = Object.keys(lucideIcons).map((pascal) => {
  const kebab = pascalToKebab(pascal);
  return { Component: lucideIcons[pascal], search: `${kebab} ${pascal}`, value: `lucide:${kebab}` };
});

export function getLucideIconList(): LucideIconOption[] {
  return lucideIconOptions;
}

function fallbackRootIcon(menu: MenuRoute) {
  if (rootIconByPath[menu.path]) return rootIconByPath[menu.path];
  const haystack = `${menu.meta?.title || ''} ${menu.name || ''} ${menu.path}`.toLowerCase();
  const hit = rootIconHints.find(([needle]) => haystack.includes(needle.toLowerCase()));
  return hit?.[1] || 'layers';
}

export function iconNode(name?: string) {
  const Icon = iconMap[iconKey(name)] || lucideIcons[kebabToPascal(iconKey(name))] || MenuIcon;
  return <Icon size={17} />;
}

export function menuIcon(menu: MenuRoute, root = false) {
  const mapped = mappedIcon(menu.meta?.icon);
  if (mapped) return iconNode(menu.meta?.icon);
  if (root) return iconNode(fallbackRootIcon(menu));
  return iconNode(menu.meta?.icon);
}

export function flattenMenus(menus: MenuRoute[]): MenuRoute[] {
  return menus.flatMap((menu) => [menu, ...flattenMenus(menu.children || [])]);
}

export function findMenu(menus: MenuRoute[], path: string) {
  return flattenMenus(menus).find((menu) => menu.path === path);
}

/**
 * A menu whose route path is an absolute URL points off-site. Clicking it must
 * open a new tab instead of being routed inside the console (which would land
 * on the 404 fallback).
 */
export function isExternalPath(path: string): boolean {
  return /^https?:\/\//i.test(path);
}

/** Open an off-site menu target in a new tab, without handing it `window.opener`. */
export function openExternalPath(path: string): void {
  window.open(path, '_blank', 'noopener,noreferrer');
}

/** path -> menu title, used to relabel open tabs after a language change. */
export function menuTitlesByPath(menus: MenuRoute[]): Record<string, string> {
  const titles: Record<string, string> = {};
  for (const menu of flattenMenus(menus)) {
    if (menu.meta?.title) titles[menu.path] = menu.meta.title;
  }
  return titles;
}

/** App routes that stay reachable without a sidebar menu row. */
export function isFixedAppRoute(pathname: string): boolean {
  return pathname === '/analytics'
    || pathname === '/profile'
    || pathname === '/messages/mine'
    || pathname === '/operations/job-logs';
}

export function fallbackRouteTitle(pathname: string, t: (key: string) => string) {
  if (pathname === '/analytics') return t('pages.dashboard.title');
  if (pathname === '/profile') return t('profile');
  if (pathname === '/messages/mine') return t('system.content.myMessages');
  if (pathname === '/operations/job-logs') return t('system.tools.logs');
  // Paths outside the accessible menu tree render ForbiddenPage — label the
  // tab accordingly instead of the opaque generic "页面".
  return t('pages.fallback.forbiddenTitle');
}

/**
 * Title for the multi-tab bar and document.title.
 * When the path is no longer in the accessible menu tree (403), keep a title
 * we already opened this path with so the tab does not collapse to a generic label.
 */
export function resolveRouteTabTitle(
  pathname: string,
  menuTitle: string | undefined,
  existingTitle: string | undefined,
  t: (key: string) => string,
): string {
  if (menuTitle) return menuTitle;
  if (isFixedAppRoute(pathname)) return fallbackRouteTitle(pathname, t);
  if (existingTitle?.trim()) return existingTitle;
  return fallbackRouteTitle(pathname, t);
}

/** Deepest first leaf under a menu (child → grandchild → …). */
export function firstLeafPath(menu: MenuRoute): string {
  const children = menu.children || [];
  if (!children.length) return menu.path;
  return firstLeafPath(children[0]!);
}

/**
 * Menu items for antd's Menu. An off-site target renders its label as a real
 * anchor so the browser previews the URL in its bottom status bar on hover,
 * like any other link. The anchor's own navigation is cancelled: the click
 * still reaches the menu's onClick, which opens exactly one new tab and closes
 * the mobile drawer.
 */
export function menuItems(menus: MenuRoute[], root = true): MenuProps['items'] {
  return menus.map((menu) => {
    const label = menu.meta?.title || menu.name || menu.path;
    return {
      key: menu.path,
      icon: menuIcon(menu, root),
      label: isExternalPath(menu.path) ? (
        <a
          href={menu.path}
          onClick={(event) => event.preventDefault()}
          rel="noopener noreferrer"
          target="_blank"
        >
          {label}
        </a>
      ) : (
        label
      ),
      children: menu.children?.length ? menuItems(menu.children, false) : undefined,
    };
  });
}

export function menuAncestors(menus: MenuRoute[], path: string, trail: MenuRoute[] = []): MenuRoute[] {
  for (const menu of menus) {
    const next = [...trail, menu];
    if (menu.path === path) return next;
    const found = menuAncestors(menu.children || [], path, next);
    if (found.length) return found;
  }
  return [];
}
