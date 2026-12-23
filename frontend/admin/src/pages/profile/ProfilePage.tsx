import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Avatar, message } from 'antd';
import {
  AtSign,
  Briefcase,
  Building2,
  CalendarClock,
  CalendarPlus,
  Camera,
  Link2,
  ShieldCheck,
  UserRound,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { listSocialProvidersApi, uploadAvatarApi, type SocialProvider } from '@/api/auth';
import { AvatarCropModal } from '@/components/AvatarCropModal';
import { EntityTags } from '@/components/EntityTags';
import { avatarInitial } from '@/components/UserAvatar';
import { Page } from '@/components/Page';
import { TableEllipsisTip } from '@/components/TableEllipsisTip';
import { useAccessStore } from '@/stores/access';
import { useAuthStore } from '@/stores/auth';
import { formatDateTime } from '@/utils/format-time';
import { BasicSettings } from './BasicSettings';
import { ConnectionsSettings } from './ConnectionsSettings';
import { PasswordSettings } from './PasswordSettings';
import './profile.css';

type SectionKey = 'basic' | 'connections' | 'password';

const SECTIONS: Array<{ icon: typeof UserRound; key: SectionKey; labelKey: string }> = [
  { icon: UserRound, key: 'basic', labelKey: 'pages.profile.basicTab' },
  { icon: ShieldCheck, key: 'password', labelKey: 'pages.profile.passwordTab' },
  { icon: Link2, key: 'connections', labelKey: 'pages.profile.connectionsTab' },
];

/**
 * 个人中心.
 *
 * A centered identity block (avatar + name) above the read-only account facts
 * and the section nav on the left, one settings panel on the right. Only the
 * panel is remounted when switching, so the shell layout, tabs and navigation
 * are untouched. Switching sections never prompts: an unsaved edit is simply
 * dropped, the same way the panel's own save button reports its state.
 */
export function ProfilePage() {
  const { t } = useTranslation();
  const user = useAccessStore((state) => state.userInfo);
  const avatarText = avatarInitial(user?.nickname || user?.username);
  const loadAccess = useAuthStore((state) => state.loadAccess);
  const [section, setSection] = useState<SectionKey>('basic');
  const [socialProviders, setSocialProviders] = useState<SocialProvider[] | null>(null);
  const [_dirty, setDirty] = useState(false);
  const [cropFile, setCropFile] = useState<File | null>(null);
  const [uploading, setUploading] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);

  // 社交绑定 only exists when at least one social config is present; an
  // unconfigured install (or a failed probe) hides the nav entry entirely.
  useEffect(() => {
    let cancelled = false;
    listSocialProvidersApi()
      .then((items) => {
        if (!cancelled) setSocialProviders(items);
      })
      .catch(() => {
        if (!cancelled) setSocialProviders([]);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const hasConnections = (socialProviders?.length ?? 0) > 0;
  const sections = SECTIONS.filter(({ key }) => key !== 'connections' || hasConnections);
  const activeSection: SectionKey =
    section === 'connections' && !hasConnections ? 'basic' : section;

  const switchSection = (next: SectionKey) => {
    if (next === activeSection) return;
    setDirty(false);
    setSection(next);
  };

  const pickAvatar = (event: React.ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    event.target.value = '';
    if (file) setCropFile(file);
  };

  const saveAvatar = async (blob: Blob) => {
    setUploading(true);
    try {
      await uploadAvatarApi(new File([blob], 'avatar.jpg', { type: 'image/jpeg' }));
      await loadAccess();
      setCropFile(null);
      void message.success(t('pages.profile.profileUpdated'));
    } finally {
      setUploading(false);
    }
  };

  // Positions arrive with their enabled flag so a disabled one is marked, not
  // dropped: disabling a position does not take it off the members who hold it.
  const positionRefs = user?.positions?.length
    ? user.positions
    : (user?.positionNames ?? []).map((name) => ({ name }));

  const facts: Array<{
    icon: typeof UserRound;
    label: string;
    /** Rendered instead of `value` when the fact is not plain text. */
    node?: ReactNode;
    value?: string;
  }> = [
    { icon: AtSign, label: t('pages.profile.account'), value: user?.username || '—' },
    { icon: Building2, label: t('pages.profile.department'), value: user?.departmentName || '—' },
    // Positions and roles render as the same filled tags the member list uses,
    // so one entity never looks like plain text on one page and a tag on another.
    {
      icon: Briefcase,
      label: t('pages.profile.position'),
      node: <EntityTags align="end" items={positionRefs} />,
    },
    {
      icon: ShieldCheck,
      label: t('pages.profile.role'),
      node: (
        <EntityTags
          align="end"
          items={(user?.roleNames ?? []).map((name) => ({ name }))}
        />
      ),
    },
    { icon: CalendarPlus, label: t('pages.profile.registered'), value: formatDateTime(user?.createdAt) },
    { icon: CalendarClock, label: t('pages.profile.updatedAt'), value: formatDateTime(user?.updatedAt) },
  ];

  const panel = (() => {
    if (!user) return null;
    if (activeSection === 'password') return <PasswordSettings user={user} />;
    if (activeSection === 'connections') {
      return <ConnectionsSettings providers={socialProviders ?? []} />;
    }
    return <BasicSettings onDirty={setDirty} user={user} />;
  })();

  return (
    <Page>
      <div className="settings-page">
        <aside className="settings-rail">
          <div className="settings-identity">
            <button
              aria-label={t('pages.profile.changeAvatar')}
              className="settings-avatar-button"
              disabled={uploading}
              onClick={() => fileInputRef.current?.click()}
              type="button"
            >
              <Avatar
                icon={avatarText ? <span className="user-avatar-initial" style={{ fontSize: 32 }}>{avatarText}</span> : <UserRound />}
                size={76}
                src={user?.avatar || undefined}
              />
              <span aria-hidden="true" className="settings-avatar-overlay">
                <Camera size={18} strokeWidth={1.75} />
              </span>
            </button>
            <input accept="image/*" hidden onChange={pickAvatar} ref={fileInputRef} type="file" />
            <div className="settings-identity-name">{user?.nickname || user?.username}</div>
          </div>

          <hr className="settings-rail-sep" />

          <dl className="settings-facts">
            {facts.map(({ icon: Icon, label, node, value }) => (
              <div className="settings-fact" key={label}>
                <dt>
                  <span aria-hidden="true" className="settings-fact-icon">
                    <Icon size={14} strokeWidth={1.75} />
                  </span>
                  {label}
                </dt>
                <dd>
                  {node ?? (
                    <TableEllipsisTip title={value ?? ''}>
                      {value}
                    </TableEllipsisTip>
                  )}
                </dd>
              </div>
            ))}
          </dl>

          <hr className="settings-rail-sep" />

          <nav aria-label={t('pages.profile.title')} className="settings-nav">
            {sections.map(({ icon: Icon, key, labelKey }) => (
              <button
                aria-current={activeSection === key ? 'page' : undefined}
                className={`settings-nav-item${activeSection === key ? ' is-active' : ''}`}
                key={key}
                onClick={() => switchSection(key)}
                type="button"
              >
                <span aria-hidden="true" className="settings-nav-icon">
                  <Icon size={16} strokeWidth={1.75} />
                </span>
                {t(labelKey)}
              </button>
            ))}
          </nav>
        </aside>

        <div className="settings-panel">{panel}</div>
      </div>

      <AvatarCropModal
        file={cropFile}
        onCancel={() => setCropFile(null)}
        onSave={saveAvatar}
        open={Boolean(cropFile)}
      />
    </Page>
  );
}
