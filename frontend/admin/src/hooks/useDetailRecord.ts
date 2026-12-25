import { useCallback, useRef, useState } from "react";

/**
 * Read-only detail drawer state shared by account consoles (users / member
 * accounts). Opens immediately with the list-row snapshot, then swaps in the
 * full record when the detail request lands; stale responses are ignored and
 * a failed request keeps the snapshot visible.
 */
export function useDetailRecord<T extends { id: number }>(
  fetchDetail: (id: number) => Promise<T>,
) {
  const [detail, setDetail] = useState<T | null>(null);
  const [loading, setLoading] = useState(false);
  const requestRef = useRef(0);

  const open = useCallback(
    async (snapshot: Partial<T> & { id: number }) => {
      const requestId = ++requestRef.current;
      setDetail(snapshot as T);
      setLoading(true);
      try {
        const full = await fetchDetail(Number(snapshot.id));
        if (requestId === requestRef.current) {
          setDetail(full ?? (snapshot as T));
        }
      } catch {
        if (requestId === requestRef.current) setDetail(snapshot as T);
      } finally {
        if (requestId === requestRef.current) setLoading(false);
      }
    },
    [fetchDetail],
  );

  const close = useCallback(() => {
    requestRef.current += 1;
    setDetail(null);
    setLoading(false);
  }, []);

  return { detail, loading, open, close };
}
