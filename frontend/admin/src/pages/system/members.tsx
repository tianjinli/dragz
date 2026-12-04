import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Button,
  Card,
  DatePicker,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Switch,
  Tabs,
  Tag,
  Tooltip,
  message,
} from 'antd';
import type { Dayjs } from 'dayjs';
import { Pencil, RotateCcw, Search, Trash2, UserPlus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  createInvite,
  listInvites,
  listMembers,
  removeMember,
  revokeInvite,
  updateMember,
  type CreateInviteResult,
  type Invite,
  type Member,
} from '@/api/lifecycle';
import { listDepartmentsApi, listPositionsApi, listRolesApi, type ResourceRecord } from '@/api/system';
import { FormDrawer } from '@/components/FormDrawer';
import { formFieldTooltip, ValidatedFormItem } from '@/components/FormItemLabel';
import { InviteIssuedModal } from '@/components/InviteIssuedModal';
import { ListPagePanel } from '@/components/ListPagePanel';
import { Page } from '@/components/Page';
import { TableActionGroup, actionColumnWidth } from '@/components/TableActionGroup';
import { TablePanel } from '@/components/TablePanel';
import { useAccessStore } from '@/stores/access';
import { DEFAULT_INVITE_TTL_HOURS, useSystemConfigStore } from '@/stores/system-config';
import { formatDateTime } from '@/utils/format-time';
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
  status?: number;
  joinedFrom?: string;
  joinedTo?: string;
}

const EMPTY_FILTERS: MemberFilters = { keyword: '' };

/** Indented flat options from the department list (parentId-keyed records). */
function departmentOptions(items: ResourceRecord[]) {
  const byParent = new Map<number, ResourceRecord[]>();
  items.forEach((item) => {
    const parentId = Number(item.parentId ?? 0);
    const bucket = byParent.get(parentId) ?? [];
    bucket.push(item);
    byParent.set(parentId, bucket);
  });
  const options: { label: string; value: number }[] = [];
  const walk = (parentId: number, depth: number) => {
    (byParent.get(parentId) ?? [])
      .slice()
      .sort((a, b) => Number(a.sort ?? 0) - Number(b.sort ?? 0) || Number(a.id) - Number(b.id))
      .forEach((item) => {
        options.push({ label: `${'\u3000'.repeat(depth)}${item.name ?? item.code ?? item.id}`, value: Number(item.id) });
        walk(Number(item.id), depth + 1);
      });
  };
  walk(0, 0);
  return options.length ? options : items.map((item) => ({ label: String(item.name ?? item.id), value: Number(item.id) }));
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
  const [invites, setInvites] = useState<Invite[]>([]);
  const [roles, setRoles] = useState<ResourceRecord[]>([]);
  const [departments, setDepartments] = useState<ResourceRecord[]>([]);
  const [positions, setPositions] = useState<ResourceRecord[]>([]);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [tab, setTab] = useState('members');
  const [inviteOpen, setInviteOpen] = useState(false);
  const [issued, setIssued] = useState<CreateInviteResult>();
  const [inviteForm] = Form.useForm<InviteFormValues>();
  // Search drafts vs applied filters: the table only changes on 查询/重置,
  // matching the platform list pages.
  const [draft, setDraft] = useState<MemberFilters>(EMPTY_FILTERS);
  const [joinedRange, setJoinedRange] = useState<[Dayjs | null, Dayjs | null] | null>(null);
  const [filters, setFilters] = useState<MemberFilters>(EMPTY_FILTERS);
  const [editing, setEditing] = useState<Member>();
  const [editForm] = Form.useForm<MemberEditValues>();

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [memberRows, inviteRows] = await Promise.all([listMembers(), listInvites()]);
      setMembers(memberRows);
      setInvites(inviteRows);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
    void listRolesApi()
      .then(setRoles)
      .catch(() => setRoles([]));
    void listDepartmentsApi()
      .then(setDepartments)
      .catch(() => setDepartments([]));
    void listPositionsApi({ page: 1, pageSize: 500 })
      .then((result) => setPositions(result.items ?? []))
      .catch(() => setPositions([]));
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

  const roleOptions = useMemo(
    () => roles.map((role) => ({ label: String(role.name ?? role.code ?? role.id), value: Number(role.id) })),
    [roles],
  );
  const roleNameById = useMemo(() => {
    const index = new Map<number, string>();
    roles.forEach((role) => index.set(Number(role.id), String(role.name ?? role.code ?? role.id)));
    return index;
  }, [roles]);
  const deptOptions = useMemo(() => departmentOptions(departments), [departments]);
  const deptNameById = useMemo(() => {
    const index = new Map<number, string>();
    departments.forEach((item) => index.set(Number(item.id), String(item.name ?? item.code ?? item.id)));
    return index;
  }, [departments]);
  const positionOptions = useMemo(
    () => positions.map((item) => ({ label: String(item.name ?? item.code ?? item.id), value: Number(item.id) })),
    [positions],
  );
  const positionNameById = useMemo(() => {
    const index = new Map<number, string>();
    positions.forEach((item) => index.set(Number(item.id), String(item.name ?? item.code ?? item.id)));
    return index;
  }, [positions]);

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
      status: draft.status,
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
    return members.filter((row) => {
      if (keyword) {
        const haystack = `${row.username} ${row.mobile} ${row.email}`.toLowerCase();
        if (!haystack.includes(keyword)) return false;
      }
      if (filters.status !== undefined && row.status !== filters.status) return false;
      if (filters.joinedFrom && new Date(row.createdAt) < new Date(filters.joinedFrom)) return false;
      if (filters.joinedTo && new Date(row.createdAt) > new Date(filters.joinedTo)) return false;
      return true;
    });
  }, [members, filters]);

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
      enabled: row.status === 1,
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
    const roleIds =
      values.isTenantAdmin && typeof adminRoleId === 'number' && !values.roleIds.includes(adminRoleId)
        ? [...values.roleIds, adminRoleId]
        : values.roleIds;
    setSaving(true);
    try {
      await updateMember(editing.userId, {
        roleIds,
        departmentId: values.departmentId,
        positionIds: values.positionIds ?? [],
        isTenantAdmin: values.isTenantAdmin,
        status: values.enabled ? 1 : 0,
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
      await updateMember(row.userId, { status: enabled ? 1 : 0 });
      void message.success(t('system.members.updated'));
      await load();
    } catch {
      await load();
    }
  };

  const confirmRemove = (row: Member) => {
    Modal.confirm({
      title: t('system.members.removeConfirmTitle', { name: row.displayName || row.username }),
      content: t('system.members.removeConfirmDesc'),
      okText: t('common.confirm'),
      okButtonProps: { danger: true },
      cancelText: t('common.cancel'),
      onOk: async () => {
        await removeMember(row.userId);
        void message.success(t('system.members.removed'));
        await load();
      },
    });
  };

  const submitInvite = async () => {
    let values: InviteFormValues;
    try {
      values = await inviteForm.validateFields();
    } catch {
      return;
    }
    const roleIds = pinAdminRole(values.roleIds, values.isTenantAdmin);
    setSaving(true);
    try {
      const result = await createInvite({
        email: values.email.trim(),
        // TTL is always taken from system config; the form field is read-only.
        ttlHours: inviteTtlHours,
        isTenantAdmin: values.isTenantAdmin,
        roleIds,
        departmentId: values.departmentId,
        positionIds: values.positionIds,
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

  const confirmRevoke = (row: Invite) => {
    const who = row.email || t('system.members.openInvite');
    Modal.confirm({
      title: t('system.members.revokeConfirmTitle', { email: who }),
      okText: t('common.confirm'),
      okButtonProps: { danger: true },
      cancelText: t('common.cancel'),
      onOk: async () => {
        await revokeInvite(row.id);
        void message.success(t('system.members.revoked'));
        await load();
      },
    });
  };

  return (
    <Page>
      <Card className="table-card fit-list">
        <Tabs
          activeKey={tab}
          items={[
            { key: 'members', label: `${t('system.members.membersTab')} (${members.length})` },
            { key: 'invites', label: `${t('system.members.invitesTab')} (${invites.length})` },
          ]}
          onChange={setTab}
        />
        {tab === 'members' ? (
          <ListPagePanel
            title={t('system.members.membersTitle')}
            toolbar={{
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
                  <Select
                    allowClear
                    options={[
                      { label: t('common.enabled'), value: 1 },
                      { label: t('common.disabled'), value: 0 },
                    ]}
                    placeholder={t('common.status')}
                    style={{ width: 120 }}
                    value={draft.status}
                    onChange={(value) => setDraft((prev) => ({ ...prev, status: value }))}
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
                { title: t('system.members.account'), dataIndex: 'username', width: 150 },
                {
                  title: t('system.members.name'),
                  dataIndex: 'displayName',
                  width: 150,
                  render: (value: string) => value || null,
                },
                {
                  title: t('system.members.mobile'),
                  dataIndex: 'mobile',
                  width: 140,
                  render: (value: string) => value || null,
                },
                { title: t('system.members.email'), dataIndex: 'email', width: 220 },
                {
                  title: t('system.members.roles'),
                  key: 'roles',
                  width: 220,
                  render: (_: unknown, row: Member) => {
                    const names = row.roleNames?.length ? row.roleNames : row.roleCodes;
                    if (!names.length) return null;
                    return (
                      <Space size={4} wrap>
                        {names.map((name) => (
                          <Tag key={name}>{name}</Tag>
                        ))}
                      </Space>
                    );
                  },
                },
                {
                  title: t('system.members.department'),
                  dataIndex: 'deptName',
                  width: 150,
                  render: (value: string) => value || null,
                },
                {
                  title: t('system.members.post'),
                  key: 'post',
                  width: 180,
                  render: (_: unknown, row: Member) => {
                    const names = row.postNames ?? [];
                    if (!names.length) return null;
                    return (
                      <Space size={4} wrap>
                        {names.map((name) => (
                          <Tag key={name}>{name}</Tag>
                        ))}
                      </Space>
                    );
                  },
                },
                {
                  title: t('common.status'),
                  dataIndex: 'status',
                  width: 100,
                  render: (value: number, row: Member) => (
                    <Switch
                      checked={value === 1}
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
                  render: (value: string) => formatDateTime(value),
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
                          icon: <Trash2 size={16} />,
                          label: t('system.members.remove'),
                          danger: true,
                          disabled: row.userId === currentUserId,
                          onClick: () => confirmRemove(row),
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
        ) : (
          <ListPagePanel
            title={t('system.members.invitesTitle')}
            toolbar={{
              actions: (
                <Tooltip title={t('system.members.invite')}>
                  <Button
                    aria-label={t('system.members.invite')}
                    icon={<UserPlus size={16} />}
                    type="primary"
                    onClick={() => setInviteOpen(true)}
                  />
                </Tooltip>
              ),
            }}
          >
            <TablePanel
              bordered
              className="list-page-table"
              columns={normalizeListColumns<Invite>([
                {
                  title: t('system.members.email'),
                  dataIndex: 'email',
                  width: 220,
                  render: (value: string) => value || null,
                },
                {
                  title: t('system.members.roles'),
                  key: 'roles',
                  width: 220,
                  render: (_: unknown, row: Invite) => {
                    const names = (row.roleIds ?? [])
                      .map((id) => roleNameById.get(Number(id)))
                      .filter((name): name is string => !!name);
                    if (!names.length) return null;
                    return (
                      <Space size={4} wrap>
                        {names.map((name) => (
                          <Tag key={name}>{name}</Tag>
                        ))}
                      </Space>
                    );
                  },
                },
                {
                  title: t('system.members.department'),
                  key: 'department',
                  width: 150,
                  render: (_: unknown, row: Invite) => {
                    if (!row.departmentId) return null;
                    return deptNameById.get(Number(row.departmentId)) || null;
                  },
                },
                {
                  title: t('system.members.post'),
                  key: 'post',
                  width: 180,
                  render: (_: unknown, row: Invite) => {
                    const names = (row.positionIds ?? [])
                      .map((id) => positionNameById.get(Number(id)))
                      .filter((name): name is string => !!name);
                    if (!names.length) return null;
                    return (
                      <Space size={4} wrap>
                        {names.map((name) => (
                          <Tag key={name}>{name}</Tag>
                        ))}
                      </Space>
                    );
                  },
                },
                {
                  title: t('system.members.expiresAt'),
                  dataIndex: 'expiresAt',
                  width: 180,
                  render: (value: string) => (value ? formatDateTime(value) : null),
                },
                {
                  title: t('system.members.acceptedAt'),
                  dataIndex: 'acceptedAt',
                  width: 180,
                  render: (value?: string | null) => (value ? formatDateTime(value) : null),
                },
                {
                  title: t('common.createdAt'),
                  dataIndex: 'createdAt',
                  width: 180,
                  render: (value: string) => (value ? formatDateTime(value) : null),
                },
                {
                  title: t('common.actions'),
                  key: 'actions',
                  width: actionColumnWidth(1),
                  render: (_: unknown, row: Invite) => (
                    <TableActionGroup
                      actions={[
                        {
                          icon: <Trash2 size={16} />,
                          label: t('system.members.revoke'),
                          danger: true,
                          disabled: row.status !== 'pending',
                          onClick: () => confirmRevoke(row),
                        },
                      ]}
                    />
                  ),
                },
              ])}
              dataSource={invites}
              loading={loading}
              pagination={false}
              rowKey="id"
              scroll={{ x: 'max-content' }}
              sticky
            />
          </ListPagePanel>
        )}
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
            labelAlign="left"
            labelCol={{ flex: '0 0 112px' }}
            layout="horizontal"
            preserve={false}
            wrapperCol={{ flex: '1 1 auto' }}
          >
            <Form.Item label={t('system.members.email')}>
              <Input value={editing.email || undefined} disabled placeholder="-" />
            </Form.Item>
            <Form.Item
              label={t('system.members.tenantAdmin')}
              name="isTenantAdmin"
              tooltip={formFieldTooltip(t('system.members.tenantAdminHint'))}
              valuePropName="checked"
            >
              <Switch
                disabled={editing.userId === currentUserId}
                onChange={(enabled) => {
                  editForm.setFieldsValue({
                    isTenantAdmin: enabled,
                    roleIds: pinAdminRole(editForm.getFieldValue('roleIds'), enabled),
                  });
                }}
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
                        // Keep the built-in admin role pinned while the switch is on.
                        disabled: adminOn && typeof adminRoleId === 'number' && opt.value === adminRoleId,
                      }))}
                      placeholder={t('common.selectPlaceholder', { label: t('system.members.roles') })}
                      maxTagCount="responsive"
                      onChange={(next: number[]) => {
                        editForm.setFieldsValue({ roleIds: pinAdminRole(next, adminOn) });
                      }}
                    />
                  </ValidatedFormItem>
                );
              }}
            </Form.Item>
            <ValidatedFormItem label={t('system.members.department')} name="departmentId">
              <Select
                allowClear
                options={deptOptions}
                placeholder={t('common.selectPlaceholder', { label: t('system.members.department') })}
              />
            </ValidatedFormItem>
            <ValidatedFormItem label={t('system.members.post')} name="positionIds">
              <Select
                allowClear
                mode="multiple"
                options={positionOptions}
                placeholder={t('common.selectPlaceholder', { label: t('system.members.post') })}
                maxTagCount="responsive"
              />
            </ValidatedFormItem>
            <Form.Item label={t('common.status')} name="enabled" valuePropName="checked">
              <Switch
                checkedChildren={t('common.enabled')}
                disabled={editing.userId === currentUserId}
                unCheckedChildren={t('common.disabled')}
              />
            </Form.Item>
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
          labelAlign="left"
          labelCol={{ flex: '0 0 112px' }}
          layout="horizontal"
          preserve={false}
          wrapperCol={{ flex: '1 1 auto' }}
        >
          <ValidatedFormItem
            label={t('system.members.email')}
            name="email"
            tooltip={formFieldTooltip(t('system.members.emailHint'))}
            rules={[
              { required: true, message: t('system.members.emailRequired') },
              { type: 'email', message: t('validation.email') },
            ]}
          >
            <Input maxLength={255} placeholder={t('system.members.emailPlaceholder')} />
          </ValidatedFormItem>
          <ValidatedFormItem
            label={t('system.members.ttlHours')}
            name="ttlHours"
            tooltip={formFieldTooltip(t('system.members.ttlHint'))}
          >
            <InputNumber
              addonAfter={t('system.members.ttlUnit')}
              className="full-width"
              disabled
              precision={0}
            />
          </ValidatedFormItem>
          <Form.Item
            label={t('system.members.tenantAdmin')}
            name="isTenantAdmin"
            tooltip={formFieldTooltip(t('system.members.tenantAdminHint'))}
            valuePropName="checked"
          >
            <Switch
              onChange={(enabled) => {
                inviteForm.setFieldsValue({
                  isTenantAdmin: enabled,
                  roleIds: pinAdminRole(inviteForm.getFieldValue('roleIds'), enabled),
                });
              }}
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
                        adminOn && typeof adminRoleId === 'number' && opt.value === adminRoleId,
                    }))}
                    placeholder={t('common.selectPlaceholder', { label: t('system.members.roles') })}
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
            <Select
              allowClear
              options={deptOptions}
              placeholder={t('common.selectPlaceholder', { label: t('system.members.department') })}
            />
          </ValidatedFormItem>
          <ValidatedFormItem label={t('system.members.post')} name="positionIds">
            <Select
              allowClear
              mode="multiple"
              options={positionOptions}
              placeholder={t('common.selectPlaceholder', { label: t('system.members.post') })}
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
    </Page>
  );
}
