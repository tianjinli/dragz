import { useEffect, useState } from 'react';
import { getSmsStatusApi } from '@/api/system';

/**
 * Whether outbound SMS has a usable default gateway. Starts optimistic (true)
 * so controls never flicker disabled while the probe loads; the backend still
 * refuses mobile-only actions when nothing is configured.
 *
 * Pass `enabled=false` to defer the probe until the control that needs it
 * opens, and `refreshKey` to re-probe when a config saved in another tab
 * should be picked up without reloading the page.
 */
export function useSmsConfigured(enabled = true, refreshKey = 0) {
  const [configured, setConfigured] = useState(true);
  useEffect(() => {
    if (!enabled) return undefined;
    let cancelled = false;
    Promise.resolve()
      .then(() => getSmsStatusApi())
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
  }, [enabled, refreshKey]);
  return configured;
}
