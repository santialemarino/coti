import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { NextIntlClientProvider } from 'next-intl';
import { afterEach, expect, it, vi } from 'vitest';

import { RfqOriginalRequest } from '@/app/(protected)/rfqs/[id]/_components/rfq-original-request';
import messages from '@/translations/es.json';

afterEach(() => vi.unstubAllGlobals());

function stubAttachments(attachments: unknown[]) {
  const fetcher = vi
    .fn()
    .mockResolvedValue(new Response(JSON.stringify({ attachments }), { status: 200 }));
  vi.stubGlobal('fetch', fetcher);
  return fetcher;
}

function renderCard(
  text?: string,
  initialAttachments?: React.ComponentProps<typeof RfqOriginalRequest>['initialAttachments'],
) {
  return render(
    <NextIntlClientProvider
      locale="es"
      messages={messages}
      timeZone="America/Argentina/Buenos_Aires"
    >
      <RfqOriginalRequest
        rfqId="rfq-1"
        branchId="branch-1"
        text={text}
        initialAttachments={initialAttachments}
      />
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
  expect(fetcher).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: messages.rfqs.originalRequest.title }));
  expect(await screen.findByText(messages.rfqs.originalRequest.unavailable)).toBeTruthy();
  expect(fetcher).toHaveBeenCalledTimes(1);
});

it('retries a failed first read and reuses the fresh links when reopened', async () => {
  const fetcher = vi
    .fn()
    .mockResolvedValueOnce(new Response('{}', { status: 500 }))
    .mockResolvedValue(new Response(JSON.stringify({ attachments: [] }), { status: 200 }));
  vi.stubGlobal('fetch', fetcher);
  renderCard('30 bolsas');
  const trigger = screen.getByRole('button', { name: messages.rfqs.originalRequest.title });
  expect(screen.queryByRole('button', { name: 'Actualizar enlaces' })).toBeNull();
  fireEvent.click(trigger);
  fireEvent.click(await screen.findByRole('button', { name: messages.rfqs.originalRequest.retry }));
  await waitFor(() => expect(screen.queryByText(messages.rfqs.originalRequest.error)).toBeNull());
  fireEvent.click(trigger);
  fireEvent.click(trigger);
  expect(fetcher).toHaveBeenCalledTimes(2);
});

it('opens with the attachments prepared by the page and refreshes aged links without dropping them', async () => {
  let finishRefresh!: (response: Response) => void;
  const fetcher = vi.fn(
    () =>
      new Promise<Response>((resolve) => {
        finishRefresh = resolve;
      }),
  );
  vi.stubGlobal('fetch', fetcher);
  const now = Date.now();
  const clock = vi.spyOn(Date, 'now').mockReturnValue(now);
  try {
    renderCard(undefined, {
      fetchedAt: now,
      files: [
        {
          id: 'one',
          name: 'lista.jpg',
          type: 'IMAGE',
          status: 'DONE',
          url: 'https://storage.example/lista',
        },
      ],
    });
    const trigger = screen.getByRole('button', { name: messages.rfqs.originalRequest.title });
    fireEvent.click(trigger);
    expect(screen.getByRole('img', { name: 'lista.jpg' })).toBeTruthy();
    expect(fetcher).not.toHaveBeenCalled();
    fireEvent.click(trigger);
    clock.mockReturnValue(now + 10 * 60_000);
    fireEvent.click(trigger);
    expect(screen.getByRole('img', { name: 'lista.jpg' })).toBeTruthy();
    expect(fetcher).toHaveBeenCalledTimes(1);
    await act(async () =>
      finishRefresh(
        new Response(
          JSON.stringify({
            attachments: [
              {
                id: 'one',
                original_filename: 'lista.jpg',
                type: 'IMAGE',
                processing_status: 'DONE',
                url: 'https://storage.example/renewed',
              },
            ],
          }),
        ),
      ),
    );
    expect(screen.getByRole('img', { name: 'lista.jpg' }).getAttribute('src')).toBe(
      'https://storage.example/renewed',
    );
    expect(
      screen
        .getByRole('link', { name: messages.rfqs.originalRequest.download })
        .getAttribute('href'),
    ).toBe('https://storage.example/renewed');
  } finally {
    clock.mockRestore();
  }
});

it.each(['rfqId', 'branchId'] as const)(
  'isolates loaded files and outstanding refreshes when %s changes',
  async (field) => {
    const file = {
      id: 'photo',
      original_filename: 'old.jpg',
      processing_status: 'DONE',
      url: 'https://storage.example/old',
    };
    let finishOld!: (response: Response) => void;
    const fetcher = vi
      .fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ attachments: [file] })))
      .mockImplementationOnce(
        () =>
          new Promise<Response>((resolve) => {
            finishOld = resolve;
          }),
      )
      .mockImplementation(
        async () =>
          new Response(
            JSON.stringify({
              attachments: [
                { ...file, original_filename: 'new.jpg', url: 'https://storage.example/new' },
              ],
            }),
          ),
      );
    vi.stubGlobal('fetch', fetcher);
    const now = Date.now();
    const clock = vi.spyOn(Date, 'now').mockReturnValue(now);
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
            defaultOpen
          />
        </NextIntlClientProvider>
      );
    }
    try {
      const view = render(card(false));
      expect(await screen.findByText('old.jpg')).toBeTruthy();
      const trigger = screen.getByRole('button', { name: messages.rfqs.originalRequest.title });
      fireEvent.click(trigger);
      clock.mockReturnValue(now + 10 * 60_000);
      fireEvent.click(trigger);
      expect(fetcher).toHaveBeenCalledTimes(2);
      view.rerender(card(true));
      expect(await screen.findByText('new.jpg')).toBeTruthy();
      expect(screen.queryByText('old.jpg')).toBeNull();
      expect(fetcher).toHaveBeenLastCalledWith(
        `/api/rfqs/${field === 'rfqId' ? 'rfq-2' : 'rfq-1'}/attachments`,
        {
          cache: 'no-store',
          headers: { 'X-Branch-Id': field === 'branchId' ? 'branch-2' : 'branch-1' },
        },
      );
      await act(async () =>
        finishOld(
          new Response(
            JSON.stringify({ attachments: [{ ...file, original_filename: 'late-old.jpg' }] }),
          ),
        ),
      );
      expect(screen.queryByText('late-old.jpg')).toBeNull();
      expect(screen.getByText('new.jpg')).toBeTruthy();
    } finally {
      clock.mockRestore();
    }
  },
);
