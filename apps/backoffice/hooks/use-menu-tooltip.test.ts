import { act, renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { useMenuTooltip } from '@/hooks/use-menu-tooltip';

describe('useMenuTooltip', () => {
  it('ignores the focus a closing menu hands back, then opens on the next hover', () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useMenuTooltip());

    act(() => result.current.content.onCloseAutoFocus());
    act(() => result.current.tooltip.onOpenChange(true));
    expect(result.current.tooltip.open).toBe(false);

    act(() => vi.runAllTimers());
    act(() => result.current.tooltip.onOpenChange(true));
    expect(result.current.tooltip.open).toBe(true);
    vi.useRealTimers();
  });

  it('shuts the tooltip when the menu opens', () => {
    const { result } = renderHook(() => useMenuTooltip());
    act(() => result.current.tooltip.onOpenChange(true));
    act(() => result.current.menu.onOpenChange(true));
    expect(result.current.tooltip.open).toBe(false);
  });
});
