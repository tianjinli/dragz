import { useCallback, useEffect, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { Modal } from 'antd';
import { useTranslation } from 'react-i18next';
import { getMailStatusApi } from '@/api/system';
import { hasAccessByCodes } from '@/stores/access';
import { useMailConfigured } from './useMailConfigured';

/** Envelope-with-exclamation icon shown left of the mail guard title. */
function MailExclamationIcon() {
  return (
    <svg
      aria-hidden
      className="mail-guard-title-icon"
      fill="none"
      viewBox="0 0 24 24"
      xmlns="http://www.w3.org/2000/svg"
    >
      <path
        d="M3 5h14a1 1 0 0 1 1 1v6.5h-2V7.4l-6 4.2-6-4.2V17h9v2H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1Zm7 4.6 5.6-3.9H4.4L10 9.6Z"
        fill="currentColor"
      />
      <path
        d="M19.5 13.5c.55 0 1 .45 1 1v4a1 1 0 0 1-2 0v-4c0-.55.45-1 1-1Zm0 8.2a1.15 1.15 0 1 1 0-2.3 1.15 1.15 0 0 1 0 2.3Z"
        fill="currentColor"
      />
    </svg>
  );
}

/**
 * Capability to create a default SMTP account, i.e. to resolve the guide. */
export const MAIL_CONFIG_CREATE_CODE = 'system:config:mail:create';
/**
 * Deep link that lands on the mail-config tab. Must use the menu route path,
 * not the component path: CachedViews resolves a page via
 * findMenu(menus, pathname), which matches `menu.path` (here `/platform/config`),
 * never `menu.component` (`/system/config/index`). No `create` flag: the
 * operator decides how to make mail usable (create / set default / enable),
 * and any successful change re-probes and resumes once mail is configured.
 */
export const MAIL_CONFIG_URL = '/platform/config?tab=mail';
/** sessionStorage key carrying the action to resume after configuration. */
export const MAIL_GUARD_RESUME_KEY = 'mailGuard:resume';
/** Router state key stamped on the return navigation to trigger auto-resume. */
export const MAIL_GUARD_STATE_KEY = 'mailGuardResume';

export interface MailGuardResume {
  /** Path (with query) of the page that sent the operator to configure mail. */
  from: string;
  /** Stable id of the operation to reopen on return. */
  action: string;
}

function readResume(): MailGuardResume | null {
  try {
    const raw = sessionStorage.getItem(MAIL_GUARD_RESUME_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<MailGuardResume>;
    if (typeof parsed?.from !== 'string' || typeof parsed?.action !== 'string') return null;
    return { from: parsed.from, action: parsed.action };
  } catch {
    return null;
  }
}

function clearResume() {
  try {
    sessionStorage.removeItem(MAIL_GUARD_RESUME_KEY);
  } catch {
    /* sessionStorage may be unavailable; resume is best-effort */
  }
}

function saveResume(resume: MailGuardResume) {
  try {
    sessionStorage.setItem(MAIL_GUARD_RESUME_KEY, JSON.stringify(resume));
  } catch {
    /* ignore: navigation still works, only auto-resume is lost */
  }
}

export interface UseMailGuardOptions {
  /** Stable id used both for the reason copy and the resume handshake. */
  action: 'invite' | 'createTenant' | 'sendTest' | 'editEmail';
  /** Reopen the guarded operation after an account is saved and we return. */
  onResume?: () => void;
}

const REASON_KEYS: Record<UseMailGuardOptions['action'], string> = {
  invite: 'common.mailGuardReason.invite',
  createTenant: 'common.mailGuardReason.createTenant',
  sendTest: 'common.mailGuardReason.sendTest',
  editEmail: 'common.mailGuardReason.editEmail',
};

/**
 * Guards a mail-dependent action. When no default SMTP account is configured,
 * it opens a guide dialog instead of running the action:
 *
 * - operators with `system:config:mail:create` get a "go configure" CTA that
 *   deep-links to the mail-config tab with the create drawer open;
 * - everyone else gets the "contact admin" wording and no navigation.
 *
 * The source path and action id are written to sessionStorage so that, after a
 * config is saved, the config page navigates back and stamps `mailGuardResume`
 * into router state. This hook consumes that state once and calls `onResume`,
 * reopening the exact operation the operator left off.
 */
export function useMailGuard({ action, onResume }: UseMailGuardOptions) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const location = useLocation();
  const [guideOpen, setGuideOpen] = useState(false);
  const probeRef = useRef(0);

  // Re-probe when the guide opens so a config saved in another tab is seen.
  const mailConfigured = useMailConfigured(true, probeRef.current);
  const canConfigure = hasAccessByCodes([MAIL_CONFIG_CREATE_CODE]);

  const resumeRef = useRef(onResume);
  resumeRef.current = onResume;

  // Auto-resume once when the config page sends us back with our action id.
  // Depend on location.key: every navigation gets a fresh key, so a keep-alive
  // page that never unmounted still observes the return.
  useEffect(() => {
    const state = location.state as { [MAIL_GUARD_STATE_KEY]?: string } | null;
    if (state?.[MAIL_GUARD_STATE_KEY] !== action) return;
    clearResume();
    resumeRef.current?.();
    navigate(location.pathname + location.search, { replace: true, state: null });
  }, [action, location.key, location.pathname, location.search, location.state, navigate]);

  const request = useCallback(
    (run: () => void) => {
      void Promise.resolve(getMailStatusApi())
        .then((status) => {
          if (status?.configured === true) {
            run();
            return;
          }
          saveResume({ from: location.pathname + location.search, action });
          probeRef.current += 1;
          setGuideOpen(true);
        })
        .catch(() => {
          // Keep the optimistic default; the backend remains the source of truth.
          run();
        });
    },
    [action, location.pathname, location.search],
  );

  const closeGuide = useCallback(() => {
    clearResume();
    setGuideOpen(false);
  }, []);

  const goConfigure = useCallback(() => {
    setGuideOpen(false);
    navigate(MAIL_CONFIG_URL);
  }, [navigate]);

  const modal = (
    <Modal
      destroyOnHidden
      okText={canConfigure ? t('common.mailGuardGoConfigure') : t('common.confirm')}
      onCancel={closeGuide}
      onOk={canConfigure ? goConfigure : closeGuide}
      open={guideOpen}
      title={
        <span className="mail-guard-title">
          <MailExclamationIcon />
          <span>{t('common.mailGuardTitle')}</span>
        </span>
      }
    >
      <p>{t(REASON_KEYS[action])}</p>
      <p className="mail-guard-hint">{t('common.mailGuardHint')}</p>
    </Modal>
  );

  return { mailConfigured, request, modal };
}

/** Read the pending resume on the config page, without clearing it. */
export function takeMailGuardResume(): MailGuardResume | null {
  return readResume();
}
