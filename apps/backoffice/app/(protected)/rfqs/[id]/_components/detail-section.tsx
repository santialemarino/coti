'use client';

import type { LucideIcon } from 'lucide-react';

import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  DropdownChevron,
} from '@repo/ui/components';

interface DetailSectionProps {
  icon: LucideIcon;
  title: string;
  summary?: string;
  badge?: React.ReactNode;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  children: React.ReactNode;
}

export function DetailSection({
  icon: Icon,
  title,
  summary,
  badge,
  open,
  onOpenChange,
  children,
}: DetailSectionProps) {
  return (
    <Collapsible open={open} onOpenChange={onOpenChange}>
      <CollapsibleTrigger className="group/panel flex w-full min-w-0 items-center px-3 py-2 gap-x-2 rounded-md outline-none transition-colors duration-200 ease-out-soft hover:text-primary active:text-primary focus-visible:text-primary text-paragraph-sm-medium">
        <Icon aria-hidden="true" className="size-4 shrink-0 text-foreground-muted" />
        <span className="shrink-0">{title}</span>
        {summary ? (
          <span
            className="min-w-0 truncate text-paragraph-xs text-foreground-muted"
            aria-hidden="true"
          >
            {summary}
          </span>
        ) : null}
        {badge}
        <DropdownChevron className="ml-auto shrink-0 group-data-[state=open]/panel:rotate-180" />
      </CollapsibleTrigger>
      <CollapsibleContent>
        <div className="px-3 pt-2 pb-4">{children}</div>
      </CollapsibleContent>
    </Collapsible>
  );
}
