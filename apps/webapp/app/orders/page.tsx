import { ArrowRightIcon, ClipboardListIcon, MessageCircleIcon, PlusIcon } from 'lucide-react';
import { getTimeZone, getTranslations } from 'next-intl/server';

import { Badge, Button, Card, EmptyState } from '@repo/ui/components';
import { CustomerFooter } from '@/components/customer-footer';
import { CustomerHeader } from '@/components/customer-header';
import { PortalLink as Link } from '@/components/portal-link';
import { ROUTES } from '@/config/routes';
import { customerPageMetadata, getCustomerAuthOptions } from '@/lib/api/customer-auth-options';
import { getCustomerOrders, type CustomerOrder } from '@/lib/api/customer-orders';
import { getCustomerProfile } from '@/lib/api/customer-profile';
import { requireCustomer } from '@/lib/auth/customer-flow';
import { getFormatters } from '@/lib/i18n/formatters-server';
import {
  awaitsAnswer,
  daysUntil,
  expiredUnanswered,
  mailURL,
  whatsAppURL,
} from '@/lib/utils/order-follow-up';

export const generateMetadata = () => customerPageMetadata('title');

export default async function OrdersPage({
  searchParams,
}: {
  searchParams: Promise<{ page?: string }>;
}) {
  await requireCustomer(ROUTES.orders);
  const portal = await getCustomerAuthOptions();
  const query = await searchParams;
  const parsed = Number(query.page || 1);
  const page = Number.isSafeInteger(parsed) && parsed > 0 ? parsed : 1;
  const [{ orders, hasMore }, t, fmt, timeZone] = await Promise.all([
    getCustomerOrders(page),
    getTranslations('customerOrders'),
    getFormatters(),
    getTimeZone(),
  ]);
  const profile = orders.length === 0 ? await getCustomerProfile() : null;
  const needsContactProof =
    profile !== null &&
    (profile.ownershipUnproved || !profile.contacts.some((contact) => contact.verified));
  const now = new Date();
  const waiting = orders.filter((order) => awaitsAnswer(order, now));
  const others = orders.filter((order) => !awaitsAnswer(order, now));

  // Where the customer asks the branch about a quote: its WhatsApp with the reference written,
  // else its mailbox, else a new order through the portal.
  function contactHref(order: CustomerOrder, text: string, subject: string): string | null {
    const chat = order.branchWhatsApp ? whatsAppURL(order.branchWhatsApp, text) : null;
    if (chat) return chat;
    return order.branchEmail ? mailURL(order.branchEmail, subject) : null;
  }

  function waitingCard(order: CustomerOrder) {
    const reference = order.reference ?? '';
    const chat = order.branchWhatsApp
      ? whatsAppURL(order.branchWhatsApp, t('askMessage', { reference }))
      : null;
    return (
      <Card className="gap-y-4 px-5">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex flex-col gap-y-1">
            <span className="text-paragraph-sm-medium">{t('reference', { reference })}</span>
            <span className="text-paragraph-xs text-foreground-muted">{order.branchName}</span>
          </div>
          <div className="flex flex-col items-end gap-y-1">
            {order.total ? (
              <span className="text-paragraph-sm-medium">
                {fmt.currency(order.total, order.currency ?? undefined)}
              </span>
            ) : null}
            {order.expiresAt ? (
              <Badge tone="warning" size="sm">
                {t('expiresIn', { days: daysUntil(order.expiresAt, now, timeZone) })}
              </Badge>
            ) : null}
          </div>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button asChild>
            <Link href={ROUTES.order(order.id)}>{t('review')}</Link>
          </Button>
          {chat ? (
            <Button asChild variant="ghost">
              <a href={chat} target="_blank" rel="noopener noreferrer">
                <MessageCircleIcon aria-hidden="true" />
                {t('askOnWhatsApp')}
              </a>
            </Button>
          ) : null}
        </div>
      </Card>
    );
  }

  function expiredCard(order: CustomerOrder) {
    const reference = order.reference ?? '';
    const update =
      contactHref(order, t('updateMessage', { reference }), t('updateSubject', { reference })) ??
      ROUTES.newRequest;
    const external = update !== ROUTES.newRequest;
    return (
      <Card className="gap-y-4 px-5">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex flex-col gap-y-1">
            <span className="text-paragraph-sm-medium">{t('reference', { reference })}</span>
            <span className="text-paragraph-xs text-foreground-muted">{order.branchName}</span>
          </div>
          <Badge tone="danger">{t('statuses.EXPIRED')}</Badge>
        </div>
        <p className="text-paragraph-sm text-foreground-muted">
          {t('nextSteps.EXPIRED', { date: fmt.date(order.expiresAt ?? order.receivedAt) })}
        </p>
        <div className="flex flex-wrap gap-2">
          <Button asChild>
            {external ? (
              // A chat opens beside the portal; a mail link hands off to the mail app instead.
              <a
                href={update}
                {...(update.startsWith('mailto:')
                  ? {}
                  : { target: '_blank', rel: 'noopener noreferrer' })}
              >
                {t('requestUpdate')}
              </a>
            ) : (
              <Link href={update}>{t('requestUpdate')}</Link>
            )}
          </Button>
          <Button asChild variant="outline">
            <Link href={ROUTES.order(order.id)}>{t('viewOrder')}</Link>
          </Button>
        </div>
      </Card>
    );
  }

  function orderCard(order: CustomerOrder) {
    const step = `nextSteps.${order.status}`;
    return (
      <Link
        href={ROUTES.order(order.id)}
        className="group block rounded-1.5xl outline-none focus-visible:ring-3 focus-visible:ring-ring/45"
      >
        <Card
          interactive
          className="flex-row flex-wrap items-center justify-between px-5 gap-3 group-active:bg-sunken"
        >
          <div className="flex flex-col gap-y-1">
            <span className="text-paragraph-sm-medium">{order.branchName}</span>
            <span className="text-paragraph-xs text-foreground-muted">
              {fmt.timestamp(order.receivedAt)}
            </span>
            {t.has(step) ? (
              <span className="text-paragraph-xs text-foreground-muted">{t(step)}</span>
            ) : null}
          </div>
          <div className="flex items-center gap-x-3">
            {/* A status this build has no copy for gets no badge rather than a raw key. */}
            {t.has(`statuses.${order.status}`) ? (
              <Badge>{t(`statuses.${order.status}`)}</Badge>
            ) : null}
            <ArrowRightIcon aria-hidden="true" className="size-4 text-foreground-subtle" />
          </div>
        </Card>
      </Link>
    );
  }

  return (
    <>
      <CustomerHeader
        section="orders"
        supplierName={portal.supplierName}
        logoUrl={portal.logoUrl}
      />
      <main className="flex min-h-[calc(100dvh-4rem)] flex-col items-center px-4 py-8 sm:px-6 sm:py-12">
        <div className="flex w-full max-w-4xl flex-col gap-y-8">
          <header className="flex flex-wrap items-center justify-between gap-4">
            <div className="flex flex-col gap-y-2">
              <h1 className="text-heading-3">{t('title')}</h1>
              <p className="text-paragraph-sm text-foreground-muted">{t('description')}</p>
            </div>
            <Button asChild variant={waiting.length > 0 ? 'outline' : 'default'}>
              <Link href={ROUTES.newRequest}>
                <PlusIcon aria-hidden="true" />
                {t('newRequest')}
              </Link>
            </Button>
          </header>
          {orders.length === 0 ? (
            <Card className="px-6">
              <EmptyState
                icon={ClipboardListIcon}
                title={t(needsContactProof ? 'emptyUnverified' : 'emptyTitle')}
                description={t(
                  !needsContactProof
                    ? 'empty'
                    : profile?.ownershipUnproved
                      ? 'proveEarlierContact'
                      : 'verifyContactHint',
                )}
              >
                <Button asChild variant="outline">
                  <Link href={needsContactProof ? ROUTES.profile : ROUTES.newRequest}>
                    {t(needsContactProof ? 'verifyContacts' : 'newRequest')}
                  </Link>
                </Button>
              </EmptyState>
            </Card>
          ) : (
            <>
              {waiting.length > 0 ? (
                <section aria-labelledby="orders-waiting" className="flex flex-col gap-y-3">
                  <div className="flex flex-col gap-y-1">
                    <h2 id="orders-waiting" className="text-heading-5">
                      {t('waitingTitle')}
                    </h2>
                    <p className="text-paragraph-sm text-foreground-muted">{t('waitingHint')}</p>
                  </div>
                  <ul className="flex flex-col gap-y-3">
                    {waiting.map((order) => (
                      <li key={order.id}>{waitingCard(order)}</li>
                    ))}
                  </ul>
                </section>
              ) : null}
              {others.length > 0 ? (
                <section
                  aria-labelledby={waiting.length > 0 ? 'orders-others' : undefined}
                  className="flex flex-col gap-y-3"
                >
                  {waiting.length > 0 ? (
                    <h2 id="orders-others" className="text-heading-5">
                      {t('otherOrders')}
                    </h2>
                  ) : null}
                  <ul className="flex flex-col gap-y-3">
                    {others.map((order) => (
                      <li key={order.id}>
                        {expiredUnanswered(order, now) ? expiredCard(order) : orderCard(order)}
                      </li>
                    ))}
                  </ul>
                </section>
              ) : null}
            </>
          )}
          <nav className="flex justify-between" aria-label={t('pagination')}>
            {page > 1 ? (
              <Button variant="outline" asChild>
                <Link href={`${ROUTES.orders}?page=${page - 1}`}>{t('previous')}</Link>
              </Button>
            ) : (
              <span />
            )}
            {hasMore ? (
              <Button variant="outline" asChild>
                <Link href={`${ROUTES.orders}?page=${page + 1}`}>{t('next')}</Link>
              </Button>
            ) : null}
          </nav>
        </div>
      </main>
      <CustomerFooter />
    </>
  );
}
