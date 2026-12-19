import type { AdminUserInfo } from '@/types';

/** True when a signed-in account has no tenant to work in (and is not platform staff). */
export function needsWorkspace(user: AdminUserInfo | null | undefined): boolean {
  if (!user || user.isSuperAdmin) return false;
  return !Array.isArray(user.tenants) || user.tenants.length === 0;
}

/** Post-login landing when there is no invite/other redirect. */
export function workspaceHomePath(
  user: AdminUserInfo | null | undefined,
  fallback = '/analytics',
): string {
  if (needsWorkspace(user)) return '/auth/no-workspace';
  return user?.homePath || fallback;
}
