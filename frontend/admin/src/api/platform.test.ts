import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  apiGet: vi.fn(),
  apiPost: vi.fn(),
  apiPut: vi.fn(),
  apiDelete: vi.fn(),
}));

vi.mock('./request', () => ({
  apiGet: mocks.apiGet,
  apiPost: mocks.apiPost,
  apiPut: mocks.apiPut,
  apiDelete: mocks.apiDelete,
  requestClient: {},
  rawClient: {},
}));

import {
  addTenantDomain,
  createPlan,
  createTenant,
  impersonateTenant,
  listPlanVersions,
  listPlans,
  listTenantDomains,
  listTenants,
  removeTenantDomain,
  updatePlan,
  updatePlanEnabled,
  updatePlanStatus,
  updateTenant,
  updateTenantEnabled,
  updateTenantSlug,
  updateTenantStatus,
  updateTenantSubscription,
  verifyTenantDomain,
} from './platform';

describe('platform api endpoints', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('lists tenants with filter params', () => {
    const params = { keyword: 'dragz', enabled: true, page: 1, pageSize: 20 };
    listTenants(params);
    expect(mocks.apiGet).toHaveBeenCalledWith('/platform/tenants', { params });
  });

  it('creates and updates tenants', () => {
    const createInput = {
      code: 'dragz', name: 'Dragz', planId: 1, expiresAt: '2027-01-01', adminEmail: 'a@b.c',
    };
    createTenant(createInput);
    expect(mocks.apiPost).toHaveBeenCalledWith('/platform/tenants', createInput);

    const updateInput = { name: 'Dragz2', planId: 2, expiresAt: '2028-01-01' };
    updateTenant(5, updateInput);
    expect(mocks.apiPut).toHaveBeenCalledWith('/platform/tenants/5', updateInput);
  });

  it('toggles tenant enabled and keeps the deprecated alias', () => {
    updateTenantEnabled(5, false);
    expect(mocks.apiPut).toHaveBeenCalledWith('/platform/tenants/5/enabled', { enabled: false });

    expect(updateTenantStatus).toBe(updateTenantEnabled);
    updateTenantStatus(5, true);
    expect(mocks.apiPut).toHaveBeenLastCalledWith('/platform/tenants/5/enabled', { enabled: true });
  });

  it('manages plans and reads plan versions', () => {
    listPlans({ keyword: 'pro' });
    expect(mocks.apiGet).toHaveBeenCalledWith('/platform/plans', { params: { keyword: 'pro' } });

    listPlanVersions(1);
    expect(mocks.apiGet).toHaveBeenCalledWith('/platform/plans/1/versions');

    const write = { code: 'pro', name: 'Pro', seats: 50, menus: [1, 2] };
    createPlan(write);
    expect(mocks.apiPost).toHaveBeenCalledWith('/platform/plans', write);

    updatePlan(1, write);
    expect(mocks.apiPut).toHaveBeenCalledWith('/platform/plans/1', write);

    updatePlanEnabled(1, true);
    expect(mocks.apiPut).toHaveBeenCalledWith('/platform/plans/1/enabled', { enabled: true });

    expect(updatePlanStatus).toBe(updatePlanEnabled);
  });

  it('updates subscriptions and issues impersonation tokens', () => {
    updateTenantSubscription(5, { planId: 2, status: 'active' });
    expect(mocks.apiPut).toHaveBeenCalledWith('/platform/tenants/5/subscription', {
      planId: 2, status: 'active',
    });

    impersonateTenant(5, { reason: 'support', hours: 2 });
    expect(mocks.apiPost).toHaveBeenCalledWith('/platform/tenants/5/impersonate', {
      reason: 'support', hours: 2,
    });
  });

  it('updates the slug and manages tenant domains', () => {
    updateTenantSlug(5, 'dragz');
    expect(mocks.apiPut).toHaveBeenCalledWith('/platform/tenants/5/slug', { slug: 'dragz' });

    listTenantDomains(5);
    expect(mocks.apiGet).toHaveBeenCalledWith('/platform/tenants/5/domains');

    addTenantDomain(5, 'app.dragz.io');
    expect(mocks.apiPost).toHaveBeenCalledWith('/platform/tenants/5/domains', { host: 'app.dragz.io' });

    verifyTenantDomain(5, 8);
    expect(mocks.apiPost).toHaveBeenCalledWith('/platform/tenants/5/domains/8/verify');

    removeTenantDomain(5, 8);
    expect(mocks.apiDelete).toHaveBeenCalledWith('/platform/tenants/5/domains/8');
  });
});
