import { apiDelete, apiGet, apiPost, apiPut } from "./request";

export interface PlatformTenant {
  id: number;
  code: string;
  name: string;
  enabled: boolean;
  remark?: string;
  slug?: string;
  /** Every custom host bound to the tenant; the primary slug is separate. */
  domains?: string[];
  createdAt?: string;
  purgeAfter?: string | null;
  purgeStatus?: string;
  /** Plan of the open subscription; 0 when the tenant has none. */
  planId?: number;
  planName?: string;
  subscriptionStatus?: string;
  /** Plan term end (subscription ended_at, or trial_ends_at fallback). */
  expiresAt?: string | null;
  trialEndsAt?: string | null;
  /** Seat usage vs the plan's cap; a 0 limit means the plan does not cap seats. */
  seatsUsed?: number;
  seatsLimit?: number;
}

export interface PlatformTenantPage {
  items: PlatformTenant[];
  total: number;
  page: number;
  pageSize: number;
}

export interface TenantListQuery {
  keyword?: string;
  enabled?: boolean;
  page?: number;
  pageSize?: number;
}

export interface TenantExportSnapshot {
  tenant: PlatformTenant;
  members: Array<Record<string, unknown>>;
  departments: Array<Record<string, unknown>>;
  roles: Array<Record<string, unknown>>;
  subscription: Record<string, unknown> | null;
}

export interface PlanEntitlement {
  key: string;
  value: string;
}

export interface PlatformPlan {
  id: number;
  code: string;
  name: string;
  remark: string;
  enabled: boolean;
  sort: number;
  /** Catalog version; bumped when entitlements or menu bindings change. */
  version: number;
  createdAt?: string;
  entitlements: PlanEntitlement[];
  /** Menu ids bound to the plan: the upper bound of what any tenant role may grant. */
  menus: number[];
  /** quota.seats, materialised so the form edits it directly. 0 means unlimited. */
  seats: number;
  /** quota.storage_bytes in bytes. 0 means unlimited. */
  storageBytes: number;
}

export interface ImpersonationToken {
  accessToken: string;
  tokenType: string;
  expiresIn: number;
  impersonationId: number;
  tenantId: number;
}

export const listTenants = (params?: TenantListQuery) =>
  apiGet<PlatformTenantPage>("/platform/tenants", { params });

export interface CreateTenantResult {
  tenant: PlatformTenant;
  inviteToken: string;
  /** sent / failed / skipped; empty when the invite link is shown instead. */
  inviteDelivery?: string;
}

export const createTenant = (data: {
  code: string;
  name: string;
  slug?: string;
  remark?: string;
  planId: number;
  expiresAt: string;
  enabled?: boolean;
  adminEmail: string;
}) => apiPost<CreateTenantResult>("/platform/tenants", data);

export const updateTenant = (
  id: number,
  data: {
    name: string;
    remark?: string;
    slug?: string;
    planId: number;
    expiresAt: string;
    enabled?: boolean;
  },
) => apiPut<PlatformTenant>(`/platform/tenants/${id}`, data);

export const updateTenantEnabled = (id: number, enabled: boolean) =>
  apiPut<{ success: boolean; purgeCancelled?: boolean }>(
    `/platform/tenants/${id}/enabled`,
    { enabled },
  );
/** @deprecated Use `updateTenantEnabled`. */
export const updateTenantStatus = updateTenantEnabled;

export const listPlans = (params?: { keyword?: string }) =>
  apiGet<PlatformPlan[]>("/platform/plans", { params });

export interface PlanVersion {
  id: number;
  version: number;
  code: string;
  name: string;
  entitlements: PlanEntitlement[];
  menus: number[];
  seats: number;
  storageBytes: number;
  createdAt: string;
  operator: string;
}

export const listPlanVersions = (id: number) =>
  apiGet<PlanVersion[]>(`/platform/plans/${id}/versions`);

export interface PlanWrite {
  code: string;
  name: string;
  remark?: string;
  enabled?: boolean;
  sort?: number;
  seats?: number;
  storageBytes?: number;
  menus?: number[];
  /** Advanced area: extra quota.* limits. seats/storage_bytes are refused there. */
  quotas?: PlanEntitlement[];
}

export const createPlan = (data: PlanWrite) => apiPost<PlatformPlan>("/platform/plans", data);

export const updatePlan = (id: number, data: PlanWrite) =>
  apiPut<PlatformPlan>(`/platform/plans/${id}`, data);

export const updatePlanEnabled = (id: number, enabled: boolean) =>
  apiPut<{ success: boolean }>(`/platform/plans/${id}/enabled`, { enabled });
/** @deprecated Use `updatePlanEnabled`. */
export const updatePlanStatus = updatePlanEnabled;

export const updateTenantSubscription = (
  id: number,
  data: { planId: number; status: string },
) =>
  apiPut<{ id: number; tenantId: number; planId: number; status: string }>(
    `/platform/tenants/${id}/subscription`,
    data,
  );

export const impersonateTenant = (
  id: number,
  data: { reason: string; hours: number },
) => apiPost<ImpersonationToken>(`/platform/tenants/${id}/impersonate`, data);

export const exportTenant = (id: number) =>
  apiPost<TenantExportSnapshot>(`/platform/tenants/${id}/export`);

export const scheduleTenantPurge = (id: number, days: number) =>
  apiPost<{ success: boolean; days: number }>(`/platform/tenants/${id}/schedule-purge`, { days });

export const cancelTenantPurge = (id: number) =>
  apiPost<{ success: boolean }>(`/platform/tenants/${id}/cancel-purge`);

export interface TenantDomain {
  id: number;
  tenantId: number;
  host: string;
  verifiedAt?: string | null;
  isPrimary: boolean;
  createdAt: string;
}

export const updateTenantSlug = (id: number, slug: string) =>
  apiPut<{ slug: string; success: boolean }>(`/platform/tenants/${id}/slug`, { slug });

export const listTenantDomains = (id: number) =>
  apiGet<TenantDomain[]>(`/platform/tenants/${id}/domains`);

export const addTenantDomain = (id: number, host: string) =>
  apiPost<TenantDomain>(`/platform/tenants/${id}/domains`, { host });

export const verifyTenantDomain = (id: number, domainId: number) =>
  apiPost<{ success: boolean }>(`/platform/tenants/${id}/domains/${domainId}/verify`);

export const removeTenantDomain = (id: number, domainId: number) =>
  apiDelete<{ success: boolean }>(`/platform/tenants/${id}/domains/${domainId}`);
