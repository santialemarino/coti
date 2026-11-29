'use client';

import { useState, useTransition } from 'react';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import {
  Badge,
  Button,
  Callout,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  PendingButton,
} from '@repo/ui/components';
import { BranchEmailDialog } from '@/app/(protected)/settings/branches/[branchId]/channels/_components/branch-email-dialog';
import { ChannelHealthSignals } from '@/app/(protected)/settings/branches/[branchId]/channels/_components/channel-health-signals';
import { updateBranch } from '@/app/(protected)/settings/branches/actions';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import type { ChannelHealth } from '@/lib/api/branch-channels';
import type { Branch } from '@/lib/api/branches';
import { errorCodeOf } from '@/lib/api/errors';
import { startGmailAuthorization } from '@/lib/api/gmail';
import { useFormatters } from '@/lib/i18n/formatters';
import { isTestMailbox } from '@/lib/utils/mailbox';

interface BranchEmailSettingsProps {
  branch: Branch;
  // The health of the branch's mailbox channel; null when the branch has none yet.
  health: ChannelHealth | null;
}

export function BranchEmailSettings({ branch, health }: BranchEmailSettingsProps) {
  const t = useTranslations('branchChannels');
  const branchCopy = useTranslations('branches');
  const message = useApiErrorMessage('branches');
  const gmailMessage = useApiErrorMessage('branches.gmail');
  const [editing, setEditing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saving, startSave] = useTransition();
  const [connecting, startConnect] = useTransition();
  const fmt = useFormatters();
  const testMailbox = branch.email ? isTestMailbox(branch.email) : false;
  const busy = saving || connecting;
  const connected = !!branch.email && !!health?.gmailConnectedAt;
  const canConnect = !!branch.email && !testMailbox;
  const state = connected ? 'connected' : branch.email ? 'notConnected' : 'missing';

  function onSubmit(email: string) {
    setError(null);
    startSave(async () => {
      try {
        const result = await updateBranch(branch.id, {
          name: branch.name,
          address: branch.address ?? '',
          email,
          defaultExpiryDays: String(branch.defaultExpiryDays),
        });
        if (!result.ok) {
          setError(message(result.error));
          return;
        }
        toast.success(branchCopy('emailEdit.saved'));
        setEditing(false);
      } catch {
        setError(message('UNREACHABLE'));
      }
    });
  }

  function onConnect() {
    const address = branch.email;
    if (!address) return;
    setError(null);
    startConnect(async () => {
      try {
        window.location.assign(await startGmailAuthorization(branch.id, address));
      } catch (error) {
        setError(gmailMessage(errorCodeOf(error)));
      }
    });
  }

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
          <CardTitle>
            <h3>{t('email')}</h3>
          </CardTitle>
          <Badge tone={connected ? 'success' : 'warning'} size="sm" dot>
            {t(`status.${state}`)}
          </Badge>
        </div>
        <CardDescription>{t('emailDescription')}</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col items-start gap-y-4">
        <p className="text-paragraph-sm-medium text-foreground wrap-anywhere">
          {branch.email ?? t('noEmail')}
        </p>
        {connected && health ? (
          <>
            <p className="text-paragraph-sm text-success-foreground" role="status">
              {health.gmailLastSyncedAt
                ? t('gmailConnected', { when: fmt.timestamp(health.gmailLastSyncedAt) })
                : t(health.gmailInitialSyncPending ? 'gmailSyncing' : 'gmailNotSynced')}
            </p>
            <ChannelHealthSignals health={health} />
          </>
        ) : (
          <>
            {testMailbox ? null : <Callout tone="info">{t('workspaceNotice')}</Callout>}
            <p className="text-paragraph-sm text-foreground-muted">
              {t(branch.email ? 'gmailHint' : 'emailRequired')}
            </p>
          </>
        )}
        {testMailbox ? <Callout tone="warning">{t('testMailbox')}</Callout> : null}
        {error && !editing ? <Callout tone="danger">{error}</Callout> : null}
        <div className="flex flex-wrap gap-x-3 gap-y-3">
          {canConnect && !connected ? (
            <PendingButton
              pending={connecting}
              disabled={saving}
              pendingLabel={t('connecting')}
              onClick={onConnect}
            >
              {t('connectGmail')}
            </PendingButton>
          ) : null}
          <Button
            variant={canConnect ? 'outline' : 'default'}
            disabled={busy}
            onClick={() => {
              setError(null);
              setEditing(true);
            }}
          >
            {t(branch.email ? 'editEmail' : 'addEmail')}
          </Button>
          {canConnect && connected ? (
            <PendingButton
              variant="ghost"
              pending={connecting}
              disabled={saving}
              pendingLabel={t('connecting')}
              onClick={onConnect}
            >
              {t('reauthorizeGmail')}
            </PendingButton>
          ) : null}
        </div>
      </CardContent>
      <BranchEmailDialog
        open={editing}
        onOpenChange={(next) => !saving && setEditing(next)}
        email={branch.email}
        onSubmit={onSubmit}
        pending={saving}
        error={error}
      />
    </Card>
  );
}
