import { fireEvent, render } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { describe, expect, it, vi } from 'vitest';

import { BranchDataForm } from '@/app/(protected)/settings/branches/[branchId]/_components/branch-data-form';
import { updateBranch } from '@/app/(protected)/settings/branches/actions';
import messages from '@/translations/es.json';

vi.mock('@/app/(protected)/settings/branches/actions', () => ({ updateBranch: vi.fn() }));
vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh: vi.fn() }) }));
vi.mock('sonner', () => ({ toast: { success: vi.fn() } }));

describe('BranchDataForm', () => {
  // The data card edits the branch in place and leaves its email to the email card.
  it('saves the data and keeps the email as it is', async () => {
    vi.mocked(updateBranch).mockResolvedValue({ ok: true });
    render(
      <NextIntlClientProvider locale="es" messages={messages}>
        <BranchDataForm
          branch={{
            id: 'branch-1',
            name: 'Moron',
            email: 'pedidos@corralon.com',
            address: null,
            defaultExpiryDays: 7,
            isActive: true,
          }}
        />
      </NextIntlClientProvider>,
    );

    expect(document.querySelector('input[name="email"]')).toBeNull();
    const name = document.querySelector('input[name="name"]');
    if (!(name instanceof HTMLInputElement)) throw new Error('no name field');
    fireEvent.change(name, { target: { value: 'Morón Centro' } });
    const form = name.closest('form');
    if (!form) throw new Error('no form');
    fireEvent.submit(form);

    await vi.waitFor(() =>
      expect(updateBranch).toHaveBeenCalledWith('branch-1', {
        name: 'Morón Centro',
        address: '',
        email: 'pedidos@corralon.com',
        defaultExpiryDays: '7',
      }),
    );
  });
});
