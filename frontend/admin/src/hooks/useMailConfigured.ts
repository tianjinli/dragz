import { useEffect, useState } from 'react';
import { getMailStatusApi } from '@/api/system';

/**
 * Whether outbound mail has a usable default SMTP account. Starts optimistic
 * (true) so controls never flicker disabled while the probe loads; the backend
 * still refuses mail-only actions when nothing is configured.
 *
 * Pass `enabled=false` to defer the probe until the control that needs it
 * opens (e.g. an invite or email-change modal), so a config saved in another
 * tab is picked up without reloading the page.
 */
export function useMailConfigured(enabled = true) {
  const [configured, setConfigured] = useState(true);
  useEffect(() => {
    if (!enabled) return undefined;
    let cancelled = false;
    Promise.resolve()
      .then(() => getMailStatusApi())
      .then((status) => {
        if (!cancelled && typeof status?.configured === 'boolean') {
          setConfigured(status.configured);
        }
      })
      .catch(() => {
        /* keep the optimistic default; the server remains the source of truth */
      });
    return () => {
      cancelled = true;
    };
  }, [enabled]);
  return configured;
}
