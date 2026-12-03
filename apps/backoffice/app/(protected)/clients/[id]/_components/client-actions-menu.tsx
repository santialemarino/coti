'use client';

import { useState } from 'react';
import { EllipsisIcon, MailIcon, MessageCircleIcon, Trash2Icon } from 'lucide-react';
import { useTranslations } from 'next-intl';

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@repo/ui/components';
import { useRfqList } from '@/app/(protected)/rfqs/_components/rfq-list-context';
import { useMenuTooltip } from '@/hooks/use-menu-tooltip';
import { ClientDeleteDialog } from './client-delete-dialog';
import { ClientRegistrationLinkDialog, type RegistrationTarget } from './client-registration-link';

interface ClientActionsMenuProps {
  clientId: string;
  name: string;
  phone: string | null;
  email: string | null;
  canDelete: boolean;
}

export function ClientActionsMenu({
  clientId,
  name,
  phone,
  email,
  canDelete,
}: ClientActionsMenuProps) {
  const t = useTranslations('clients');
  const { activeBranchId } = useRfqList();
  const [target, setTarget] = useState<RegistrationTarget | null>(null);
  const [deleting, setDeleting] = useState(false);
  const menuTooltip = useMenuTooltip();
  const label = t('actions.more', { name });
  if (!phone && !email && !canDelete) return null;

  return (
    <>
      <DropdownMenu {...menuTooltip.menu}>
        <Tooltip {...menuTooltip.tooltip}>
          <TooltipTrigger asChild>
            <DropdownMenuTrigger asChild>
              <Button type="button" variant="ghost" size="icon-sm" aria-label={label}>
                <EllipsisIcon aria-hidden="true" />
              </Button>
            </DropdownMenuTrigger>
          </TooltipTrigger>
          <TooltipContent>{label}</TooltipContent>
        </Tooltip>
        <DropdownMenuContent align="end" {...menuTooltip.content}>
          {phone ? (
            <DropdownMenuItem
              disabled={!activeBranchId}
              onSelect={() => setTarget({ kind: 'WHATSAPP', value: phone })}
            >
              <MessageCircleIcon aria-hidden="true" />
              {t('registration.whatsapp')}
            </DropdownMenuItem>
          ) : null}
          {email ? (
            <DropdownMenuItem
              disabled={!activeBranchId}
              onSelect={() => setTarget({ kind: 'EMAIL', value: email })}
            >
              <MailIcon aria-hidden="true" />
              {t('registration.email')}
            </DropdownMenuItem>
          ) : null}
          {(phone || email) && !activeBranchId ? (
            <DropdownMenuItem disabled>{t('registration.selectBranch')}</DropdownMenuItem>
          ) : null}
          {(phone || email) && canDelete ? <DropdownMenuSeparator /> : null}
          {canDelete ? (
            <DropdownMenuItem tone="danger" onSelect={() => setDeleting(true)}>
              <Trash2Icon aria-hidden="true" />
              {t('delete.title')}
            </DropdownMenuItem>
          ) : null}
        </DropdownMenuContent>
      </DropdownMenu>
      <ClientRegistrationLinkDialog
        clientId={clientId}
        target={target}
        onDismiss={() => setTarget(null)}
      />
      {canDelete ? (
        <ClientDeleteDialog
          clientId={clientId}
          name={name}
          open={deleting}
          onOpenChange={setDeleting}
        />
      ) : null}
    </>
  );
}
