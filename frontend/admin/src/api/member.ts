import { apiDelete, apiGet } from "./request";
import type { UserSocialBinding } from "./system";

/** One tenant relationship of a global member account. */
export interface MemberAccountMembership {
  tenantId: number;
  tenantCode: string;
  tenantName: string;
  tenantEnabled: boolean;
  tenantLive: boolean;
  levelId: number;
  levelName: string;
  levelCode: string;
  points: number;
  growth: number;
  source: string;
  enabled: boolean;
  joinedAt: string;
  lastActiveAt?: string | null;
  remark: string;
}

/** Platform console view of one global member account (plugins/member). */
export interface MemberAccountDetail {
  id: number;
  nickname: string;
  mobile: string;
  email: string;
  gender: number;
  avatarFileId?: number;
  enabled: boolean;
  registeredAt: string;
  lastLoginAt?: string | null;
  remark: string;
  membershipCount: number;
  socialBindings: UserSocialBinding[];
  birthday?: string;
  memberships?: MemberAccountMembership[];
}

export const getMemberAccountApi = (id: number) =>
  apiGet<MemberAccountDetail>(`/member/accounts/${id}`);
export const unbindMemberAccountSocialApi = (
  accountId: number,
  bindingId: number,
) =>
  apiDelete<void>(`/member/accounts/${accountId}/social-bindings/${bindingId}`);
