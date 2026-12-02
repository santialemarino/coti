import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { afterEach, expect, it, vi } from 'vitest';

import { RfqOriginalRequest } from '@/app/(protected)/rfqs/[id]/_components/rfq-original-request';
import messages from '@/translations/es.json';

afterEach(() => vi.unstubAllGlobals());

function stubAttachments(attachments: unknown[]) {
  const fetcher = vi
    .fn()
    .mockImplementation(async () => new Response(JSON.stringify({ attachments }), { status: 200 }));
  vi.stubGlobal('fetch', fetcher);
  return fetcher;
}

function renderCard(text?: string) {
  return render(
    <NextIntlClientProvider
      locale="es"
      messages={messages}
      timeZone="America/Argentina/Buenos_Aires"
    >
      <RfqOriginalRequest rfqId="rfq-1" branchId="branch-1" text={text} />
    </NextIntlClientProvider>,
  );
}

it('shows the order text as it arrived', async () => {
  const fetcher = stubAttachments([]);
  renderCard('Hola! Necesito 30 bolsas de cemento\ny 2 m3 de arena');
  expect(screen.getByText(messages.rfqs.originalRequest.title)).toBeTruthy();
  expect(screen.queryByText(/30 bolsas de cemento/)).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: messages.rfqs.originalRequest.title }));
  expect(screen.getByText(/30 bolsas de cemento/).textContent).toContain('\ny 2 m3 de arena');
  await waitFor(() => expect(fetcher).toHaveBeenCalled());
  expect(screen.queryByText(messages.rfqs.originalRequest.files)).toBeNull();
});

it('lists the files any channel received and flags material that needs manual review', async () => {
  const fetcher = stubAttachments([
    {
      id: 'one',
      original_filename: 'lista.jpg',
      processing_status: 'DONE',
      url: 'https://storage.example/lista',
    },
    {
      id: 'two',
      original_filename: 'audio.ogg',
      processing_status: 'FAILED',
      url: 'https://storage.example/audio',
    },
  ]);
  renderCard();
  fireEvent.click(screen.getByRole('button', { name: messages.rfqs.originalRequest.title }));
  expect(await screen.findByText('lista.jpg')).toBeTruthy();
  expect(screen.getByText('audio.ogg')).toBeTruthy();
  expect(screen.getByText(messages.rfqs.originalRequest.manualReview)).toBeTruthy();
  expect(fetcher).toHaveBeenCalledWith('/api/rfqs/rfq-1/attachments', {
    cache: 'no-store',
    headers: { 'X-Branch-Id': 'branch-1' },
  });
});

it('keeps the collapsed source section when a legacy order has no saved content', async () => {
  const fetcher = stubAttachments([]);
  const { container } = renderCard('   ');
  expect(container.textContent).toBe(messages.rfqs.originalRequest.title);
  await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(1));
  fireEvent.click(screen.getByRole('button', { name: messages.rfqs.originalRequest.title }));
  expect(await screen.findByText(messages.rfqs.originalRequest.unavailable)).toBeTruthy();
  expect(fetcher).toHaveBeenCalledTimes(2);
});

it('fetches fresh links every time the section opens and offers a retry only on failure', async () => {
  const fetcher = vi
    .fn()
    .mockResolvedValueOnce(new Response('{}', { status: 500 }))
    .mockResolvedValueOnce(new Response('{}', { status: 500 }))
    .mockImplementation(
      async () => new Response(JSON.stringify({ attachments: [] }), { status: 200 }),
    );
  vi.stubGlobal('fetch', fetcher);
  renderCard('30 bolsas');
  const trigger = screen.getByRole('button', { name: messages.rfqs.originalRequest.title });
  expect(screen.queryByRole('button', { name: 'Actualizar enlaces' })).toBeNull();
  await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(1));
  fireEvent.click(trigger);
  fireEvent.click(await screen.findByRole('button', { name: messages.rfqs.originalRequest.retry }));
  await waitFor(() => expect(screen.queryByText(messages.rfqs.originalRequest.error)).toBeNull());
  fireEvent.click(trigger);
  fireEvent.click(trigger);
  await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(4));
});

const file = {
  id: 'photo',
  original_filename: 'pedido.jpg',
  processing_status: 'DONE',
  url: 'https://storage.example/original',
};

it('prefetches files while collapsed and keeps them visible while renewing links', async () => {
  let finishRefresh!: (response: Response) => void;
  const fetcher = vi
    .fn()
    .mockResolvedValueOnce(new Response(JSON.stringify({ attachments: [file] })))
    .mockImplementation(
      () =>
        new Promise<Response>((resolve) => {
          finishRefresh = resolve;
        }),
    );
  vi.stubGlobal('fetch', fetcher);
  const { container } = renderCard();
  await act(async () => {});
  expect(fetcher).toHaveBeenCalledTimes(1);
  expect(screen.queryByText(file.original_filename)).toBeNull();
  const trigger = screen.getByRole('button', { name: messages.rfqs.originalRequest.title });
  fireEvent.click(trigger);
  expect(screen.getByText(file.original_filename)).toBeTruthy();
  expect(container.querySelector('[data-slot="skeleton"]')).toBeNull();
  expect(screen.getByRole('link').getAttribute('href')).toBe(file.url);
  fireEvent.click(trigger);
  fireEvent.click(trigger);
  expect(fetcher).toHaveBeenCalledTimes(3);
  expect(screen.getByText(file.original_filename)).toBeTruthy();
  expect(container.querySelector('[data-slot="skeleton"]')).toBeNull();
  await act(async () =>
    finishRefresh(
      new Response(
        JSON.stringify({ attachments: [{ ...file, url: 'https://storage.example/renewed' }] }),
      ),
    ),
  );
  expect(screen.getByRole('link').getAttribute('href')).toBe('https://storage.example/renewed');
});

it.each(['rfqId', 'branchId'] as const)(
  'isolates prefetched files when %s changes',
  async (field) => {
    let finishOld!: (response: Response) => void;
    const fetcher = vi
      .fn()
      .mockImplementationOnce(
        () =>
          new Promise<Response>((resolve) => {
            finishOld = resolve;
          }),
      )
      .mockImplementation(
        async () =>
          new Response(
            JSON.stringify({ attachments: [{ ...file, original_filename: 'nuevo.jpg' }] }),
          ),
      );
    vi.stubGlobal('fetch', fetcher);
    function card(changed: boolean) {
      return (
        <NextIntlClientProvider
          locale="es"
          messages={messages}
          timeZone="America/Argentina/Buenos_Aires"
        >
          <RfqOriginalRequest
            rfqId={changed && field === 'rfqId' ? 'rfq-2' : 'rfq-1'}
            branchId={changed && field === 'branchId' ? 'branch-2' : 'branch-1'}
          />
        </NextIntlClientProvider>
      );
    }
    const view = render(card(false));
    expect(fetcher).toHaveBeenCalledTimes(1);
    view.rerender(card(true));
    await act(async () => {});
    fireEvent.click(screen.getByRole('button', { name: messages.rfqs.originalRequest.title }));
    expect(screen.getByText('nuevo.jpg')).toBeTruthy();
    await act(async () => finishOld(new Response(JSON.stringify({ attachments: [file] }))));
    expect(screen.queryByText(file.original_filename)).toBeNull();
    expect(screen.getByText('nuevo.jpg')).toBeTruthy();
  },
);
