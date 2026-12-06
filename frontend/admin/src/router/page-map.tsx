import { lazy, type ComponentType, type LazyExoticComponent } from 'react';

type LazyPage = LazyExoticComponent<ComponentType>;
const named = <T extends object, K extends keyof T>(
  loader: () => Promise<T>,
  name: K,
): LazyPage => lazy(async () => ({ default: (await loader())[name] as unknown as ComponentType }));

export const pageMap: Record<string, LazyPage> = {
  '/dashboard/analytics/index': named(() => import('@/pages/dashboard/AnalyticsPage'), 'AnalyticsPage'),
  '/dashboard/index': named(() => import('@/pages/dashboard/AnalyticsPage'), 'AnalyticsPage'),
  '/system/user/index': named(() => import('@/pages/system/users'), 'UserPage'),
  '/system/member/index': named(() => import('@/pages/system/members'), 'MemberPage'),
  '/system/invite/index': named(() => import('@/pages/system/invites'), 'InvitePage'),
  '/system/mail-log/index': named(() => import('@/pages/system/mail-log'), 'MailLogPage'),
  '/system/tenant-config/index': named(() => import('@/pages/system/tenant-config'), 'TenantConfigPage'),
  '/system/role/index': named(() => import('@/pages/system/users'), 'RolePage'),
  '/system/department/index': named(() => import('@/pages/system/organization'), 'DepartmentPage'),
  '/system/position/index': named(() => import('@/pages/system/organization'), 'PositionPage'),
  '/system/menu/index': named(() => import('@/pages/system/organization'), 'MenuPage'),
  '/system/dict/index': named(() => import('@/pages/system/settings'), 'DictionaryPage'),
  '/system/config/index': named(() => import('@/pages/system/settings'), 'ConfigPage'),
  '/system/translation/index': named(() => import('@/pages/system/translation'), 'TranslationPage'),
  '/system/plugin/index': named(() => import('@/pages/system/plugins'), 'PluginPage'),
  '/example/index': named(() => import('@/pages/example'), 'ExamplePage'),
  '/platform/tenants/index': named(() => import('@/pages/platform/tenants'), 'PlatformTenantsPage'),
  '/platform/plans/index': named(() => import('@/pages/platform/plans'), 'PlatformPlansPage'),
  '/system/notice/index': named(() => import('@/pages/system/content'), 'NoticePage'),
  // Inbox is opened from the header bell (/messages/mine), not a sidebar menu.
  '/system/message/index': named(() => import('@/pages/system/content'), 'MyMessagesPage'),
  '/system/file/index': named(() => import('@/pages/system/content'), 'FilePage'),
  '/system/security/online-user': named(() => import('@/pages/system/security'), 'OnlineUserPage'),
  '/system/log/login': named(() => import('@/pages/system/security'), 'LoginLogPage'),
  '/system/log/operation': named(() => import('@/pages/system/security'), 'OperationLogPage'),
  '/system/job/index': named(() => import('@/pages/system/tools'), 'JobPage'),
  '/system/job/log/index': named(() => import('@/pages/system/tools'), 'JobLogPage'),
  '/profile/index': named(() => import('@/pages/profile/ProfilePage'), 'ProfilePage'),
};
