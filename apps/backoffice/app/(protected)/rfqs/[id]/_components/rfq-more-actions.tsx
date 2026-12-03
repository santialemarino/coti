'use client';

import { ArchiveIcon, EllipsisIcon } from 'lucide-react';
import { useTranslations } from 'next-intl';

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@repo/ui/components';

interface RfqMoreActionsProps {
  onArchive: () => void;
  archiving: boolean;
}

export function RfqMoreActions({ onArchive, archiving }: RfqMoreActionsProps) {
  const t = useTranslations('rfqs.detail.summary');

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="shrink-0"
          aria-label={t('moreActions')}
        >
          <EllipsisIcon aria-hidden="true" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem disabled={archiving} onSelect={onArchive}>
          <ArchiveIcon aria-hidden="true" />
          {t('archive')}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
