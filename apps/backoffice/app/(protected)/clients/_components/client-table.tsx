'use client';

import { useMemo, useState } from 'react';
import Link from 'next/link';
import { ArrowUpRightIcon, SearchXIcon, UsersIcon } from 'lucide-react';
import { useTranslations } from 'next-intl';

import {
  Badge,
  Card,
  CardHeader,
  CardTitle,
  InlineLink,
  SearchInput,
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableEmptyRow,
  TableHead,
  TableHeader,
  TableRow,
  ToggleGroup,
  ToggleGroupItem,
} from '@repo/ui/components';
import { cn } from '@repo/ui/lib';
import { LinkTableRow } from '@/components/link-table-row';
import { ROUTES } from '@/config/routes';
import { clientDisplayName, isNonBuyingTag, type ClientSummary } from '@/lib/api/client-profiles';
import { TEXT_FIELD_MAX_LENGTH } from '@/lib/constants/forms';
import { useFormatters } from '@/lib/i18n/formatters';

type ClientScope = 'ALL' | 'REGISTERED' | 'PROVISIONAL';

const CLIENT_SCOPES: ClientScope[] = ['ALL', 'REGISTERED', 'PROVISIONAL'];

interface ClientTableProps {
  clients: ClientSummary[];
}

export function ClientTable({ clients }: ClientTableProps) {
  const t = useTranslations('clients');
  const tRules = useTranslations('clientTagSettings.rules');
  const nonBuyingLabel = tRules('ABANDONER.name');
  const tCommon = useTranslations('common');
  const fmt = useFormatters();
  const [search, setSearch] = useState('');
  const [scope, setScope] = useState<ClientScope>('ALL');
  const filtered = useMemo(() => {
    const query = search.trim().toLocaleLowerCase('es-AR');
    const scoped = clients.filter(
      (client) => scope === 'ALL' || client.registered === (scope === 'REGISTERED'),
    );
    if (!query) return scoped;
    return scoped.filter((client) =>
      [
        client.name,
        client.phone,
        client.email,
        ...client.tags.map((tag) => (isNonBuyingTag(tag) ? nonBuyingLabel : tag.name)),
      ]
        .filter(Boolean)
        .some((value) => value?.toLocaleLowerCase('es-AR').includes(query)),
    );
  }, [clients, nonBuyingLabel, scope, search]);

  const emptyKey = search.trim()
    ? 'noResults'
    : scope === 'PROVISIONAL'
      ? 'noProvisional'
      : scope === 'REGISTERED'
        ? 'noRegistered'
        : 'empty';

  return (
    <Card className="gap-y-0 overflow-hidden py-0">
      <CardHeader className="flex-row items-center justify-between py-6">
        <div className="flex items-center gap-x-3">
          <CardTitle className="text-heading-3">{t('table.title')}</CardTitle>
          <Badge tone="neutral">{t('total', { total: clients.length })}</Badge>
        </div>
      </CardHeader>

      <div className="flex flex-col px-6 py-5 gap-3 border-y border-border sm:flex-row sm:items-center">
        <SearchInput
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          onClear={() => setSearch('')}
          clearLabel={tCommon('form.clearSearch')}
          placeholder={t('search')}
          maxLength={TEXT_FIELD_MAX_LENGTH}
          containerClassName="w-full sm:min-w-0 sm:flex-1"
        />
        <ToggleGroup
          type="single"
          size="sm"
          value={scope}
          aria-label={t('scope.label')}
          onValueChange={(value) => {
            if (CLIENT_SCOPES.includes(value as ClientScope)) setScope(value as ClientScope);
          }}
          className="shrink-0"
        >
          {CLIENT_SCOPES.map((value) => (
            <ToggleGroupItem key={value} value={value}>
              {t(`scope.${value}`)}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
      </div>

      <Table>
        <TableCaption className="sr-only">{t('table.caption')}</TableCaption>
        <TableHeader>
          <TableRow>
            <TableHead kind="text">{t('table.client')}</TableHead>
            <TableHead kind="text">{t('table.contact')}</TableHead>
            <TableHead kind="text">{t('table.tags')}</TableHead>
            <TableHead kind="count">{t('table.sales')}</TableHead>
            <TableHead kind="date">{t('table.lastSale')}</TableHead>
            <TableHead kind="actionsWide">{t('table.actions')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {filtered.length === 0 ? (
            <TableEmptyRow
              colSpan={6}
              icon={search.trim() ? SearchXIcon : UsersIcon}
              title={t(`${emptyKey}.title`)}
              description={t(`${emptyKey}.description`)}
            />
          ) : (
            filtered.map((client) => (
              <LinkTableRow key={client.id} href={ROUTES.clientDetail(client.id)}>
                <TableCell>
                  <div className="flex flex-col gap-y-0.5">
                    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                      <span className="text-paragraph-sm-medium text-foreground">
                        {clientDisplayName(client, t('unnamed'))}
                      </span>
                      {!client.registered ? (
                        <Badge tone="neutral" size="sm">
                          {t('provisionalBadge')}
                        </Badge>
                      ) : null}
                    </div>
                    {!client.registered && client.namePending ? (
                      <span className="text-paragraph-xs text-foreground-subtle">
                        {t('namePending')}
                      </span>
                    ) : null}
                    {client.name && (client.email || client.phone) ? (
                      <span className="text-paragraph-xs text-foreground-subtle">
                        {client.email ?? client.phone}
                      </span>
                    ) : null}
                  </div>
                </TableCell>
                <TableCell className={client.phone ? undefined : 'text-foreground-subtle'}>
                  {client.phone ?? t('noPhone')}
                </TableCell>
                <TableCell>
                  <div className="flex flex-wrap gap-1.5">
                    {client.tags.length ? (
                      client.tags.map((tag) => (
                        <Badge key={tag.id} tone="outline" size="sm">
                          {isNonBuyingTag(tag) ? nonBuyingLabel : tag.name}
                        </Badge>
                      ))
                    ) : (
                      <span className="text-paragraph-sm text-foreground-subtle">
                        {t('tags.none')}
                      </span>
                    )}
                  </div>
                </TableCell>
                <TableCell kind="count">
                  {t('salesCount', { total: client.acceptedQuoteCount })}
                </TableCell>
                <TableCell
                  kind="date"
                  className={cn(!client.lastAcceptedAt && 'text-foreground-subtle')}
                >
                  {client.lastAcceptedAt ? fmt.dateNumeric(client.lastAcceptedAt) : t('noSales')}
                </TableCell>
                <TableCell kind="actionsWide">
                  <div className="flex justify-center">
                    <InlineLink asChild tone="muted">
                      <Link href={ROUTES.clientDetail(client.id)}>
                        {t('viewProfile')}
                        <ArrowUpRightIcon aria-hidden="true" />
                      </Link>
                    </InlineLink>
                  </div>
                </TableCell>
              </LinkTableRow>
            ))
          )}
        </TableBody>
      </Table>
    </Card>
  );
}
