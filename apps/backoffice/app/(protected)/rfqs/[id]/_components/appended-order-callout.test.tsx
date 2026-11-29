import { fireEvent, render, screen } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { describe, expect, it, vi } from 'vitest';

import { AppendedOrderCallout } from '@/app/(protected)/rfqs/[id]/_components/appended-order-callout';
import messages from '@/translations/es.json';

function renderCallout(splitting: boolean, onSplit = vi.fn()) {
  render(
    <NextIntlClientProvider locale="es" messages={messages}>
      <AppendedOrderCallout splitting={splitting} onSplit={onSplit} />
    </NextIntlClientProvider>,
  );
  return onSplit;
}

describe('AppendedOrderCallout', () => {
  it('says later messages joined the order and splits them out on request', () => {
    const onSplit = renderCallout(false);

    expect(screen.getByText('Se sumaron mensajes que llegaron después')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Separar en otro pedido' }));
    expect(onSplit).toHaveBeenCalledTimes(1);
  });

  it('shows the split in progress', () => {
    renderCallout(true);

    expect(screen.getByRole('button').textContent).toContain('Separando…');
  });
});
