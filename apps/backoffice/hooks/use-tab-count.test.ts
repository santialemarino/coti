import { renderHook, waitFor } from '@testing-library/react';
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

  it('puts the count back when a page changes the title', async () => {
    document.title = 'Pedidos · Coti';
    const { unmount } = renderHook(() => useTabCount(4));

    document.title = 'Clientes · Coti';

    await waitFor(() => expect(document.title).toBe('(4) Clientes · Coti'));
    unmount();
  });
});
