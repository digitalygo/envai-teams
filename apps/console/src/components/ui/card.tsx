import type { ComponentPropsWithRef } from 'react';
import { cn } from '@/lib/cn';

type CardProps = ComponentPropsWithRef<'div'>;

export function Card({ className, ...props }: CardProps) {
  return (
    <div
      className={cn(
        'rounded-2xl border border-border bg-surface shadow-[0_1px_2px_rgba(35,37,29,0.06)]',
        className,
      )}
      {...props}
    />
  );
}

export function CardHeader({ className, ...props }: CardProps) {
  return (
    <div
      className={cn('flex flex-col gap-1.5 border-b border-border px-6 py-5', className)}
      {...props}
    />
  );
}

export function CardTitle({ className, ...props }: ComponentPropsWithRef<'h2'>) {
  return <h2 className={cn('text-lg font-semibold leading-snug', className)} {...props} />;
}

export function CardContent({ className, ...props }: CardProps) {
  return <div className={cn('px-6 py-5', className)} {...props} />;
}
