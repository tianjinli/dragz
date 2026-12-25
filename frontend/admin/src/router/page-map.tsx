import { lazy, type ComponentType, type LazyExoticComponent } from 'react';

type LazyPage = LazyExoticComponent<ComponentType>;
const named = <T extends object, K extends keyof T>(
  loader: () => Promise<T>,
  name: K,
): LazyPage =>
  lazy(async () => {
    const module = await loader();
    const Component = module[name] as unknown as ComponentType | undefined;
    if (!Component) {
      throw new Error(`page-map: missing named export "${String(name)}" in lazy-loaded page module`);
    }
    return { default: Component };
  });

export const pageMap: Record<string, LazyPage> = {
  '/dashboard/analytics/index': named(() => import('@/pages/dashboard/AnalyticsPage'), 'AnalyticsPage'),
  '/dashboard/index': named(() => import('@/pages/dashboard/AnalyticsPage'), 'AnalyticsPage'),
  '/system/user/index': named(() => import('@/pages/system/users'), 'UserPage'),
  '/system/member/index': named(() => import('@/pages/system/members'), 'MemberPage'),
  '/system/invite/index': named(() => import('@/pages/system/invites'), 'InvitePage'),
  '/system/mail-log/index': named(() => import('@/pages/system/mail-log'), 'MailLogPage'),
  '/system/tenant-config/index': named(() => import('@/pages/system/tenant-config'), 'TenantConfigPage'),
  '/system/role/index': named(() => import('@/pages/system/roles'), 'RolePage'),
  '/system/department/index': named(() => import('@/pages/system/departments'), 'DepartmentPage'),
  '/system/position/index': named(() => import('@/pages/system/positions'), 'PositionPage'),
  '/system/menu/index': named(() => import('@/pages/system/menus'), 'MenuPage'),
  '/system/dict/index': named(() => import('@/pages/system/dictionary'), 'DictionaryPage'),
  '/system/config/index': named(() => import('@/pages/system/config'), 'ConfigPage'),
  '/system/plugin/index': named(() => import('@/pages/system/plugins'), 'PluginPage'),
  '/platform/tenants/index': named(() => import('@/pages/platform/tenants'), 'PlatformTenantsPage'),
  '/platform/plans/index': named(() => import('@/pages/platform/plans'), 'PlatformPlansPage'),
  // Inbox is opened from the header bell (/messages/mine), not a sidebar menu.
  '/system/message/index': named(() => import('@/pages/system/notice/my-messages'), 'MyMessagesPage'),
  '/system/file/index': named(() => import('@/pages/system/files'), 'FilePage'),
  '/system/security/online-user': named(() => import('@/pages/system/online-users'), 'OnlineUserPage'),
  '/system/log/login': named(() => import('@/pages/system/login-logs'), 'LoginLogPage'),
  '/system/log/operation': named(() => import('@/pages/system/operation-logs'), 'OperationLogPage'),
  '/system/log/oauth': named(() => import('@/pages/system/oauth-audit'), 'OAuthAuditPage'),
  '/system/job/index': named(() => import('@/pages/system/jobs'), 'JobPage'),
  '/system/job/log/index': named(() => import('@/pages/system/job-logs'), 'JobLogPage'),
  '/system/notice/index': named(() => import('@/pages/system/notice'), 'NoticePage'),
  '/member/list': named(() => import('@/pages/member/list'), 'MemberListPage'),
  '/member/level': named(() => import('@/pages/member/level'), 'MemberLevelPage'),
  '/member/accounts': named(() => import('@/pages/member/accounts'), 'MemberAccountsPage'),
  '/profile/index': named(() => import('@/pages/profile/ProfilePage'), 'ProfilePage'),
};
