import { renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';

import { useTabCount } from '@/hooks/use-tab-count';

afterEach(() => {
  document.title = '';
});

describe('useTabCount', () => {
  it('prefixes the title with the count and drops it at zero', () => {
    document.title = 'Pedidos · Coti';
    const { rerender, unmount } = renderHook(({ count }) => useTabCount(count), {
      initialProps: { count: 3 },
    });
    expect(document.title).toBe('(3) Pedidos · Coti');

    rerender({ count: 0 });
    expect(document.title).toBe('Pedidos · Coti');

    rerender({ count: 2 });
    unmount();
    expect(document.title).toBe('Pedidos · Coti');
  });
});
