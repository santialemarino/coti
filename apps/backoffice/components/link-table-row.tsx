'use client';

import type * as React from 'react';

import { TableRow } from '@repo/ui/components';
import { cn } from '@repo/ui/lib';
import { usePendingRouter } from '@/hooks/use-pending-router';

const ROW_CONTROLS = 'button, a, input, label, [role="menuitem"]';

type LinkTableRowProps = React.ComponentProps<typeof TableRow> & {
  /* No href leaves an ordinary row, for an item with nothing to open. */
  href?: string;
  /*
   * Makes the row itself the link for the keyboard and a screen reader, announced by this name. Leave
   * it out when the row already holds a link or button to its page: the row then only adds the click.
   */
  label?: string;
};

/*
 * A table row that opens href from a click anywhere on it, while the buttons, links and menus inside it
 * keep their own action.
 */
export function LinkTableRow({ href, label, className, children, ...props }: LinkTableRowProps) {
  const pendingRouter = usePendingRouter();

  if (!href) {
    return (
      <TableRow className={className} {...props}>
        {children}
      </TableRow>
    );
  }
  return (
    <TableRow
      role={label ? 'link' : undefined}
      tabIndex={label ? 0 : undefined}
      aria-label={label}
      /*
       * React sends a portalled child's events up the React tree, not the DOM one, so a click on a
       * dropdown item rendered from inside this row arrives here with a target that is nowhere near
       * it. Containment is the test that holds; asking what the target is misses every menu item.
       */
      onClick={(event) => {
        const target = event.target as HTMLElement;
        if (!event.currentTarget.contains(target)) return;
        if (target.closest(ROW_CONTROLS)) return;
        pendingRouter.push(href);
      }}
      onKeyDown={(event) => {
        if (!label || event.target !== event.currentTarget || event.key !== 'Enter') return;
        event.preventDefault();
        pendingRouter.push(href);
      }}
      interactive
      className={cn(
        'outline-none active:bg-accent focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/45',
        className,
      )}
      {...props}
    >
      {children}
    </TableRow>
  );
}
