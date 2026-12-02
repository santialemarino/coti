import { fireEvent, render, waitFor, within } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { toast } from 'sonner';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { ClientDeleteDialog } from '@/app/(protected)/clients/[id]/_components/client-delete-dialog';
import { ROUTES } from '@/config/routes';
import messages from '@/translations/es.json';

const router = vi.hoisted(() => ({ replace: vi.fn(), refresh: vi.fn() }));
const t = messages.clients.delete;

vi.mock('next/navigation', async (importOriginal) => ({
  ...(await importOriginal<typeof import('next/navigation')>()),
  useRouter: () => router,
}));
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

async function confirmDeletion() {
  const view = render(
    <NextIntlClientProvider locale="es" messages={messages}>
      <ClientDeleteDialog clientId="c1" name="Obra Norte" />
    </NextIntlClientProvider>,
  );
  fireEvent.click(view.getByRole('button', { name: t.title }));
  const dialog = await view.findByRole('dialog', { name: t.title });
  fireEvent.click(within(dialog).getByRole('button', { name: t.confirm }));
}

beforeEach(() => vi.clearAllMocks());
afterEach(() => vi.unstubAllGlobals());

describe('ClientDeleteDialog', () => {
  it('keeps a profile with history and explains the conflict in the real catalog', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValue(new Response(JSON.stringify({ code: 'CONFLICT' }), { status: 409 })),
    );

    await confirmDeletion();

    await waitFor(() => expect(toast.error).toHaveBeenCalledWith(t.conflict));
    expect(router.replace).not.toHaveBeenCalled();
    expect(router.refresh).not.toHaveBeenCalled();
  });

  it('returns to the directory after deleting an eligible profile', async () => {
    const fetch = vi.fn().mockResolvedValue(new Response(null, { status: 204 }));
    vi.stubGlobal('fetch', fetch);

    await confirmDeletion();

    await waitFor(() => expect(toast.success).toHaveBeenCalledWith(t.success));
    expect(fetch).toHaveBeenCalledWith('/api/clients/c1', { method: 'DELETE' });
    expect(router.replace).toHaveBeenCalledWith(ROUTES.clients);
    expect(router.refresh).toHaveBeenCalledOnce();
  });
});
