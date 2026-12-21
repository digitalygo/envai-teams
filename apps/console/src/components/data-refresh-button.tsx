'use client';

import { RefreshCw } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/cn';

export function DataRefreshButton({
  label,
  refreshing,
  onRefresh,
}: {
  label: string;
  refreshing: boolean;
  onRefresh: () => void;
}) {
  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      className="size-11 min-w-0 shrink-0 rounded-[6px] border-0 p-0 md:size-8"
      aria-label={label}
      title={label}
      disabled={refreshing}
      onClick={onRefresh}
    >
      <RefreshCw
        aria-hidden="true"
        className={cn('size-4', refreshing && 'motion-safe:animate-spin')}
      />
    </Button>
  );
}
