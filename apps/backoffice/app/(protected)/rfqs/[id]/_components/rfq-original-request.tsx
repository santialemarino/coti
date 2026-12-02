'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import Image from 'next/image';
import { InboxIcon } from 'lucide-react';
import { useTranslations } from 'next-intl';

import {
  AnimatedHeight,
  Button,
  Callout,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  DropdownChevron,
  EmptyState,
  Spinner,
} from '@repo/ui/components';
import { listRfqAttachments, type RfqAttachmentSnapshot } from '@/lib/api/rfq-attachments';
import { ATTACHMENT_LINK_REFRESH_MINUTES } from '@/lib/config';

interface RfqOriginalRequestProps {
  rfqId: string;
  branchId: string;
  text?: string;
  initialAttachments?: RfqAttachmentSnapshot | null;
  defaultOpen?: boolean;
  status?: string;
}
function safeURL(value: string): string | null {
  try {
    const url = new URL(value);
    return ['https:', 'http:'].includes(url.protocol) ? url.toString() : null;
  } catch {
    return null;
  }
}
function RfqOriginalRequestContent({
  rfqId,
  branchId,
  text,
  initialAttachments = null,
  defaultOpen = false,
  status,
}: RfqOriginalRequestProps) {
  const t = useTranslations('rfqs.originalRequest');
  const [loaded, setLoaded] = useState<RfqAttachmentSnapshot | null>(null);
  const [error, setError] = useState(false);
  const [loading, setLoading] = useState(false);
  const [open, setOpen] = useState(defaultOpen);
  const request = useRef(0);
  const pending = useRef(false);
  const audioRetries = useRef(new Set<string>());
  const lastReadStatus = useRef(status);
  const snapshot =
    loaded && (!initialAttachments || loaded.fetchedAt >= initialAttachments.fetchedAt)
      ? loaded
      : initialAttachments;
  const attachments = snapshot?.files ?? [];
  const hasImageGrid = attachments.filter((file) => file.type === 'IMAGE').length > 1;
  const body = text?.trim() ? text : '';

  const load = useCallback(() => {
    if (pending.current) return;
    pending.current = true;
    const current = ++request.current;
    setError(false);
    setLoading(true);
    void listRfqAttachments(rfqId, branchId)
      .then((files) => {
        if (current === request.current) setLoaded({ files, fetchedAt: Date.now() });
      })
      .catch(() => {
        if (current === request.current) setError(true);
      })
      .finally(() => {
        if (current !== request.current) return;
        pending.current = false;
        setLoading(false);
      });
  }, [rfqId, branchId]);

  useEffect(
    () => () => {
      request.current += 1;
      pending.current = false;
    },
    [rfqId, branchId],
  );

  useEffect(() => {
    if (!open) return;
    const changed = status !== lastReadStatus.current;
    lastReadStatus.current = status;
    if ((!snapshot && !error) || changed) load();
  }, [error, load, open, snapshot, status]);

  function handleOpenChange(next: boolean) {
    setOpen(next);
    if (
      next &&
      (!snapshot || Date.now() - snapshot.fetchedAt >= ATTACHMENT_LINK_REFRESH_MINUTES * 60_000)
    )
      load();
  }

  function handleAudioError(id: string) {
    if (audioRetries.current.has(id)) return;
    audioRetries.current.add(id);
    load();
  }

  return (
    <Card>
      <Collapsible open={open} onOpenChange={handleOpenChange}>
        <CardHeader>
          <CollapsibleTrigger className="group/panel flex w-full items-center gap-x-2 rounded-md outline-none transition-colors duration-200 ease-out-soft hover:text-primary focus-visible:text-primary">
            <InboxIcon aria-hidden="true" className="size-4 text-foreground-muted" />
            <CardTitle>{t('title')}</CardTitle>
            {loading && snapshot ? <Spinner size="xs" label={t('refreshing')} /> : null}
            <DropdownChevron className="ml-auto group-data-[state=open]/panel:rotate-180" />
          </CollapsibleTrigger>
        </CardHeader>
        <CollapsibleContent>
          <AnimatedHeight
            trigger={snapshot ? `ready-${attachments.length}` : error ? 'error' : 'pending'}
          >
            <CardContent className="flex flex-col pt-4 gap-y-4" aria-busy={loading}>
              {body ? (
                <p className="whitespace-pre-wrap break-words text-paragraph-sm">{body}</p>
              ) : null}
              {error ? (
                <Callout
                  tone="danger"
                  action={
                    <Button variant="outline" size="sm" onClick={load}>
                      {t('retry')}
                    </Button>
                  }
                >
                  {t('error')}
                </Callout>
              ) : null}
              {snapshot && !error && !body && !attachments.length ? (
                <EmptyState icon={InboxIcon} size="inline" title={t('unavailable')} />
              ) : null}
              <div className="grid gap-3 sm:grid-cols-2">
                {attachments.map((attachment) => {
                  const url = safeURL(attachment.url);
                  const name = attachment.name || t('unnamed');
                  return (
                    <div
                      key={attachment.id}
                      className={
                        hasImageGrid && attachment.type === 'IMAGE'
                          ? 'flex min-w-0 flex-col gap-y-3'
                          : 'flex min-w-0 flex-col gap-y-3 sm:col-span-2'
                      }
                    >
                      <div className="flex items-center justify-between gap-x-2">
                        <span className="min-w-0 text-paragraph-sm wrap-anywhere">{name}</span>
                        {url ? (
                          <Button asChild variant="outline" size="sm">
                            <a href={url} target="_blank" rel="noopener noreferrer">
                              {t('download')}
                            </a>
                          </Button>
                        ) : null}
                      </div>
                      {attachment.status === 'FAILED' ? (
                        <p className="text-paragraph-sm text-danger-foreground">
                          {t('manualReview')}
                        </p>
                      ) : null}
                      {url && attachment.type === 'IMAGE' ? (
                        <a
                          href={url}
                          target="_blank"
                          rel="noopener noreferrer"
                          className="rounded-lg outline-none focus-visible:ring-3 focus-visible:ring-ring/45"
                        >
                          <Image
                            src={url}
                            alt={name}
                            width={1200}
                            height={900}
                            unoptimized
                            className="h-64 w-full rounded-lg bg-sunken object-contain"
                          />
                        </a>
                      ) : null}
                      {url && attachment.type === 'AUDIO' ? (
                        <audio
                          src={url}
                          controls
                          preload="none"
                          className="h-12 w-full"
                          aria-label={name}
                          onError={() => handleAudioError(attachment.id)}
                        />
                      ) : null}
                    </div>
                  );
                })}
              </div>
            </CardContent>
          </AnimatedHeight>
        </CollapsibleContent>
      </Collapsible>
    </Card>
  );
}

export function RfqOriginalRequest(props: RfqOriginalRequestProps) {
  return <RfqOriginalRequestContent key={`${props.rfqId}:${props.branchId}`} {...props} />;
}
