import { fireEvent, render, screen } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { expect, it, vi } from 'vitest';

import type { RfqDetailResponse } from '@/lib/api/rfqs';
import messages from '@/translations/es.json';
import { RfqMoreActions } from './rfq-more-actions';
import { RfqSummary } from './rfq-summary';

const stamp = '2026-09-20T13:00:00Z';

function renderSummary(status: string, version = 1, multiBranch = false) {
  const detail = {
    rfq: {
      status,
      quote_number: 23,
      client: 'Construcciones Norte',
      channel: 'whatsapp',
      seller: '',
      branch: 'Ituzaingó',
      created_at: stamp,
      archived_at: null,
    },
    quote: { client_id: 'cliente-1', expires_at: null },
    version: { version_number: version, total: '1500.25' },
    inbound_whatsapp_phone: '+5491122233333',
    inbound_email: null,
    items: [],
    alternatives: [],
    rfq_status_history: [],
    deliveries: [],
    quote_status_history: [],
  } as RfqDetailResponse;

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
