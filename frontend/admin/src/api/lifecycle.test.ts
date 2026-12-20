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
  acceptInvite,
  createInvite,
  inviteLink,
  listInviteCandidates,
  listInvites,
  listMemberOptions,
  listMembers,
  previewInvite,
  registerInvite,
  registerTenant,
  removeMember,
  revokeInvite,
  updateMember,
} from './lifecycle';

describe('tenant lifecycle api', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('reads signup status and posts tenant registration', () => {
    const signup = { username: 'u', password: 'p', tenantName: 'T' };
    registerTenant(signup);
    expect(mocks.apiPost).toHaveBeenCalledWith('/auth/register', signup);
  });

  it('encodes the invite token into preview/register/accept URLs', () => {
    previewInvite('a/b c');
    expect(mocks.apiGet).toHaveBeenCalledWith('/auth/invites/a%2Fb%20c');

    const registerInput = { username: 'u', password: 'p' };
    registerInvite('tok', registerInput);
    expect(mocks.apiPost).toHaveBeenCalledWith('/auth/invites/tok/register', registerInput);

    acceptInvite('tok');
    expect(mocks.apiPost).toHaveBeenCalledWith('/auth/invites/tok/accept');
  });

  it('lists and mutates members', () => {
    listMembers();
    listMemberOptions();
    expect(mocks.apiGet).toHaveBeenNthCalledWith(1, '/tenant/members');
    expect(mocks.apiGet).toHaveBeenNthCalledWith(2, '/tenant/options/members');

    updateMember(7, { enabled: false, roleIds: [1] });
    expect(mocks.apiPut).toHaveBeenCalledWith('/tenant/members/7', { enabled: false, roleIds: [1] });

    removeMember(7);
    expect(mocks.apiDelete).toHaveBeenCalledWith('/tenant/members/7');
  });

  it('queries the invite audit list with params and manages invites', () => {
    listInvites({ page: 2, pageSize: 20, status: 'pending', keyword: 'a' });
    expect(mocks.apiGet).toHaveBeenCalledWith('/tenant/invites', {
      params: { page: 2, pageSize: 20, status: 'pending', keyword: 'a' },
    });

    listInviteCandidates({ keyword: 'neo', limit: 10 });
    expect(mocks.apiGet).toHaveBeenCalledWith('/tenant/invite-candidates', {
      params: { keyword: 'neo', limit: 10 },
    });

    const input = { email: 'a@b.c', roleIds: [1, 2], ttlHours: 72 };
    createInvite(input);
    expect(mocks.apiPost).toHaveBeenCalledWith('/tenant/invites', input);

    revokeInvite(9);
    expect(mocks.apiDelete).toHaveBeenCalledWith('/tenant/invites/9');
  });

  it('builds the absolute invite link from the page origin', () => {
    const { origin } = window.location;
    expect(inviteLink('tok')).toBe(`${origin}/auth/invite/tok`);
  });
});
