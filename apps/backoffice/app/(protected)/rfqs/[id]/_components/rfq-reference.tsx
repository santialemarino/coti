'use client';

import { useId, useState } from 'react';
import { HistoryIcon, MessagesSquareIcon, UserRoundIcon } from 'lucide-react';
import { useTranslations } from 'next-intl';

import { Badge, Card, CardContent, CardHeader, CardTitle, Separator } from '@repo/ui/components';
import type { RfqAttachmentSnapshot } from '@/lib/api/rfq-attachments';
import type { RfqDetailResponse } from '@/lib/api/rfqs';
import { useFormatters } from '@/lib/i18n/formatters';
import { DetailSection } from './detail-section';
import type { DetailState } from './detail-state';
import { RfqConversation } from './rfq-conversation';
import { RfqCustomerSection } from './rfq-customer-section';
import { RfqOriginalRequest } from './rfq-original-request';
import { RfqStatusTimeline } from './rfq-status-timeline';

type ReferenceSection = 'customer' | 'conversation' | 'history';

interface RfqReferenceProps {
  state: DetailState;
  detail: RfqDetailResponse;
  clientProfile?: React.ReactNode;
  initialAttachments?: RfqAttachmentSnapshot | null;
  onChanged: () => Promise<void>;
}

export function RfqReference({
  state,
  detail,
  clientProfile,
  initialAttachments,
  onChanged,
}: RfqReferenceProps) {
  const t = useTranslations('rfqs.detail.sections');
  const tOrder = useTranslations('rfqs');
  const fmt = useFormatters();
  const heading = useId();
  const [touched, setTouched] = useState<Partial<Record<ReferenceSection, boolean>>>({});
  const { quote, conversation, rfq } = detail;
  const rejections = detail.client_actions?.filter((action) => action.type === 'REJECT') ?? [];
  const incoming = conversation
    ? conversation.pending.length +
      conversation.batches.reduce((count, batch) => count + batch.messages.length, 0)
    : 0;

  function toggle(section: ReferenceSection, open: boolean) {
    setTouched((previous) => ({ ...previous, [section]: open }));
  }

  return (
    <Card role="region" aria-labelledby={heading}>
      <CardHeader>
        <CardTitle id={heading}>{t('label')}</CardTitle>
      </CardHeader>
      <CardContent className="divide-y divide-border">
        {state.customerShown ? (
          <DetailSection
            icon={UserRoundIcon}
            title={t('client')}
            summary={rfq.client ?? detail.publicRequest?.name ?? undefined}
            open={touched.customer ?? false}
            onOpenChange={(open) => toggle('customer', open)}
          >
            {clientProfile ?? (
              <RfqCustomerSection
                request={detail.publicRequest ?? undefined}
                phone={detail.inbound_whatsapp_phone}
                email={detail.inbound_email}
              />
            )}
          </DetailSection>
        ) : null}
        {!state.originalOnSurface ? (
          <RfqOriginalRequest
            section
            rfqId={rfq.id}
            branchId={rfq.branch_id}
            status={state.status}
            initialAttachments={initialAttachments}
            text={detail.publicRequest?.originalText || detail.originalText}
          />
        ) : null}
        {state.conversationShown && quote && conversation ? (
          <DetailSection
            icon={MessagesSquareIcon}
            title={t('conversation')}
            summary={t('conversationSummary', { count: incoming })}
            badge={
              rfq.customer_reply ? (
                <Badge tone="brand" size="sm">
                  {t('unread')}
                </Badge>
              ) : null
            }
            open={touched.conversation ?? state.conversationDefault}
            onOpenChange={(open) => toggle('conversation', open)}
          >
            <RfqConversation
              embedded
              quoteId={quote.id}
              branchId={rfq.branch_id}
              conversation={conversation}
              accepted={state.status === 'ACCEPTED'}
              onChanged={onChanged}
            />
          </DetailSection>
        ) : null}
        <DetailSection
          icon={HistoryIcon}
          title={t('history')}
          summary={t('historySummary', { count: detail.deliveries?.length ?? 0 })}
          open={touched.history ?? false}
          onOpenChange={(open) => toggle('history', open)}
        >
          <RfqStatusTimeline embedded detail={detail} />
          {rejections.length ? (
            <div className="flex flex-col gap-y-3 pt-4">
              <Separator />
              <h4 className="text-paragraph-sm-medium">
                {t('rejections', { count: rejections.length })}
              </h4>
              <ul className="flex flex-col gap-y-2">
                {rejections.map((action) => (
                  <li key={action.id} className="flex flex-col gap-y-1">
                    <span className="text-paragraph-xs text-foreground-muted">
                      {action.reopened_at
                        ? tOrder('detail.callouts.rejected.historyReopened', {
                            version: action.version_number,
                            date: fmt.timestamp(action.created_at),
                            reopened: fmt.timestamp(action.reopened_at),
                          })
                        : tOrder('detail.callouts.rejected.history', {
                            version: action.version_number,
                            date: fmt.timestamp(action.created_at),
                          })}
                    </span>
                    <p className="whitespace-pre-wrap wrap-anywhere text-paragraph-sm">
                      {action.comment || tOrder('detail.callouts.rejected.noReason')}
                    </p>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
        </DetailSection>
      </CardContent>
    </Card>
  );
}
