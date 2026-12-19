import { describe, expect, it } from 'vitest';
import { pageMap } from './page-map';

// Components referenced by live sidebar menus (001 + bootstrap) plus the
// hard-coded inbox route used by the header bell.
const backendComponents = [
  '/dashboard/analytics/index',
  '/system/user/index',
  '/system/member/index',
  '/system/invite/index',
  '/system/mail-log/index',
  '/system/tenant-config/index',
  '/system/department/index',
  '/system/position/index',
  '/system/role/index',
  '/system/menu/index',
  '/system/dict/index',
  '/system/config/index',
  '/system/notice/index',
  '/system/message/index',
  '/system/file/index',
  '/system/security/online-user',
  '/system/log/login',
  '/system/log/operation',
  '/system/job/index',
  '/system/plugin/index',
  '/example/index',
  '/platform/tenants/index',
  '/platform/plans/index',
];

describe('backend component map', () => {
  it.each(backendComponents)('maps %s to an explicit lazy React component', (component) => {
    expect(pageMap[component]).toBeDefined();
  });

  it('does not keep page-map entries for retired sidebar pages', () => {
    for (const retired of [
      '/system/storage/index',
      '/system/file/recycle',
      '/system/auth-provider/index',
      '/platform/operators/index',
      '/system/mail-template/index',
    ]) {
      expect(pageMap[retired]).toBeUndefined();
    }
  });
});
