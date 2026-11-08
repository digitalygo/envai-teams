import type { ComponentPropsWithRef } from 'react';
import { cn } from '@/lib/cn';

type InputProps = ComponentPropsWithRef<'input'>;

export function Input({ className, ...props }: InputProps) {
  return (
    <input
      className={cn(
        'h-11 w-full rounded-lg border border-field-border bg-surface px-3.5 text-base text-ink',
        'placeholder:text-ink-muted',
        'transition-[border-color,box-shadow] duration-150',
        'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page',
        'aria-invalid:border-danger',
        className,
      )}
      {...props}
    />
  );
}
