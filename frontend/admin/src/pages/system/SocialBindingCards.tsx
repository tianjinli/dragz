import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Button, Popconfirm, Tooltip, message } from "antd";
import { Link2, Unlink } from "lucide-react";
import {
  unbindUserSocialBindingApi,
  type ResourceRecord,
  type UserSocialBinding,
} from "@/api/system";
import i18n from "@/i18n";
import { PROVIDER_TYPE_LABEL_KEYS } from "@/utils/provider-label";
import { formatDateTime } from "@/utils/format-time";
import { SocialProviderIcon } from "../profile/SocialProviderIcon";
import "./users.css";

// Social provider labels name the vendor (GitHub / 企业微信 …); the
// admin-chosen custom name only appears as a hover tip.
export function socialProviderLabel(type: string, providerName: string): string {
  const key = PROVIDER_TYPE_LABEL_KEYS[type];
  if (key) return i18n.t(key);
  return type || providerName || "—";
}

// The external account shown for a binding: username first, then email, then
// the raw provider user id.
export function socialAccountLabel(binding: UserSocialBinding): string {
  const name = String(binding.externalUsername ?? "").trim();
  const email = String(binding.externalEmail ?? "").trim();
  const externalId = String(binding.externalUserId ?? "").trim();
  return name || email || externalId || "—";
}

// Hover / detail handle: the provider username prefixed with `@`. When the
// provider exposes no username, fall back to the plain account label so an
// email or numeric id is not decorated as a handle.
export function socialAccountHandle(binding: UserSocialBinding): string {
  const name = String(binding.externalUsername ?? "").trim();
  return name ? `@${name}` : socialAccountLabel(binding);
}

function fact(value: unknown): string {
  return String(value ?? "").trim() || "—";
}

function timeFact(value: unknown): string {
  const raw = String(value ?? "").trim();
  return raw ? formatDateTime(raw) : "—";
}

/**
 * Card list of one user's social bindings. The detail drawer shows all
 * identity facts read-only; the edit drawer adds an unbind action per card.
 * Built on each render so each confirm action closes over the latest
 * bindings/user (several bindings can be removed one after another).
 */
export function SocialBindingCards({
  bindings,
  handleStyle = "plain",
  user,
  canUnbind = false,
  onUnbound,
}: {
  bindings: UserSocialBinding[];
  /** Detail drawer prefixes the username with `@`; edit drawer keeps it plain. */
  handleStyle?: "@" | "plain";
  user?: ResourceRecord;
  canUnbind?: boolean;
  onUnbound?: () => Promise<void>;
}) {
  const { t } = useTranslation();
  const [unbindingId, setUnbindingId] = useState<number | null>(null);
  const unbind = async (binding: UserSocialBinding) => {
    if (!user) return;
    setUnbindingId(binding.id);
    try {
      await unbindUserSocialBindingApi(Number(user.id), binding.id);
      void message.success(t("system.users.socialUnbound"));
      await onUnbound?.();
    } finally {
      setUnbindingId(null);
    }
  };

  return (
    <div className="social-binding-section">
      <div className="social-binding-section-head">
        <span className="social-binding-section-title">
          {t("system.users.socialBindings")}
        </span>
        <span className="social-binding-section-count">{bindings.length}</span>
      </div>
      {bindings.length === 0 ? (
        <div className="social-binding-empty">
          <Link2 size={20} strokeWidth={1.6} />
          <span>{t("system.users.socialBindingsEmpty")}</span>
        </div>
      ) : (
        <ul className="social-binding-list">
          {bindings.map((binding) => {
            const label = socialProviderLabel(
              binding.providerType,
              binding.providerName,
            );
            const customName = String(binding.providerName ?? "").trim();
            const account =
              handleStyle === "@"
                ? socialAccountHandle(binding)
                : socialAccountLabel(binding);
            const email = fact(binding.externalEmail);
            const externalId = fact(binding.externalUserId);
            const tip = [
              email !== "—" ? email : "",
              externalId !== "—" && externalId !== account ? externalId : "",
            ]
              .filter(Boolean)
              .join(" · ");

            return (
              <li className="social-binding-card" key={binding.id}>
                <div className="social-binding-card-head">
                  <SocialProviderIcon
                    className="social-binding-icon"
                    providerType={binding.providerType}
                  />
                  <div className="social-binding-card-main">
                    <div className="social-binding-card-title">
                      {customName && customName !== label ? (
                        <Tooltip title={customName}>
                          <span className="social-binding-provider">
                            {label}
                          </span>
                        </Tooltip>
                      ) : (
                        <span className="social-binding-provider">
                          {label}
                        </span>
                      )}
                      <span className="social-binding-status">
                        {t("system.users.socialBoundYes")}
                      </span>
                    </div>
                    <div
                      className="social-binding-account"
                      title={tip || undefined}
                    >
                      {account}
                    </div>
                  </div>
                  {canUnbind && user && (
                    <Popconfirm
                      cancelText={t("common.cancel")}
                      description={t(
                        "system.users.socialUnbindConfirmDetail",
                      )}
                      okButtonProps={{ danger: true }}
                      okText={t("system.users.socialUnbind")}
                      placement="topRight"
                      title={t("system.users.socialUnbindConfirm", {
                        account: String(user.username ?? ""),
                        external: socialAccountLabel(binding),
                      })}
                      onConfirm={() => void unbind(binding)}
                    >
                      <Button
                        className="social-binding-card-action"
                        danger
                        icon={<Unlink size={14} />}
                        loading={unbindingId === binding.id}
                        size="small"
                        type="text"
                      >
                        {t("system.users.socialUnbind")}
                      </Button>
                    </Popconfirm>
                  )}
                </div>
                <dl className="social-binding-facts">
                  <div className="social-binding-fact">
                    <dt>{t("system.users.socialEmail")}</dt>
                    <dd title={email !== "—" ? email : undefined}>{email}</dd>
                  </div>
                  <div className="social-binding-fact">
                    <dt>{t("system.users.socialExternalId")}</dt>
                    <dd title={externalId !== "—" ? externalId : undefined}>
                      {externalId}
                    </dd>
                  </div>
                  <div className="social-binding-fact">
                    <dt>{t("system.users.socialBoundAt")}</dt>
                    <dd>{timeFact(binding.boundAt)}</dd>
                  </div>
                  <div className="social-binding-fact">
                    <dt>{t("system.users.socialLastLoginAt")}</dt>
                    <dd>{timeFact(binding.lastLoginAt)}</dd>
                  </div>
                </dl>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
