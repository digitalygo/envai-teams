import type { ComponentPropsWithRef } from 'react';
import { cn } from '@/lib/cn';

type SelectProps = ComponentPropsWithRef<'select'>;

export function Select({ className, ...props }: SelectProps) {
  return (
    <select
      className={cn(
        'h-11 w-full rounded-lg border border-field-border bg-surface px-3.5 text-base text-ink',
        'transition-[border-color,box-shadow] duration-150',
        'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page',
        'aria-invalid:border-danger',
        'disabled:cursor-not-allowed disabled:opacity-60',
        className,
      )}
      {...props}
    />
  );
}
