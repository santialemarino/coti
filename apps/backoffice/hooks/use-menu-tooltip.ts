'use client';

import { useRef, useState } from 'react';

/*
 * Props for a tooltip on a dropdown menu's trigger. A closing menu hands focus back to its trigger,
 * which would open the tooltip at once; that one focus is ignored, and the tooltip stays shut while
 * the menu is open.
 */
export function useMenuTooltip() {
  const [open, setOpen] = useState(false);
  const returningFocus = useRef(false);

  return {
    tooltip: {
      open,
      onOpenChange: (next: boolean) => {
        if (next && returningFocus.current) return;
        setOpen(next);
      },
    },
    menu: {
      onOpenChange: (next: boolean) => {
        if (next) setOpen(false);
      },
    },
    content: {
      onCloseAutoFocus: () => {
        returningFocus.current = true;
        setTimeout(() => {
          returningFocus.current = false;
        });
      },
    },
  };
}
