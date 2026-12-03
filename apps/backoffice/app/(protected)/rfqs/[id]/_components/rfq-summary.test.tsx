import { fireEvent, render, screen } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { expect, it, vi } from 'vitest';

import type { RfqDetailResponse } from '@/lib/api/rfqs';
import messages from '@/translations/es.json';
import { RfqMoreActions } from './rfq-more-actions';
import { RfqSummary } from './rfq-summary';

const stamp = '2026-09-20T13:00:00Z';

function renderSummary(status: string, version = 1, multiBranch = false) {
  const detail: RfqDetailResponse = {
    rfq: {
      id: 'order-1',
      status,
      quote_number: 23,
      client: 'Construcciones Norte',
      channel: 'whatsapp',
      seller: '',
      seller_id: null,
      branch: 'Ituzaingó',
      branch_id: 'branch-1',
      quote_id: 'quote-1',
      item_count: 3,
      review_count: 2,
      total: '1500.25',
      needs_followup: false,
      followup_flagged_at: null,
      created_at: stamp,
      waiting_since: stamp,
      last_activity_at: stamp,
      stale: false,
      archived_at: null,
      paid_at: null,
      paid_by: null,
      invoice_waived_at: null,
      invoice_waived_by: null,
      invoiced: false,
      invoice_pending: false,
      sale_complete: false,
    },
    quote: {
      id: 'quote-1',
      branch_id: 'branch-1',
      client_id: 'cliente-1',
      rfq_id: 'order-1',
      seller_id: null,
      current_version_id: 'version-1',
      current_status: status,
      expires_at: null,
      archived_at: null,
      needs_followup: false,
      followup_flagged_at: null,
      created_at: stamp,
      updated_at: stamp,
      paid_at: null,
      paid_by_user_id: null,
      invoice_waived_at: null,
      invoice_waived_by_user_id: null,
    },
    version: {
      id: 'version-1',
      quote_id: 'quote-1',
      author_id: null,
      version_number: version,
      total: '1500.25',
      is_immutable: false,
      comment: null,
      created_at: stamp,
    },
    inbound_whatsapp_phone: '+5491122233333',
    inbound_email: null,
    items: [],
    alternatives: {},
    rfq_status_history: [],
    deliveries: [],
    quote_status_history: [],
  };

  return render(
    <NextIntlClientProvider
      locale="es-AR"
      messages={messages}
      timeZone="America/Argentina/Buenos_Aires"
    >
      <RfqSummary detail={detail} multiBranch={multiBranch} itemCount={3} reviewCount={2} />
    </NextIntlClientProvider>,
  );
}

it('shows review counts and the customer link while the order is still generated', () => {
  renderSummary('GENERATED');
  expect(screen.getByText('3 líneas · 2 para revisar')).toBeTruthy();
  expect(screen.getByRole('link', { name: 'Construcciones Norte' }).getAttribute('href')).toBe(
    '/clients/cliente-1',
  );
  expect(screen.getByText('+5491122233333')).toBeTruthy();
  expect(screen.queryByText('v1')).toBeNull();
  expect(screen.queryByText('Ituzaingó')).toBeNull();
});

it('shows the server total, newer versions and the branch when multiple branches are reachable', () => {
  renderSummary('QUOTED', 2, true);
  expect(screen.getByText(/1[.]500,25/)).toBeTruthy();
  expect(screen.getByText('v2')).toBeTruthy();
  expect(screen.getByText('Ituzaingó')).toBeTruthy();
  expect(screen.queryByText(/para revisar/)).toBeNull();
});

it('offers the archive action with the accessible menu label', async () => {
  const archive = vi.fn();
  render(
    <NextIntlClientProvider
      locale="es-AR"
      messages={messages}
      timeZone="America/Argentina/Buenos_Aires"
    >
      <RfqMoreActions archiving={false} onArchive={archive} />
    </NextIntlClientProvider>,
  );
  fireEvent.keyDown(screen.getByRole('button', { name: 'Más acciones' }), { key: 'Enter' });
  fireEvent.click(await screen.findByRole('menuitem', { name: 'Archivar pedido' }));
  expect(archive).toHaveBeenCalledOnce();
});
