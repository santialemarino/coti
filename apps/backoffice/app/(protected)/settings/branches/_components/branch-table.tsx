'use client';

import { useState, useTransition } from 'react';
import Link from 'next/link';
import { BuildingIcon, PlusIcon, RotateCcwIcon, XCircleIcon } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';

import {
  Badge,
  Button,
  Callout,
  ConfirmDialog,
  InlineLink,
  RowActionButton,
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableEmptyRow,
  TableHead,
  TableHeader,
  TableRow,
} from '@repo/ui/components';
import { cn } from '@repo/ui/lib';
import { BranchFormDialog } from '@/app/(protected)/settings/branches/_components/branch-form-dialog';
import {
  closeBranch,
  createBranch,
  reopenBranch,
} from '@/app/(protected)/settings/branches/actions';
import type { BranchValues } from '@/app/(protected)/settings/branches/form-schema';
import { LinkTableRow } from '@/components/link-table-row';
import { ROUTES } from '@/config/routes';
import { useApiErrorMessage } from '@/hooks/use-api-error-message';
import type { Branch } from '@/lib/api/branches';

const COLUMN_COUNT = 7;

interface BranchTableProps {
  branches: Branch[];
  gmailStatus?: 'connected' | 'failed';
}

export function BranchTable({ branches, gmailStatus }: BranchTableProps) {
  const t = useTranslations('branches');
  const message = useApiErrorMessage('branches');
  const [creating, setCreating] = useState(false);
  const [closing, setClosing] = useState<Branch | null>(null);
  const [error, setError] = useState<string | null>(null);
  /*
   * One transition per action, never one shared: a shared transition only reports that something
   * is running, so closing a branch would light the dialog that saves one.
   */
  const [saving, startSave] = useTransition();
  const [removing, startRemove] = useTransition();
  const [reopening, startReopen] = useTransition();
  const busy = saving || removing || reopening;
  // The account needs one active branch, so the last one offers no close; the note says why.
  const soleActive = branches.filter((branch) => branch.isActive).length === 1;

  // Editing lives on the branch's own page; the table only opens new ones.
  function onSubmit(values: BranchValues) {
    setError(null);
    startSave(async () => {
      const result = await createBranch(values);
      if (!result.ok) {
        setError(message(result.error));
        return;
      }
      // A confirmation of something just done is transient, so it is a toast; the standing
      // message about what is on screen is the Callout above.
      toast.success(t('created', { name: values.name }));
      setCreating(false);
    });
  }

  function onClose() {
    const target = closing;
    if (!target) return;
    setError(null);
    startRemove(async () => {
      const result = await closeBranch(target.id);
      if (!result.ok) {
        // The dialog closes either way, so the refusal is a toast rather than a note on a dialog
        // that is about to disappear.
        setClosing(null);
        toast.error(message(result.error));
        return;
      }
      toast.success(t('closed', { name: target.name }));
      setClosing(null);
    });
  }

  function onReopen(branch: Branch) {
    setError(null);
    startReopen(async () => {
      const result = await reopenBranch(branch);
      if (!result.ok) {
        setError(message(result.error));
        return;
      }
      toast.success(t('reopened', { name: branch.name }));
    });
  }

  return (
    <div className="flex flex-col gap-y-6">
      {error ? <Callout tone="danger">{error}</Callout> : null}
      {gmailStatus ? (
        <Callout tone={gmailStatus === 'connected' ? 'success' : 'danger'}>
          {t(gmailStatus === 'connected' ? 'gmail.connected' : 'gmail.failed')}
        </Callout>
      ) : null}

      <div className="flex sm:justify-end">
        <Button disabled={busy} onClick={() => setCreating(true)}>
          <PlusIcon aria-hidden="true" />
          {t('add')}
        </Button>
      </div>

      <Table>
        <TableCaption className="sr-only">{t('table.caption')}</TableCaption>
        <TableHeader>
          <TableRow>
            <TableHead kind="text">{t('table.name')}</TableHead>
            <TableHead kind="text">{t('table.address')}</TableHead>
            <TableHead kind="text">{t('table.contact')}</TableHead>
            {/* The short columns hug their content so the text columns keep one line. */}
            <TableHead kind="count" className="w-px min-w-0">
              {t('table.expiry')}
            </TableHead>
            <TableHead kind="count" className="w-px min-w-0">
              {t('billing.pointOfSale')}
            </TableHead>
            <TableHead kind="status" className="w-px min-w-0">
              {t('table.status')}
            </TableHead>
            <TableHead kind="actions" className="w-px min-w-0">
              {t('table.actions')}
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {branches.length === 0 ? (
            <TableEmptyRow
              colSpan={COLUMN_COUNT}
              icon={BuildingIcon}
              title={t('empty.title')}
              description={t('empty.description')}
            />
          ) : (
            branches.map((branch) => (
              <LinkTableRow
                key={branch.id}
                href={branch.isActive ? ROUTES.branchDetail(branch.id) : undefined}
              >
                <TableCell className="whitespace-nowrap text-paragraph-sm-medium text-foreground">
                  {branch.isActive ? (
                    <InlineLink asChild>
                      <Link href={ROUTES.branchDetail(branch.id)}>{branch.name}</Link>
                    </InlineLink>
                  ) : (
                    branch.name
                  )}
                </TableCell>
                <TableCell
                  className={cn('whitespace-nowrap', !branch.address && 'text-foreground-subtle')}
                >
                  {branch.address ?? t('table.noAddress')}
                </TableCell>
                <TableCell className="whitespace-nowrap">
                  {branch.email ?? t('table.noEmail')}
                </TableCell>
                <TableCell kind="count">
                  {t('expiryDays', { count: branch.defaultExpiryDays })}
                </TableCell>
                <TableCell kind="count">{branch.pointOfSale ?? t('billing.unset')}</TableCell>
                <TableCell kind="status">
                  <Badge tone={branch.isActive ? 'success' : 'neutral'}>
                    {t(branch.isActive ? 'status.active' : 'status.closed')}
                  </Badge>
                </TableCell>
                <TableCell kind="actions">
                  <div className="flex justify-center gap-x-1">
                    {branch.isActive && soleActive ? null : branch.isActive ? (
                      <RowActionButton
                        icon={XCircleIcon}
                        label={t('close.action')}
                        tone="danger"
                        disabled={busy}
                        onClick={() => setClosing(branch)}
                      />
                    ) : (
                      <RowActionButton
                        icon={RotateCcwIcon}
                        label={t('reopen.action')}
                        disabled={busy}
                        onClick={() => onReopen(branch)}
                      />
                    )}
                  </div>
                </TableCell>
              </LinkTableRow>
            ))
          )}
        </TableBody>
      </Table>
      {soleActive ? (
        <p className="text-paragraph-xs text-foreground-muted">{t('close.soleActive')}</p>
      ) : null}

      <BranchFormDialog
        open={creating}
        onOpenChange={(open) => !open && !saving && setCreating(false)}
        mode="create"
        branch={null}
        onSubmit={onSubmit}
        pending={saving}
      />

      <ConfirmDialog
        open={closing !== null}
        onOpenChange={(open) => !open && !removing && setClosing(null)}
        entity={closing}
        title={t('close.title')}
        description={(branch: Branch) => t('close.description', { name: branch.name })}
        onConfirm={onClose}
        pending={removing}
        labels={{
          confirm: t('close.confirm'),
          pending: t('close.confirming'),
          cancel: t('cancel'),
        }}
      />
    </div>
  );
}
