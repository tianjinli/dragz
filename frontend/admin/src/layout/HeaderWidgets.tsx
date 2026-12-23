import { Button, Dropdown, Space, Tooltip, message } from 'antd';
import type { MenuProps } from 'antd';
import {
  Bell,
  Building2,
  Check,
  ChevronDown,
  Clock,
  Languages,
  LockKeyhole,
  LogOut,
  Maximize2,
  Moon,
  RefreshCw,
  Search,
  Settings,
  Sun,
  UserRound,
} from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { TableEllipsisTip } from '@/components/TableEllipsisTip';
import { ThemeModeButton } from '@/components/ThemeModeButton';
import { TippedDropdown } from '@/components/TippedPopover';
import { UserAvatar } from '@/components/UserAvatar';
import { LOCALE_CODES } from '@/constants/locales';
import { headerWidgetFor, widgetActionFor, widgetAvailable } from '@/plugins/registry';
import { useAccessStore } from '@/stores/access';
import { useAuthStore } from '@/stores/auth';
import { useLocaleStore } from '@/stores/locale';
import { usePluginsStore } from '@/stores/plugins';
import { effectiveDark, TIMEZONE_OPTIONS, usePreferencesStore } from '@/stores/preferences';
import { useTabsStore } from '@/stores/tabs';
import { confirmLogout } from '@/utils/confirm-logout';
import { applyPreferencesThemeNow, runThemeViewTransition } from '@/utils/theme-transition';
import type { LocaleCode, Preferences, WidgetKey, WidgetPosition } from '@/types';

const widgetMeta: Array<{ key: WidgetKey; labelKey: string }> = [
  { key: 'globalSearch', labelKey: 'shell.globalSearch' },
  { key: 'preferences', labelKey: 'preferences' },
  { key: 'themeToggle', labelKey: 'shell.themeToggle' },
  { key: 'languageToggle', labelKey: 'shell.languageToggle' },
  { key: 'timezone', labelKey: 'timezone.label' },
  { key: 'fullscreen', labelKey: 'common.fullscreen' },
  { key: 'refresh', labelKey: 'refresh' },
  { key: 'notification', labelKey: 'shell.notificationCenter' },
  { key: 'lockScreenBtn', labelKey: 'lock' },
  { key: 'logoutBtn', labelKey: 'logout' },
];

function widgetEnabled(prefs: Preferences, key: WidgetKey) {
  switch (key) {
    case 'fullscreen':
      return prefs.widget.fullscreen;
    case 'globalSearch':
      return prefs.widget.globalSearch;
    case 'languageToggle':
      return prefs.widget.languageToggle;
    case 'lockScreenBtn':
      return prefs.widget.lockScreen;
    case 'logoutBtn':
      return true;
    case 'notification':
      return prefs.widget.notification && widgetAvailable('notification');
    case 'preferences':
      return prefs.app.enablePreferences;
    case 'refresh':
      return prefs.widget.refresh;
    case 'themeToggle':
      return prefs.widget.themeToggle;
    case 'timezone':
      return prefs.widget.timezone;
    default:
      return false;
  }
}

function widgetPositionOf(prefs: Preferences, key: WidgetKey): string {
  if (key === 'preferences') return prefs.app.preferencesButtonPosition;
  const map: Record<Exclude<WidgetKey, 'preferences'>, WidgetPosition> = {
    fullscreen: prefs.widget.fullscreenButtonPosition,
    globalSearch: prefs.widget.globalSearchButtonPosition,
    languageToggle: prefs.widget.languageToggleButtonPosition,
    lockScreenBtn: prefs.widget.lockScreenButtonPosition,
    logoutBtn: prefs.widget.logoutButtonPosition,
    notification: prefs.widget.notificationButtonPosition,
    refresh: prefs.widget.refreshButtonPosition,
    themeToggle: prefs.widget.themeToggleButtonPosition,
    timezone: prefs.widget.timezoneButtonPosition,
  };
  return map[key];
}

function fullWidgetOrder(prefs: Preferences): WidgetKey[] {
  const seen = new Set<WidgetKey>();
  const order: WidgetKey[] = [];
  for (const key of prefs.widget.order) {
    if (widgetMeta.some((meta) => meta.key === key) && !seen.has(key)) {
      seen.add(key);
      order.push(key);
    }
  }
  for (const meta of widgetMeta) {
    if (!seen.has(meta.key)) order.push(meta.key);
  }
  return order;
}

export function HeaderWidgets({
  onPreferences,
  onSearch,
}: {
  onPreferences: () => void;
  onSearch: () => void;
}) {
  const prefs = usePreferencesStore((state) => state.preferences);
  const update = usePreferencesStore((state) => state.update);
  // Re-render when plugin enablement changes so registry widgets (the notice
  // bell and its user-menu entry) appear/disappear without a page reload.
  usePluginsStore((state) => state.enabled);
  const locale = useLocaleStore((state) => state.locale);
  const setLocale = useLocaleStore((state) => state.setLocale);
  const user = useAccessStore((state) => state.userInfo);
  const logout = useAuthStore((state) => state.logout);
  const switchTenant = useAuthStore((state) => state.switchTenant);
  const [switchingTenant, setSwitchingTenant] = useState(false);
  const [accountOpen, setAccountOpen] = useState(false);
  const [tenantExpanded, setTenantExpanded] = useState(false);
  const navigate = useNavigate();
  const { t } = useTranslation();
  const dark = effectiveDark(prefs);

  const lock = () => window.dispatchEvent(new Event('admin:lock'));
  const doLogout = () => {
    confirmLogout(async () => {
      await logout();
      navigate('/auth/login', { replace: true });
    });
  };
  const refreshActive = () => {
    const store = useTabsStore.getState();
    store.refresh(store.activeKey);
  };
  const toggleFullscreen = () => {
    if (document.fullscreenElement) void document.exitFullscreen();
    else void document.documentElement.requestFullscreen();
  };

  const headerNode = (key: WidgetKey) => {
    switch (key) {
      case 'globalSearch':
        return (
          <Tooltip key={key} title={t('shell.globalSearchTip')}>
            <Button className="widget-globalSearch" icon={<Search />} type="text" onClick={onSearch} />
          </Tooltip>
        );
      case 'preferences':
        return (
          <Tooltip key={key} title={t('shell.preferences')}>
            <Button className="widget-preferences" icon={<Settings />} type="text" onClick={onPreferences} />
          </Tooltip>
        );
      case 'themeToggle':
        return (
          <Tooltip key={key} title={t('shell.themeToggle')}>
            <span className="header-theme-toggle">
              <ThemeModeButton className="widget-themeToggle" iconSize={18} />
            </span>
          </Tooltip>
        );
      case 'languageToggle':
        return (
          <TippedDropdown
            key={key}
            items={LOCALE_CODES.map((code) => ({ key: code, label: t(`locale.${code}`) }))}
            onSelect={({ key: value }) => setLocale(value as LocaleCode)}
            selectedKeys={[locale]}
            title={t('shell.languageToggle')}
          >
            <Button className="widget-languageToggle" icon={<Languages />} type="text" />
          </TippedDropdown>
        );
      case 'timezone':
        return (
          <TippedDropdown
            key={key}
            items={TIMEZONE_OPTIONS.map((item) => ({
              key: item.value,
              label: t(`timezone.${item.value}`),
            }))}
            onSelect={({ key: value }) => update({ app: { ...prefs.app, timezone: value } })}
            selectedKeys={[prefs.app.timezone]}
            title={t('timezone.setTimezone')}
          >
            <Button className="widget-timezone" icon={<Clock />} type="text" />
          </TippedDropdown>
        );
      case 'fullscreen':
        return (
          <Tooltip key={key} title={t('shell.fullscreenTip')}>
            <Button className="widget-fullscreen" icon={<Maximize2 />} type="text" onClick={toggleFullscreen} />
          </Tooltip>
        );
      case 'refresh':
        return (
          <Tooltip key={key} title={t('shell.reload')}>
            <Button className="widget-refresh" icon={<RefreshCw />} type="text" onClick={refreshActive} />
          </Tooltip>
        );
      case 'lockScreenBtn':
        return (
          <Tooltip key={key} title={t('lock')}>
            <Button className="widget-lockScreenBtn" icon={<LockKeyhole />} type="text" onClick={lock} />
          </Tooltip>
        );
      case 'logoutBtn':
        return (
          <Tooltip key={key} title={t('logout')}>
            <Button className="widget-logoutBtn" icon={<LogOut />} type="text" onClick={doLogout} />
          </Tooltip>
        );
      default:
        return null;
    }
  };

  const orderKeys = fullWidgetOrder(prefs);
  const headerItems = orderKeys.map((key) => {
    if (!widgetEnabled(prefs, key)) return null;
    // Plugin-contributed widgets (e.g. the notice bell) own their placement:
    // they read the same widget preference and return null for the inline slot
    // when the widget is configured for the user dropdown.
    const PluginWidget = headerWidgetFor(key);
    if (PluginWidget) return <PluginWidget key={key} />;
    const pos = widgetPositionOf(prefs, key);
    const resolved = key === 'preferences' && pos === 'auto' ? 'header' : pos;
    return resolved === 'header' ? headerNode(key) : null;
  });

  // The header avatar and label must use the person's name, falling back to
  // the login account only when no nickname is set.
  const nickname = user?.nickname || user?.username || '';
  const description = user?.email || '';
  const tenants = user?.tenants ?? [];
  const onSwitchTenant = (tenantId: number) => {
    if (!tenantId || tenantId === user?.tenantId) return;
    setSwitchingTenant(true);
    // Close every open tab before the token changes. Otherwise the previous
    // tenant's pages stay mounted while requests run under the new tenant and
    // surface "no permission" errors mid-switch.
    useTabsStore.getState().clearForTenantSwitch();
    void switchTenant(tenantId)
      .then(() => {
        navigate(useAccessStore.getState().userInfo?.homePath || '/analytics', { replace: true });
        // Same as invite accept: clear any mid-switch leftovers, then let the
        // layout rebuild the home/workbench tab (even if pathname is unchanged).
        useTabsStore.getState().reset();
      })
      .catch(() => {
        void message.error(t('shell.switchTenantFailed'));
      })
      .finally(() => setSwitchingTenant(false));
  };

  const dropdownItems: NonNullable<MenuProps['items']> = [];
  if (tenants.length > 1) {
    dropdownItems.push({
      key: 'switchTenant',
      className: 'tenant-switcher',
      disabled: switchingTenant,
      label: (
        <div className="tenant-switcher-inline">
          <button
            aria-expanded={tenantExpanded}
            className="tenant-switcher-toggle"
            onClick={(event) => {
              event.preventDefault();
              event.stopPropagation();
              setTenantExpanded((open) => !open);
            }}
            type="button"
          >
            <Building2 size={15} />
            <span>{t('shell.switchTenant')}</span>
            <ChevronDown className={`tenant-switcher-chevron${tenantExpanded ? ' is-open' : ''}`} size={14} />
          </button>
          {tenantExpanded ? (
            <div className="tenant-inline-list">
              {tenants.map((item) => {
                const active = item.id === user?.tenantId;
                const displayName = item.name || item.code;
                return (
                  <button
                    className={`tenant-inline-item${active ? ' is-current' : ''}`}
                    disabled={switchingTenant}
                    key={item.id}
                    onClick={(event) => {
                      event.stopPropagation();
                      if (active) return;
                      setAccountOpen(false);
                      setTenantExpanded(false);
                      onSwitchTenant(item.id);
                    }}
                    type="button"
                  >
                    <span className="tenant-inline-item-meta">
                      <TableEllipsisTip className="tenant-inline-item-name" title={displayName}>
                        {displayName}
                      </TableEllipsisTip>
                      {item.code && item.code !== displayName ? (
                        <TableEllipsisTip className="tenant-inline-item-code" title={item.code}>
                          {item.code}
                        </TableEllipsisTip>
                      ) : null}
                    </span>
                    {active ? <Check className="tenant-inline-item-check" size={14} /> : null}
                  </button>
                );
              })}
            </div>
          ) : null}
        </div>
      ),
    });
  }
  dropdownItems.push({
    key: 'profile',
    icon: <UserRound size={15} />,
    label: t('profile'),
    onClick: () => navigate('/profile'),
  });

  orderKeys.forEach((key) => {
    if (!widgetEnabled(prefs, key)) return;
    if (widgetPositionOf(prefs, key) !== 'user-dropdown') return;
    if (key === 'globalSearch') dropdownItems.push({ key, icon: <Search size={15} />, label: t('shell.globalSearch'), onClick: onSearch });
    if (key === 'preferences') dropdownItems.push({ key, icon: <Settings size={15} />, label: t('shell.preferences'), onClick: onPreferences });
    if (key === 'themeToggle') {
      dropdownItems.push({
        key,
        icon: dark ? <Sun size={15} /> : <Moon size={15} fill="currentColor" />,
        label: t('shell.themeToggle'),
        onClick: () => {
          const nextMode = dark ? ('light' as const) : ('dark' as const);
          const next = { ...prefs, theme: { ...prefs.theme, mode: nextMode } };
          runThemeViewTransition({ clientX: window.innerWidth - 48, clientY: 48 }, () => {
            applyPreferencesThemeNow(next);
            update({ theme: next.theme });
          });
        },
      });
    }
    if (key === 'languageToggle') {
      dropdownItems.push({
        key,
        icon: <Languages size={15} />,
        label: t('shell.languageToggle'),
        children: LOCALE_CODES.map((code) => ({
          key: code,
          label: t(`locale.${code}`),
          onClick: () => {
            setLocale(code);
          },
        })),
      });
    }
    if (key === 'timezone') {
      dropdownItems.push({
        key,
        icon: <Clock size={15} />,
        label: t(`timezone.${prefs.app.timezone}`, { defaultValue: prefs.app.timezone }),
      });
    }
    if (key === 'fullscreen') dropdownItems.push({ key, icon: <Maximize2 size={15} />, label: t('common.fullscreen'), onClick: toggleFullscreen });
    if (key === 'refresh') dropdownItems.push({ key, icon: <RefreshCw size={15} />, label: t('refresh'), onClick: refreshActive });
    if (key === 'notification') {
      // The panel itself belongs to a plugin (notice); when no plugin provides
      // the widget there is nothing to open, so the entry is skipped.
      const openInbox = widgetActionFor('notification');
      if (openInbox) dropdownItems.push({ key, icon: <Bell size={15} />, label: t('shell.notificationCenter'), onClick: openInbox });
    }
    if (key === 'lockScreenBtn') dropdownItems.push({ key, icon: <LockKeyhole size={15} />, label: t('lock'), onClick: lock });
    if (key === 'logoutBtn') {
      dropdownItems.push({ type: 'divider' });
      dropdownItems.push({ key, icon: <LogOut size={15} />, label: t('logout'), onClick: doLogout });
    }
  });

  return (
    <Space align="center" className="header-widgets-inner" size={2}>
      {headerItems}
      <Dropdown
        getPopupContainer={() => document.body}
        menu={{
          items: dropdownItems,
          onClick: ({ key }) => {
            // The inline toggle/tenant buttons stop propagation; keep the
            // dropdown open when the switchTenant row itself is activated.
            if (key === 'switchTenant') {
              setAccountOpen(true);
              return;
            }
            setAccountOpen(false);
          },
        }}
        onOpenChange={(next) => {
          setAccountOpen(next);
          if (!next) setTenantExpanded(false);
        }}
        open={accountOpen}
        placement="bottomRight"
        popupRender={(menu) => (
          <div className="user-dropdown">
            <div className="user-dropdown-profile">
              <UserAvatar key={user?.avatar || 'profile'} name={nickname} size={32} src={user?.avatar} />
              <div className="user-dropdown-meta">
                <div className="user-dropdown-name">
                  <TableEllipsisTip className="user-dropdown-name-text" title={nickname}>
                    {nickname}
                  </TableEllipsisTip>
                </div>
                {description ? (
                  <TableEllipsisTip className="user-dropdown-desc" title={description}>
                    {description}
                  </TableEllipsisTip>
                ) : null}
              </div>
            </div>
            {menu}
          </div>
        )}
        rootClassName="user-dropdown-overlay"
        trigger={['click']}
      >
        <button aria-label={nickname || t('shell.userMenu')} className="user-avatar-trigger" type="button">
          <UserAvatar key={user?.avatar || 'header'} name={nickname} size={32} src={user?.avatar} />
        </button>
      </Dropdown>
    </Space>
  );
}

export function shouldShowPreferencesFloat(prefs: Preferences) {
  if (!prefs.app.enablePreferences) return false;
  const pos = prefs.app.preferencesButtonPosition;
  if (pos === 'none') return false;
  if (pos === 'fixed') return true;
  const headerHidden = !prefs.header.enable || prefs.header.hidden;
  const sidebarHidden = !prefs.sidebar.enable || prefs.sidebar.hidden;
  return headerHidden || sidebarHidden;
}
