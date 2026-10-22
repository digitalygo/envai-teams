'use client';

import { LoaderCircle } from 'lucide-react';
import type { ReactNode } from 'react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/cn';

type FullStatusProps = {
  message: string;
  tone?: 'neutral' | 'error';
  role?: 'status' | 'alert';
  pending?: boolean;
  action?: {
    label: string;
    onClick: () => void;
  };
  children?: ReactNode;
};

export function FullStatus({
  message,
  tone = 'neutral',
  role = 'status',
  pending = false,
  action,
  children,
}: FullStatusProps) {
  return (
    <div className="flex min-h-dvh items-center justify-center px-4 py-10">
      <div
        role={role}
        className={cn(
          'flex w-full max-w-md flex-col items-start gap-4 rounded-2xl border bg-surface px-6 py-6',
          tone === 'error' ? 'border-danger/40' : 'border-border',
        )}
      >
        {pending && (
          <LoaderCircle aria-hidden="true" className="size-5 animate-spin text-ink-muted" />
        )}
        <p
          className={cn('text-base leading-relaxed', tone === 'error' ? 'text-danger' : 'text-ink')}
        >
          {message}
        </p>
        {children}
        {action !== undefined && (
          <Button variant="secondary" onClick={action.onClick}>
            {action.label}
          </Button>
        )}
      </div>
    </div>
  );
}
