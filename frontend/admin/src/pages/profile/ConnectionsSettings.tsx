import { useCallback, useEffect, useState } from 'react';
import { Button, Modal, Tooltip, message } from 'antd';
import { Link2, Unlink } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  listMyIdentitiesApi,
  startOAuthApi,
  unbindIdentityApi,
  type OAuthIdentity,
  type SocialProvider,
} from '@/api/auth';
import { formatDateTime } from '@/utils/format-time';
import { PROVIDER_TYPE_LABEL_KEYS } from '@/utils/provider-label';
import { SettingsSection } from './SettingsSection';
import { SocialProviderIcon } from './SocialProviderIcon';

/**
 * 社交绑定 — bindings between this account and social sign-in providers.
 *
 * Every configured provider is listed, bound or not; the personal center only
 * mounts this panel when at least one provider is configured. Binding bounces
 * through the provider's own consent screen and lands back on this page;
 * unbinding is refused by the backend when it would remove the last sign-in
 * method (accounts without a usable password cannot drop their last binding).
 * A disabled provider stays visible but its bind action is turned off.
 */
export function ConnectionsSettings({ providers }: { providers: SocialProvider[] }) {
  const { t } = useTranslation();
  const [identities, setIdentities] = useState<OAuthIdentity[]>([]);
  const [loading, setLoading] = useState(true);
  const [startingId, setStartingId] = useState<number>();
  const [pendingUnbind, setPendingUnbind] = useState<OAuthIdentity | null>(null);
  const [unbinding, setUnbinding] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setIdentities(await listMyIdentitiesApi());
    } catch {
      // Request-layer toasts already; keep the panel renderable.
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  // Rows are titled by the vendor (GitHub / 企业微信 …), not the admin-chosen
  // display name: the vendor is what a user recognises in their account.
  const typeLabel = (providerType: string) => {
    const key = PROVIDER_TYPE_LABEL_KEYS[providerType];
    return key ? t(key) : providerType;
  };

  const bind = async (provider: SocialProvider) => {
    setStartingId(provider.id);
    try {
      // Land back on the OAuth callback page carrying from=profile, so a
      // successful bind (or a binding that already exists) returns here.
      const result = await startOAuthApi(provider.id, '/auth/oauth-callback?from=profile');
      window.location.assign(result.authorizationUrl);
    } finally {
      setStartingId(undefined);
    }
  };

  const unbind = async () => {
    if (!pendingUnbind) return;
    setUnbinding(true);
    try {
      const target = pendingUnbind;
      setPendingUnbind(null);
      await unbindIdentityApi(target.id);
      void message.success(
        t('pages.profile.connectionsUnbound', { name: typeLabel(target.providerType) }),
      );
      await load();
    } finally {
      setUnbinding(false);
    }
  };

  const identityByProvider = new Map(identities.map((item) => [item.providerId, item]));

  return (
    <SettingsSection
      description={t('pages.profile.connectionsDesc')}
      title={t('pages.profile.connectionsTab')}
    >
      <ul className="settings-connections" data-testid="profile-connections">
        {providers.map((provider) => {
          const identity = identityByProvider.get(provider.id);
          const bindDisabled = !provider.enabled || startingId !== undefined || loading;
          const disabledHint = t('pages.profile.connectionsDisabled');
          return (
            <li className="settings-connection-row" key={provider.id}>
              <div className="settings-connection-head">
                <SocialProviderIcon providerType={provider.providerType} />
                <div className="settings-connection-main">
                  <div className="settings-connection-title">
                    <Tooltip title={provider.name}>
                      <span className="settings-connection-name">{typeLabel(provider.providerType)}</span>
                    </Tooltip>
                    {identity ? (
                      <span className="settings-connection-status">{t('pages.profile.connectionsBound')}</span>
                    ) : (
                      <span className="settings-connection-status settings-connection-status-idle">
                        {t('pages.profile.notBound')}
                      </span>
                    )}
                  </div>
                  <div className="settings-connection-meta">
                    {identity ? (
                      <>
                        @{identity.externalUsername || identity.externalEmail || '—'}
                        <span className="settings-connection-meta-dot">·</span>
                        {t('pages.profile.connectionsBoundAt', { time: formatDateTime(identity.boundAt) })}
                      </>
                    ) : !provider.enabled ? disabledHint : t('pages.profile.connectionsBindHint', { name: typeLabel(provider.providerType) })}
                  </div>
                </div>
                {identity ? (
                  <Tooltip title={t('pages.profile.connectionsUnbind')}>
                    <Button
                      aria-label={t('pages.profile.connectionsUnbind')}
                      className="settings-connection-action"
                      danger
                      disabled={unbinding}
                      icon={<Unlink size={15} strokeWidth={1.75} />}
                      onClick={() => setPendingUnbind(identity)}
                      size="small"
                      type="text"
                    />
                  </Tooltip>
                ) : (
                  <Tooltip title={provider.enabled ? t('pages.profile.connectionsBind') : disabledHint}>
                    <Button
                      aria-label={t('pages.profile.connectionsBind')}
                      className="settings-connection-action"
                      disabled={bindDisabled}
                      icon={<Link2 size={15} strokeWidth={1.75} />}
                      loading={startingId === provider.id}
                      onClick={() => void bind(provider)}
                      size="small"
                      type="text"
                    />
                  </Tooltip>
                )}
              </div>
            </li>
          );
        })}
      </ul>

      <Modal
        cancelText={t('common.cancel')}
        confirmLoading={unbinding}
        okButtonProps={{ danger: true }}
        okText={t('pages.profile.connectionsUnbind')}
        onOk={() => void unbind()}
        open={pendingUnbind !== null}
        onCancel={() => setPendingUnbind(null)}
        title={t('pages.profile.connectionsUnbindTitle', {
          name: pendingUnbind ? typeLabel(pendingUnbind.providerType) : '',
        })}
      >
        <p>{t('pages.profile.connectionsUnbindTip')}</p>
      </Modal>
    </SettingsSection>
  );
}
