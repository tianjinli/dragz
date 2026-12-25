import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  DatePicker,
  Form,
  Input,
  InputNumber,
  Select,
  Space,
  Switch,
  Tooltip,
  TreeSelect,
  message,
} from 'antd';
import type { Dayjs } from 'dayjs';
import { Pencil, RotateCcw, Search, Unlink, UserPlus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  createInvite,
  listMembers,
  removeMember,
  updateMember,
  type CreateInviteResult,
  type Member,
} from '@/api/lifecycle';
import {
  listDepartmentOptionsApi,
  listPositionOptionsApi,
  listRoleOptionsApi,
  storageFileContentUrl,
  type ResourceRecord,
} from '@/api/system';
import { FormDrawer } from '@/components/FormDrawer';
import { EntityTags } from '@/components/EntityTags';
import { FilePreviewOverlay } from '@/components/FilePreviewOverlay';
import { ValidatedFormItem } from '@/components/FormItemLabel';
import { UserAvatarCell } from '@/components/UserAvatar';
import { InviteIssuedModal } from '@/components/InviteIssuedModal';
import { ListPagePanel } from '@/components/ListPagePanel';
import { Page } from '@/components/Page';
import { PositionTags } from '@/components/PositionTags';
import type { PositionRef } from '@/types';
import {
  buildSelectTree,
  isEnabled,
  reparentOrphanRows,
  selectableRows,
  selectableTagRender,
  selectableTreeRows,
  type SelectOption,
} from '@/components/ResourceCrudPage';
import { TableActionGroup, actionColumnWidth } from '@/components/TableActionGroup';
import { SwitchSettingRow } from '@/components/SwitchSettingRow';
import { TablePanel } from '@/components/TablePanel';
import { useAccessStore } from '@/stores/access';
import { useMailGuard } from '@/hooks/useMailGuard';
import { DEFAULT_INVITE_TTL_HOURS, useSystemConfigStore } from '@/stores/system-config';
import { formatDateTime } from '@/utils/format-time';
import { allFieldPlaceholder } from '@/utils/placeholders';
import { normalizeListColumns } from '@/utils/table-columns';

interface InviteFormValues {
  email: string;
  ttlHours: number;
  isTenantAdmin: boolean;
  roleIds: number[];
  departmentId?: number;
  positionIds?: number[];
}

interface MemberEditValues {
  roleIds: number[];
  departmentId?: number;
  positionIds?: number[];
  isTenantAdmin: boolean;
  enabled: boolean;
}

/** Client-side filters over the membership list (it is not paginated). */
interface MemberFilters {
  keyword: string;
  enabled?: boolean;
  /** A department id; the filter also matches every department below it. */
  departmentId?: number;
  joinedFrom?: string;
  joinedTo?: string;
}

const EMPTY_FILTERS: MemberFilters = { keyword: '' };

/** The chosen department plus every department nested under it. */function departmentSubtreeIds(items: ResourceRecord[], rootId: number): Set<number> {
  const byParent = new Map<number, number[]>();
  items.forEach((item) => {
    const parentId = Number(item.parentId || 0);
    const siblings = byParent.get(parentId) ?? [];
    siblings.push(Number(item.id));
    byParent.set(parentId, siblings);
  });
  const ids = new Set<number>();
  const walk = (id: number) => {
    if (ids.has(id)) return;
    ids.add(id);
    (byParent.get(id) ?? []).forEach(walk);
  };
  walk(rootId);
  return ids;
}

/**
 * The server clamps pageSize to 200 (normalizePage), so a large position list
 * must be paged through — a single oversized page request would be silently
 * truncated and the dropdown would lose entries beyond the cap.
 */
const POSITION_PAGE_SIZE = 200;

async function loadAllPositions(): Promise<ResourceRecord[]> {
  const first = await listPositionOptionsApi({ page: 1, pageSize: POSITION_PAGE_SIZE });
  const items = [...(first.items ?? [])];
  const total = Number(first.total ?? items.length);
  const pages = Math.ceil(total / POSITION_PAGE_SIZE);
  for (let page = 2; page <= pages; page += 1) {
    const next = await listPositionOptionsApi({ page, pageSize: POSITION_PAGE_SIZE });
    items.push(...(next.items ?? []));
  }
  return items;
}

/** True when a request failed with 403 (missing permission), not a network hiccup. */
function isForbidden(err: unknown): boolean {
  return Boolean(err && typeof err === 'object' && (err as { response?: { status?: number } }).response?.status === 403);
}

/**
 * Positions for one member row. The API sends postRefs (id + enabled) so a
 * disabled position shows as inactive; older payloads and test fixtures only
 * carry postNames, which still render as plain tags instead of an empty cell.
 */
function memberPositions(row: Member): PositionRef[] {
  if (row.postRefs?.length) return row.postRefs;
  return (row.postNames ?? []).map((name) => ({ name }));
}

/**
 * Tenant membership: who is in this tenant, and who has been invited.
 *
 * Members and invitations are one screen because they answer one question —
 * "who can use this workspace". A member is a global account plus a
 * tenant-scoped row; an invitation is the pending version of that row.
 */
export function MemberPage() {
  const { t } = useTranslation();
  // userId is serialized as a string on the profile. Comparing it as a number
  // keeps "you cannot disable or remove yourself" working across the two types.
  const currentUserId = Number(useAccessStore((state) => state.userInfo?.userId) ?? 0);
  const [members, setMembers] = useState<Member[]>([]);
  const [roles, setRoles] = useState<ResourceRecord[]>([]);
  const [departments, setDepartments] = useState<ResourceRecord[]>([]);
  const [positions, setPositions] = useState<ResourceRecord[]>([]);
  // Option sources the operator is not allowed to read (403). Each one feeds
  // a picker; without the alert the pickers just look inexplicably empty.
  const [deniedOptions, setDeniedOptions] = useState<string[]>([]);

  const noteOptionLoadFailure = useCallback((source: string, err: unknown) => {
    if (isForbidden(err)) {
      setDeniedOptions((previous) => (previous.includes(source) ? previous : [...previous, source]));
    }
  }, []);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [inviteOpen, setInviteOpen] = useState(false);
  // When no default SMTP account exists, the invite button opens a guide that
  // deep-links to mail config and resumes this dialog once an account is saved.
  const { request: requestInvite, modal: mailGuardModal } = useMailGuard({
    action: 'invite',
    onResume: () => setInviteOpen(true),
  });
  const [issued, setIssued] = useState<CreateInviteResult>();
  const [inviteForm] = Form.useForm<InviteFormValues>();
  // Search drafts vs applied filters: the table only changes on 查询/重置,
  // matching the platform list pages.
  const [draft, setDraft] = useState<MemberFilters>(EMPTY_FILTERS);
  const [joinedRange, setJoinedRange] = useState<[Dayjs | null, Dayjs | null] | null>(null);
  const [filters, setFilters] = useState<MemberFilters>(EMPTY_FILTERS);
  const [editing, setEditing] = useState<Member>();
  const [previewFile, setPreviewFile] = useState<ResourceRecord | null>(null);
  const [editForm] = Form.useForm<MemberEditValues>();

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setMembers(await listMembers());
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
    void listRoleOptionsApi()
      .then(setRoles)
      .catch((err: unknown) => {
        setRoles([]);
        noteOptionLoadFailure('role', err);
      });
    void listDepartmentOptionsApi()
      .then(setDepartments)
      .catch((err: unknown) => {
        setDepartments([]);
        noteOptionLoadFailure('department', err);
      });
    void loadAllPositions()
      .then(setPositions)
      .catch((err: unknown) => {
        setPositions([]);
        noteOptionLoadFailure('position', err);
      });
  }, [load]);

  // A member row carries role codes; the edit drawer maps them back to ids to
  // preselect the role picker.
  const roleIdByCode = useMemo(() => {
    const index = new Map<string, number>();
    roles.forEach((role) => {
      if (typeof role.code === 'string') index.set(role.code, Number(role.id));
    });
    return index;
  }, [roles]);

  // Only live roles are offered. A role that was disabled after it was
  // assigned stays visible in the edit drawer, greyed out, so saving the
  // member does not silently lose the reference.
  const currentRoleIds = useMemo(
    () =>
      (editing?.roleCodes ?? [])
        .map((code) => roleIdByCode.get(code))
        .filter((id): id is number => typeof id === 'number'),
    [editing, roleIdByCode],
  );
  const roleOptions = useMemo(
    () =>
      selectableRows(roles, currentRoleIds).map(({ row: role, disabled }) => ({
        label: `${String(role.name ?? role.code ?? role.id)}${disabled ? ` · ${t('common.disabledOption')}` : ''}`,
        value: Number(role.id),
        disabled,
      })),
    [roles, currentRoleIds, t],
  );
  // Filters and the invite drawer only offer live departments.
  const deptSelectOptions = useMemo<SelectOption[]>(
    () =>
      departments
        .filter((item) => isEnabled(item.enabled))
        .map((item) => ({
          label: String(item.name ?? item.code ?? item.id),
          parentId: Number(item.parentId || 0),
          value: Number(item.id),
        })),
    [departments],
  );
  const deptTreeData = useMemo(
    () => buildSelectTree(reparentOrphanRows(deptSelectOptions)),
    [deptSelectOptions],
  );
  // The edit drawer additionally keeps the member's current department even
  // when it is disabled, plus the ancestors the tree needs to render it.
  const deptFormTreeData = useMemo(
    () =>
      buildSelectTree(
        selectableTreeRows(
          departments,
          editing?.departmentId ? [editing.departmentId] : [],
        ).map(({ row: item, disabled }) => ({
          label: `${String(item.name ?? item.code ?? item.id)}${disabled ? ` · ${t('common.disabledOption')}` : ''}`,
          parentId: Number(item.parentId || 0),
          value: Number(item.id),
          disabled,
        })),
      ),
    [departments, editing, t],
  );
  const positionOptions = useMemo(
    () =>
      selectableRows(positions, editing?.positionIds ?? []).map(
        ({ row: item, disabled }) => ({
          label: `${String(item.name ?? item.code ?? item.id)}${disabled ? ` · ${t('common.disabledOption')}` : ''}`,
          value: Number(item.id),
          disabled,
        }),
      ),
    [positions, editing, t],
  );
  // Editing keeps the member's current references even when the role, post or
  // department was disabled later: status is a display flag, not a silent
  // cleanup trigger. The fields show them greyed out and submit them as-is.
  const editableRoleIds = useMemo(
    () => new Set(roleOptions.map((option) => Number(option.value))),
    [roleOptions],
  );
  const editablePositionIds = useMemo(
    () => new Set(positionOptions.map((option) => Number(option.value))),
    [positionOptions],
  );
  const editableDepartmentIds = useMemo(() => {
    const ids = new Set<number>();
    const walk = (nodes: typeof deptFormTreeData) => {
      nodes.forEach((node) => {
        ids.add(Number(node.value));
        if (node.children) walk(node.children);
      });
    };
    walk(deptFormTreeData);
    return ids;
  }, [deptFormTreeData]);
  // Invites always start empty, so only live options can be picked there.
  const invitableRoleIds = useMemo(
    () => new Set(roles.filter((item) => isEnabled(item.enabled)).map((item) => Number(item.id))),
    [roles],
  );
  const invitablePositionIds = useMemo(
    () => new Set(positions.filter((item) => isEnabled(item.enabled)).map((item) => Number(item.id))),
    [positions],
  );
  const invitableDepartmentIds = useMemo(
    () => new Set(deptSelectOptions.map((option) => Number(option.value))),
    [deptSelectOptions],
  );

  const inviteTtlHours = useSystemConfigStore((state) => {
    const raw = Number(state.values['security.inviteTtlHours']);
    return Number.isFinite(raw) && raw > 0 && raw <= 24 * 30
      ? raw
      : DEFAULT_INVITE_TTL_HOURS;
  });
  const inviteInitialValues = useMemo<Record<string, unknown>>(
    () => ({ ttlHours: inviteTtlHours, isTenantAdmin: false, roleIds: [], positionIds: [] }),
    [inviteTtlHours],
  );
  const adminRoleId = roleIdByCode.get('tenant_admin');

  const pinAdminRole = (roleIds: number[] | undefined, enabled: boolean) => {
    const ids = Array.isArray(roleIds) ? [...roleIds] : [];
    if (!enabled || typeof adminRoleId !== 'number') return ids;
    return ids.includes(adminRoleId) ? ids : [...ids, adminRoleId];
  };

  const applySearch = () => {
    setFilters({
      keyword: draft.keyword.trim(),
      enabled: draft.enabled,
      departmentId: draft.departmentId,
      joinedFrom: joinedRange?.[0]?.startOf('day').toISOString(),
      joinedTo: joinedRange?.[1]?.endOf('day').toISOString(),
    });
  };
  const resetSearch = () => {
    setDraft(EMPTY_FILTERS);
    setJoinedRange(null);
    setFilters(EMPTY_FILTERS);
  };

  const visibleMembers = useMemo(() => {
    const keyword = filters.keyword.toLowerCase();
    const departmentIds =
      filters.departmentId === undefined
        ? undefined
        : departmentSubtreeIds(departments, filters.departmentId);
    return members.filter((row) => {
      if (keyword) {
        const haystack = `${row.username} ${row.mobile} ${row.email}`.toLowerCase();
        if (!haystack.includes(keyword)) return false;
      }
      if (filters.enabled !== undefined && isEnabled(row.enabled) !== filters.enabled) return false;
      if (departmentIds && !departmentIds.has(Number(row.departmentId))) return false;
      if (filters.joinedFrom && new Date(row.createdAt) < new Date(filters.joinedFrom)) return false;
      if (filters.joinedTo && new Date(row.createdAt) > new Date(filters.joinedTo)) return false;
      return true;
    });
  }, [departments, members, filters]);

  // The edit form is mounted only while the drawer is open. Feed every field
  // through initialValues (with a per-member key) instead of setFieldsValue
  // before mount: Switch fields registered afterwards can otherwise miss the
  // pre-set checked value on the first render.
  const editInitialValues = useCallback(
    (row: Member): MemberEditValues => ({
      roleIds: row.roleCodes
        .map((code) => roleIdByCode.get(code))
        .filter((id): id is number => typeof id === 'number'),
      departmentId: row.departmentId ?? undefined,
      positionIds: row.positionIds ?? [],
      isTenantAdmin: row.isTenantAdmin,
      enabled: row.enabled,
    }),
    [roleIdByCode],
  );

  // A reused Form instance does not re-apply initialValues on remount, so
  // refresh after the drawer's fields have registered. This keeps both
  // switches in step with the row being edited.
  useEffect(() => {
    if (!editing) return;
    editForm.setFieldsValue(editInitialValues(editing));
  }, [editing, editForm, editInitialValues]);

  const openEdit = (row: Member) => setEditing(row);

  const submitEdit = async () => {
    if (!editing) return;
    const values = await editForm.validateFields();
    // Product rule: is_tenant_admin keeps the built-in tenant_admin role.
    const assignedRoles =
      values.isTenantAdmin && typeof adminRoleId === 'number' && !values.roleIds.includes(adminRoleId)
        ? [...values.roleIds, adminRoleId]
        : values.roleIds;
    const roleIds = assignedRoles.filter((id) => editableRoleIds.has(Number(id)));
    const departmentId =
      values.departmentId && editableDepartmentIds.has(Number(values.departmentId))
        ? values.departmentId
        : undefined;
    const positionIds = (values.positionIds ?? []).filter((id) => editablePositionIds.has(Number(id)));
    setSaving(true);
    try {
      await updateMember(editing.userId, {
        roleIds,
        departmentId,
        positionIds,
        isTenantAdmin: values.isTenantAdmin,
      });
      void message.success(t('system.members.updated'));
      setEditing(undefined);
      await load();
    } catch {
      /* the request layer surfaces the message */
    } finally {
      setSaving(false);
    }
  };

  /** Inline status toggle: flip and reload; a refusal reloads the true state. */
  const toggleMemberStatus = async (row: Member, enabled: boolean) => {
    try {
      await updateMember(row.userId, { enabled });
      void message.success(t('system.members.updated'));
      await load();
    } catch {
      await load();
    }
  };

  const removeMemberAndReload = async (row: Member) => {
    try {
      await removeMember(row.userId);
      void message.success(t('system.members.removed'));
    } finally {
      // Reload even on failure: the row may have changed (e.g. a 409 from the
      // last-admin guard) and the switch/icon should reflect the server state.
      await load();
    }
  };

  const submitInvite = async () => {
    let values: InviteFormValues;
    try {
      values = await inviteForm.validateFields();
    } catch {
      return;
    }
    const roleIds = pinAdminRole(values.roleIds, values.isTenantAdmin).filter((id) => invitableRoleIds.has(Number(id)));
    const departmentId =
      values.departmentId && invitableDepartmentIds.has(Number(values.departmentId))
        ? values.departmentId
        : undefined;
    const positionIds = (values.positionIds ?? []).filter((id) => invitablePositionIds.has(Number(id)));
    setSaving(true);
    try {
      const result = await createInvite({
        email: values.email.trim(),
        // TTL is always taken from system config; the form field is read-only.
        ttlHours: inviteTtlHours,
        isTenantAdmin: values.isTenantAdmin,
        roleIds,
        departmentId,
        positionIds,
      });
      setInviteOpen(false);
      setIssued(result);
      await load();
    } catch {
      /* the request layer surfaces the message */
    } finally {
      setSaving(false);
    }
  };

  return (
    <Page>
      <Card className="table-card fit-list">
        {deniedOptions.length > 0 && (
          <Alert
            showIcon
            type="warning"
            style={{ marginBottom: 12 }}
            message={t('system.members.optionPermissionDenied', {
              sources: deniedOptions.map((source) => t(`system.members.optionSource.${source}`)).join('、'),
            })}
          />
        )}
        <ListPagePanel
          title={t('system.members.membersTitle')}
          toolbar={{
            actions: (
              <Tooltip title={t('system.members.invite')}>
                <Button
                  aria-label={t('system.members.invite')}
                  icon={<UserPlus size={16} />}
                  type="primary"
                  onClick={() => requestInvite(() => setInviteOpen(true))}
                />
              </Tooltip>
            ),
            search: (
              <Space wrap>
                <Input
                  allowClear
                  placeholder={t('system.members.keywordPlaceholder')}
                  style={{ width: 220 }}
                  value={draft.keyword}
                  onChange={(event) => setDraft((prev) => ({ ...prev, keyword: event.target.value }))}
                  onPressEnter={applySearch}
                />
                <TreeSelect
                  allowClear
                  classNames={{ popup: { root: 'department-tree-select-dropdown' } }}
                  placeholder={allFieldPlaceholder(t('system.members.department'))}
                  showSearch
                  style={{ width: 220 }}
                  treeData={deptTreeData}
                  treeDefaultExpandAll
                  treeNodeFilterProp="label"
                  treeNodeLabelProp="label"
                  value={draft.departmentId}
                  onChange={(value: number | undefined) =>
                    setDraft((prev) => ({ ...prev, departmentId: value }))
                  }
                />
                <Select
                  allowClear
                  options={[
                    { label: t('common.enabled'), value: true },
                    { label: t('common.disabled'), value: false },
                  ]}
                  placeholder={allFieldPlaceholder(t('common.status'))}
                  style={{ width: 120 }}
                  value={draft.enabled}
                  onChange={(value) => setDraft((prev) => ({ ...prev, enabled: value }))}
                />
                <DatePicker.RangePicker
                  allowClear
                  placeholder={[t('system.members.joinedAt'), t('system.members.joinedAt')]}
                  style={{ width: 244 }}
                  value={joinedRange}
                  onChange={(range) => setJoinedRange(range)}
                />
                <Tooltip title={t('crud.query')}>
                  <Button aria-label={t('crud.query')} icon={<Search size={16} />} type="primary" onClick={applySearch} />
                </Tooltip>
                <Tooltip title={t('common.reset')}>
                  <Button aria-label={t('common.reset')} icon={<RotateCcw size={16} />} onClick={resetSearch} />
                </Tooltip>
              </Space>
            ),
          }}
          >
          <TablePanel
            bordered
            className="list-page-table"
            columns={normalizeListColumns<Member>([
              {
                title: t('system.members.avatar'),
                dataIndex: 'avatarFileId',
                width: 72,
                render: (value: number, row: Member) => {
                  const fileId = Number(value) || 0;
                  return (
                    <UserAvatarCell
                      label={t('common.preview')}
                      name={row.nickname || row.username}
                      src={fileId ? storageFileContentUrl(fileId) : undefined}
                      onClick={
                        fileId
                          ? () =>
                              setPreviewFile({
                                id: fileId,
                                name: row.nickname || row.username || String(fileId),
                                mimeType: 'image/*',
                                accessType: 'public',
                              })
                          : undefined
                      }
                    />
                  );
                },
              },
              { title: t('system.members.account'), dataIndex: 'username', width: 150 },
              {
                title: t('system.members.name'),
                dataIndex: 'nickname',
                width: 150,
                render: (value: string) => value || null,
              },
              {
                title: t('system.members.mobile'),
                dataIndex: 'mobile',
                width: 140,
                render: (value: string) => value || '—',
              },
              { title: t('system.members.email'), dataIndex: 'email', width: 220 },
              {
                title: t('system.members.roles'),
                key: 'roles',
                width: 220,
                render: (_: unknown, row: Member) => {
                  const names = row.roleNames?.length ? row.roleNames : row.roleCodes;
                  return <EntityTags align="center" items={names.map((name) => ({ name }))} />;
                },
              },
              {
                title: t('system.members.department'),
                dataIndex: 'deptName',
                width: 150,
                render: (value: string) => value || '—',
              },
              {
                title: t('system.members.post'),
                key: 'post',
                width: 180,
                render: (_: unknown, row: Member) => (
                  <PositionTags align="center" items={memberPositions(row)} />
                ),
              },
              {
                title: t('common.status'),
                dataIndex: 'enabled',
                width: 120,
                align: 'center',
                render: (value: boolean, row: Member) => (
                  <Switch
                    checked={isEnabled(value)}
                    checkedChildren={t('common.enabled')}
                    disabled={row.userId === currentUserId}
                    unCheckedChildren={t('common.disabled')}
                    onChange={(enabled) => void toggleMemberStatus(row, enabled)}
                  />
                ),
              },
              {
                title: t('system.members.joinedAt'),
                dataIndex: 'createdAt',
                width: 180,
                render: (value: string) => (value ? formatDateTime(value) : '—'),
              },
              {
                title: t('common.actions'),
                key: 'actions',
                width: actionColumnWidth(2),
                render: (_: unknown, row: Member) => (
                  <TableActionGroup
                    actions={[
                      {
                        icon: <Pencil size={16} />,
                        label: t('common.edit'),
                        onClick: () => openEdit(row),
                      },
                      {
                        icon: <Unlink size={16} />,
                        label: t('common.remove'),
                        danger: true,
                        disabled: row.userId === currentUserId,
                        confirmTitle: t('system.members.removeConfirmTitle', {
                          name: row.nickname || row.username,
                        }),
                        confirmDescription: t('system.members.removeConfirmDesc'),
                        confirmOkText: t('system.members.removeConfirmOk'),
                        onClick: () => removeMemberAndReload(row),
                      },
                    ]}
                  />
                ),
              },
            ])}
            dataSource={visibleMembers}
            loading={loading}
            pagination={false}
            rowKey="userId"
            scroll={{ x: 'max-content' }}
            sticky
          />
        </ListPagePanel>
      </Card>

      <FormDrawer
        confirmLoading={saving}
        form={editForm}
        initialValues={editing ? ({ ...editInitialValues(editing) } as Record<string, unknown>) : undefined}
        open={!!editing}
        title={t('system.members.editTitle')}
        onClose={() => setEditing(undefined)}
        onOk={() => void submitEdit()}
      >
        {editing ? (
          <Form
            key={editing.userId}
            form={editForm}
            initialValues={editInitialValues(editing)}
            layout="vertical"
            preserve={false}
          >
            {/* A member without an email (mobile-only account) has nothing to
                show here, so the row is dropped instead of rendering an empty
                disabled input with a dash. */}
            {editing.email ? (
              <Form.Item label={t('system.members.email')}>
                <Input value={editing.email} disabled />
              </Form.Item>
            ) : null}
            <Form.Item
              className="form-switch-setting-item"
              name="isTenantAdmin"
              valuePropName="checked"
              getValueFromEvent={(enabled: boolean) => {
                editForm.setFieldsValue({
                  roleIds: pinAdminRole(editForm.getFieldValue('roleIds'), enabled),
                });
                return enabled;
              }}
            >
              <SwitchSettingRow
                descriptionOff={t('system.members.tenantAdminDisabledSummary')}
                descriptionOn={t('system.members.tenantAdminEnabledSummary')}
                disabled={editing.userId === currentUserId}
                title={t('system.members.tenantAdmin')}
              />
            </Form.Item>
            <Form.Item noStyle shouldUpdate={(prev, next) => prev.isTenantAdmin !== next.isTenantAdmin}>
              {() => {
                const adminOn = !!editForm.getFieldValue('isTenantAdmin');
                return (
                  <ValidatedFormItem
                    label={t('system.members.roles')}
                    name="roleIds"
                    rules={[{ required: true, message: t('system.members.rolesRequired') }]}
                  >
                    <Select
                      mode="multiple"
                      options={roleOptions.map((opt) => ({
                        ...opt,
                        // Merge: status-disabled roles stay greyed; the built-in
                        // admin role is also pinned while the switch is on.
                        disabled:
                          !!opt.disabled ||
                          (adminOn &&
                            typeof adminRoleId === 'number' &&
                            opt.value === adminRoleId),
                      }))}
                      maxTagCount="responsive"
                      // Status-disabled roles may be dropped (kept-but-removable),
                      // but the built-in admin role is pinned while the switch is
                      // on — suppress its × so it can't be "removed" just to be
                      // re-added by pinAdminRole on the next change.
                      tagRender={(props) =>
                        selectableTagRender(
                          props,
                          (value) =>
                            !(
                              adminOn &&
                              typeof adminRoleId === 'number' &&
                              Number(value) === adminRoleId
                            ),
                        )
                      }
                      onChange={(next: number[]) => {
                        editForm.setFieldsValue({ roleIds: pinAdminRole(next, adminOn) });
                      }}
                    />
                  </ValidatedFormItem>
                );
              }}
            </Form.Item>
            <ValidatedFormItem label={t('system.members.department')} name="departmentId">
              <TreeSelect
                allowClear
                className="full-width"
                classNames={{ popup: { root: 'department-tree-select-dropdown' } }}
                showSearch
                treeData={deptFormTreeData}
                treeDefaultExpandAll
                treeNodeFilterProp="label"
                treeNodeLabelProp="label"
              />
            </ValidatedFormItem>
            <ValidatedFormItem label={t('system.members.post')} name="positionIds">
              <Select
                allowClear
                mode="multiple"
                options={positionOptions}
                maxTagCount="responsive"
                tagRender={selectableTagRender}
              />
            </ValidatedFormItem>
          </Form>
        ) : null}
      </FormDrawer>

      <FormDrawer
        confirmLoading={saving}
        form={inviteForm}
        initialValues={inviteInitialValues}
        open={inviteOpen}
        title={t('system.members.invite')}
        onClose={() => setInviteOpen(false)}
        onOk={() => void submitInvite()}
      >
        <Form
          key={inviteOpen ? 'invite-open' : 'invite-closed'}
          form={inviteForm}
          initialValues={inviteInitialValues}
          layout="vertical"
          preserve={false}
        >
          <ValidatedFormItem
            extra={t('system.members.emailHint')}
            label={t('system.members.email')}
            name="email"
            rules={[
              { required: true, message: t('system.members.emailRequired') },
              { type: 'email', message: t('validation.email') },
            ]}
          >
            <Input maxLength={255} />
          </ValidatedFormItem>
          <ValidatedFormItem
            label={t('system.members.ttlHours')}
            name="ttlHours"
          >
            <InputNumber
              suffix={t('system.members.ttlUnit')}
              className="full-width"
              disabled
              precision={0}
            />
          </ValidatedFormItem>
          <Form.Item
            className="form-switch-setting-item"
            name="isTenantAdmin"
            valuePropName="checked"
            getValueFromEvent={(enabled: boolean) => {
              inviteForm.setFieldsValue({
                roleIds: pinAdminRole(inviteForm.getFieldValue('roleIds'), enabled),
              });
              return enabled;
            }}
          >
            <SwitchSettingRow
              descriptionOff={t('system.members.tenantAdminDisabledSummary')}
              descriptionOn={t('system.members.tenantAdminEnabledSummary')}
              title={t('system.members.tenantAdmin')}
            />
          </Form.Item>
          <Form.Item noStyle shouldUpdate={(prev, next) => prev.isTenantAdmin !== next.isTenantAdmin}>
            {() => {
              const adminOn = !!inviteForm.getFieldValue('isTenantAdmin');
              return (
                <ValidatedFormItem
                  label={t('system.members.roles')}
                  name="roleIds"
                  rules={[{ required: true, message: t('system.members.rolesRequired') }]}
                >
                  <Select
                    mode="multiple"
                    options={roleOptions.map((opt) => ({
                      ...opt,
                      disabled:
                        !!opt.disabled ||
                        (adminOn &&
                          typeof adminRoleId === 'number' &&
                          opt.value === adminRoleId),
                    }))}
                    maxTagCount="responsive"
                    onChange={(next: number[]) => {
                      inviteForm.setFieldsValue({ roleIds: pinAdminRole(next, adminOn) });
                    }}
                  />
                </ValidatedFormItem>
              );
            }}
          </Form.Item>
          <ValidatedFormItem label={t('system.members.department')} name="departmentId">
            <TreeSelect
              allowClear
              className="full-width"
              classNames={{ popup: { root: 'department-tree-select-dropdown' } }}
              showSearch
              treeData={deptTreeData}
              treeDefaultExpandAll
              treeNodeFilterProp="label"
              treeNodeLabelProp="label"
            />
          </ValidatedFormItem>
          <ValidatedFormItem label={t('system.members.post')} name="positionIds">
            <Select
              allowClear
              mode="multiple"
              options={positionOptions}
              maxTagCount="responsive"
            />
          </ValidatedFormItem>
        </Form>
      </FormDrawer>

      <InviteIssuedModal
        open={!!issued}
        token={issued?.token}
        onClose={() => setIssued(undefined)}
      />

      <FilePreviewOverlay
        file={previewFile}
        onClose={() => setPreviewFile(null)}
      />
      {mailGuardModal}
    </Page>
  );
}
