import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { Table, TableBody, TableCell } from '@repo/ui/components';
import { LinkTableRow } from '@/components/link-table-row';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push }) }));

function renderRow(props: { href?: string; label?: string }) {
  return render(
    <Table>
      <TableBody>
        <LinkTableRow {...props}>
          <TableCell>Villa Bosch</TableCell>
          <TableCell>
            <button type="button">Cerrar</button>
          </TableCell>
        </LinkTableRow>
      </TableBody>
    </Table>,
  );
}

describe('LinkTableRow', () => {
  beforeEach(() => push.mockClear());

  it('opens its page from any cell but leaves its buttons to their own action', () => {
    renderRow({ href: '/settings/branches/1' });
    fireEvent.click(screen.getByText('Villa Bosch'));
    expect(push).toHaveBeenCalledWith('/settings/branches/1', undefined);
    push.mockClear();
    fireEvent.click(screen.getByRole('button', { name: 'Cerrar' }));
    expect(push).not.toHaveBeenCalled();
  });

  it('stays a plain row for the keyboard unless it is named as the link itself', () => {
    renderRow({ href: '/settings/branches/1' });
    expect(screen.getByRole('row').getAttribute('tabindex')).toBeNull();
    renderRow({ href: '/rfqs/1', label: 'Abrir pedido 1' });
    const link = screen.getByRole('link', { name: 'Abrir pedido 1' });
    fireEvent.keyDown(link, { key: 'Enter' });
    expect(push).toHaveBeenCalledWith('/rfqs/1', undefined);
  });

  it('opens nothing when it has nothing to open', () => {
    renderRow({});
    fireEvent.click(screen.getByText('Villa Bosch'));
    expect(push).not.toHaveBeenCalled();
  });
});
