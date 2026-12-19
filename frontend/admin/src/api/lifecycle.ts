import { apiDelete, apiGet, apiPost, apiPut } from './request';
import type { PagedResult, PositionRef } from '@/types';

/**
 * Tenant lifecycle: self-service signup, invitations, membership and the
 * platform staff directory. Kept apart from auth.ts because none of it is part
 * of signing in — signup runs before an account exists, and the rest is tenant
 * administration.
 */

export interface SignupStatus {
  enabled: boolean;
  /** Server-side minimum password length, so the form validates the same rule. */
  passwordMinLength: number;
}

export interface SignupInput {
  tenantName: string;
  tenantCode?: string;
  username: string;
  password: string;
  email?: string;
  mobile?: string;
  avatarFileId?: number;
  nickname?: string;
}

export interface SignupResult {
  tenantId: number;
  tenantCode: string;
  tenantName: string;
  userId: number;
}

export type InviteStatus = 'pending' | 'accepted' | 'revoked' | 'expired';

export interface InvitePreview {
  tenantName: string;
  email: string;
  hasTargetUser?: boolean;
  /** True when a live account already owns the invite email. */
  emailRegistered?: boolean;
  status: InviteStatus;
  expiresAt: string;
  acceptedAt?: string | null;
  passwordMinLength?: number;
  /** Display facts for the landing page: who invited, which roles, where. */
  inviterName?: string;
  roleNames?: string[];
  departmentName?: string;
  isTenantAdmin?: boolean;
}

export interface Invite {
  id: number;
  tenantId: number;
  tenantName?: string;
  email: string;
  invitedUserId?: number;
  hasTargetUser?: boolean;
  roleIds: number[];
  departmentId?: number | null;
  positionIds?: number[];
  isTenantAdmin: boolean;
  status: InviteStatus;
  invitedBy: number;
  /** Inviter's display name resolved for the audit list; absent if the user row is gone. */
  inviterName?: string;
  expiresAt: string;
  acceptedBy?: number | null;
  acceptedAt?: string | null;
  createdAt: string;
  deliveryStatus?: string;
  deliveredAt?: string | null;
  deliveryError?: string;
  /** Resolved for the audit list; empty when the referenced row was removed. */
  roleNames?: string[];
  departmentName?: string;
  positionNames?: string[];
  /** Same set with the enabled flag; a disabled position still rides on the invite. */
  positionRefs?: PositionRef[];
}

export interface InviteCandidate {
  id: number;
  username: string;
  nickname: string;
  email: string;
}

export interface CreateInviteInput {
  email: string;
  roleIds: number[];
  departmentId?: number | null;
  positionIds?: number[];
  isTenantAdmin?: boolean;
  ttlHours?: number;
}

export interface RegisterInviteInput {
  username: string;
  password: string;
  nickname?: string;
}

export interface RegisterInviteResult {
  accessToken: string;
  tokenType: string;
  expiresIn: number;
  tenantId: number;
  tenantName: string;
}

export interface CreateInviteResult {
  invite: Invite;
  /** Returned exactly once: only the hash is stored. */
  token: string;
}

export interface Member {
  userId: number;
  username: string;
  nickname: string;
  email: string;
  mobile: string;
  departmentId?: number | null;
  deptName?: string;
  isTenantAdmin: boolean;
  enabled: boolean;
  roleCodes: string[];
  roleNames?: string[];
  postNames?: string[];
  positionIds?: number[];
  /** Same set with the enabled flag; disabled positions render as inactive. */
  postRefs?: PositionRef[];
  createdAt: string;
}

export interface MemberUpdate {
  enabled?: boolean;
  isTenantAdmin?: boolean;
  departmentId?: number | null;
  roleIds?: number[];
  positionIds?: number[];
}

export interface AcceptInviteResult {
  tenantId: number;
  tenantName: string;
}

export const getSignupStatus = () => apiGet<SignupStatus>('/auth/signup-status');

export const registerTenant = (data: SignupInput) => apiPost<SignupResult>('/auth/register', data);

export const previewInvite = (token: string) => apiGet<InvitePreview>(`/auth/invites/${encodeURIComponent(token)}`);

export const registerInvite = (token: string, data: RegisterInviteInput) =>
  apiPost<RegisterInviteResult>(`/auth/invites/${encodeURIComponent(token)}/register`, data);

export const acceptInvite = (token: string) =>
  apiPost<AcceptInviteResult>(`/auth/invites/${encodeURIComponent(token)}/accept`);

export const listMembers = () => apiGet<Member[]>('/tenant/members');

/** Picker read of tenant members for pages whose buttons do not include system:member:query (department leader picker). */
export const listMemberOptions = () => apiGet<Member[]>('/tenant/options/members');

export const updateMember = (userId: number, data: MemberUpdate) =>
  apiPut<{ success: boolean }>(`/tenant/members/${userId}`, data);

export const removeMember = (userId: number) => apiDelete<{ success: boolean }>(`/tenant/members/${userId}`);

export interface InviteListQuery {
  page?: number;
  pageSize?: number;
  status?: InviteStatus;
  keyword?: string;
}

export const listInvites = (params?: InviteListQuery) =>
  apiGet<PagedResult<Invite>>('/tenant/invites', { params });

export const listInviteCandidates = (params?: { keyword?: string; limit?: number }) =>
  apiGet<InviteCandidate[]>('/tenant/invite-candidates', { params });

export const createInvite = (data: CreateInviteInput) => apiPost<CreateInviteResult>('/tenant/invites', data);

export const revokeInvite = (id: number) => apiDelete<{ success: boolean }>(`/tenant/invites/${id}`);

/** The accept link an administrator copies out of the invite dialog. */
export function inviteLink(token: string) {
  const { origin } = window.location;
  return `${origin}/auth/invite/${token}`;
}
