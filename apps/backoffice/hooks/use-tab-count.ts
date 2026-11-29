'use client';

import { useEffect } from 'react';

const COUNT_PREFIX = /^\(\d+\) /;

/*
 * Prefixes the browser tab's title with count, so a seller on another tab sees the queue waiting.
 * Each page sets its own title, so the prefix is put back whenever the title changes under it.
 */
export function useTabCount(count: number) {
  useEffect(() => {
    const apply = () => {
      const base = document.title.replace(COUNT_PREFIX, '');
      const next = count > 0 ? `(${count}) ${base}` : base;
      if (document.title !== next) document.title = next;
    };
    apply();
    const observer = new MutationObserver(apply);
    observer.observe(document.head, { childList: true, characterData: true, subtree: true });
    return () => {
      observer.disconnect();
      document.title = document.title.replace(COUNT_PREFIX, '');
    };
  }, [count]);
}
