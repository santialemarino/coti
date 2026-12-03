'use client';

import { useEffect, useLayoutEffect, useRef } from 'react';

import { RFQ_HIDDEN_REFRESH_INTERVAL_SECONDS, RFQ_REFRESH_INTERVAL_SECONDS } from '@/lib/config';

export function useQueuePolling(
  refresh: () => Promise<void>,
  enabled: boolean,
  intervalSeconds = RFQ_REFRESH_INTERVAL_SECONDS,
) {
  const refreshRef = useRef(refresh);

  useLayoutEffect(() => {
    refreshRef.current = refresh;
  }, [refresh]);

  useEffect(() => {
    if (!enabled) return;
    let active = true;
    let pending = false;
    let timer: ReturnType<typeof setTimeout>;
    let lastRead = Date.now();

    async function poll() {
      if (!active || pending) return;
      clearTimeout(timer);
      pending = true;
      try {
        // Hidden, it still reads now and then, so the queue count in the tab's title stays true.
        const due =
          document.visibilityState === 'visible' ||
          Date.now() - lastRead >= RFQ_HIDDEN_REFRESH_INTERVAL_SECONDS * 1000;
        if (due) {
          lastRead = Date.now();
          await refreshRef.current();
        }
      } catch {
        // A failed background read retries without replacing the last usable screen.
      } finally {
        pending = false;
        if (active) timer = setTimeout(() => void poll(), intervalSeconds * 1000);
      }
    }

    function onVisible() {
      if (document.visibilityState === 'visible') void poll();
    }

    timer = setTimeout(() => void poll(), intervalSeconds * 1000);
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      active = false;
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', onVisible);
    };
  }, [enabled, intervalSeconds]);
}
