import { fireEvent, render, screen } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { BranchEmailSettings } from '@/app/(protected)/settings/branches/[branchId]/channels/_components/branch-email-settings';
import type { ChannelHealth } from '@/lib/api/branch-channels';
import { ApiError } from '@/lib/api/errors';
import { startGmailAuthorization } from '@/lib/api/gmail';
import messages from '@/translations/es.json';

vi.mock('@/app/(protected)/settings/branches/actions', () => ({ updateBranch: vi.fn() }));
vi.mock('@/lib/api/gmail', () => ({ startGmailAuthorization: vi.fn() }));
vi.mock('sonner', () => ({ toast: { success: vi.fn() } }));

const copy = messages.branchChannels;

beforeEach(() => vi.resetAllMocks());

const CONNECTED: ChannelHealth = {
  gmailConnectedAt: '2026-11-27T12:00:00Z',
  gmailLastSyncedAt: '2026-11-28T15:30:00Z',
  gmailInitialSyncPending: false,
  recentFailedSends: 2,
  recentFailedSendsDays: 7,
  lastInboundAt: '2026-11-28T15:00:00Z',
};

function renderSettings(email: string | null, health: ChannelHealth | null = null) {
  return render(
    <NextIntlClientProvider
      locale="es"
      messages={messages}
      timeZone="America/Argentina/Buenos_Aires"
    >
      <BranchEmailSettings
        branch={{
          id: 'branch-1',
          name: 'Moron',
          email,
          address: null,
          defaultExpiryDays: 7,
          isActive: true,
        }}
        health={health}
      />
    </NextIntlClientProvider>,
  );
}

describe('BranchEmailSettings', () => {
  it('explains that a test address needs replacing before Gmail authorization', () => {
    renderSettings('admin@corralon.test');
    expect(screen.getByText(copy.testMailbox)).toBeTruthy();
    expect(screen.queryByText(copy.workspaceNotice)).toBeNull();
    expect(screen.queryByRole('button', { name: copy.connectGmail })).toBeNull();
    expect(screen.getByRole('button', { name: copy.editEmail })).toBeTruthy();
  });

  it('requires an email address before offering Gmail authorization', () => {
    renderSettings(null);
    expect(screen.getByText(copy.emailRequired)).toBeTruthy();
    expect(screen.queryByRole('button', { name: copy.connectGmail })).toBeNull();
    expect(screen.getByRole('button', { name: copy.addEmail })).toBeTruthy();
  });

  it('explains missing Coti integration setup after an authorization attempt', async () => {
    vi.mocked(startGmailAuthorization).mockRejectedValue(new ApiError('NOT_CONFIGURED', 503));
    renderSettings('pedidos@gmail.com');
    expect(screen.getByText(copy.status.notConnected)).toBeTruthy();
    expect(screen.getByText(copy.workspaceNotice)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: copy.connectGmail }));
    expect(await screen.findByText(messages.branches.gmail.errors.NOT_CONFIGURED)).toBeTruthy();
    expect(startGmailAuthorization).toHaveBeenCalledWith('branch-1', 'pedidos@gmail.com');
  });
});

describe('a connected mailbox', () => {
  // The card reads differently once Gmail is connected: status, last sync and health replace the
  // connection pitch, and authorizing again steps back to a secondary action.
  it('shows the connection, its last sync and its health', () => {
    renderSettings('pedidos@gmail.com', CONNECTED);
    expect(screen.getByText(copy.status.connected)).toBeTruthy();
    expect(screen.getByRole('status').textContent).toMatch(/^Conectado · última sincronización: /);
    expect(screen.getByText(/2 envíos fallaron en los últimos 7 días/)).toBeTruthy();
    expect(screen.queryByText(copy.workspaceNotice)).toBeNull();
    expect(screen.queryByRole('button', { name: copy.connectGmail })).toBeNull();
    expect(screen.getByRole('button', { name: copy.reauthorizeGmail })).toBeTruthy();
  });

  it('says the first sync is still running before there is one', () => {
    renderSettings('pedidos@gmail.com', {
      ...CONNECTED,
      gmailLastSyncedAt: null,
      gmailInitialSyncPending: true,
    });
    expect(screen.getByRole('status').textContent).toBe(copy.gmailSyncing);
  });
});

describe('editing the email', () => {
  // The email has one place: its own card, which asks for it alone and keeps the rest of the branch.
  it('opens the email alone and saves it with the branch as it is', async () => {
    const { updateBranch } = await import('@/app/(protected)/settings/branches/actions');
    vi.mocked(updateBranch).mockResolvedValue({ ok: true });
    renderSettings('pedidos@corralon.test');

    fireEvent.click(screen.getByRole('button', { name: copy.editEmail }));
    const input = await screen.findByRole('textbox');
    expect(document.querySelector('input[name="name"]')).toBeNull();
    fireEvent.change(input, { target: { value: 'ventas@corralon.com' } });
    const form = input.closest('form');
    if (!form) throw new Error('no form in the dialog');
    fireEvent.submit(form);

    await vi.waitFor(() =>
      expect(updateBranch).toHaveBeenCalledWith('branch-1', {
        name: 'Moron',
        address: '',
        email: 'ventas@corralon.com',
        defaultExpiryDays: '7',
      }),
    );
  });
});
