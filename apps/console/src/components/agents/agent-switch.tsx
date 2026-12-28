'use client';

import { cn } from '@/lib/cn';

type AgentSwitchProps = {
  id: string;
  label: string;
  checked: boolean;
  disabled?: boolean;
  descriptionId?: string;
  onCheckedChange: (checked: boolean) => void;
};

export function AgentSwitch({
  id,
  label,
  checked,
  disabled,
  descriptionId,
  onCheckedChange,
}: AgentSwitchProps) {
  return (
    <button
      type="button"
      role="switch"
      id={id}
      aria-checked={checked}
      aria-describedby={descriptionId}
      disabled={disabled}
      onClick={() => onCheckedChange(!checked)}
      className={cn(
        'flex min-h-11 w-full items-center gap-3 rounded-lg px-1 text-left text-sm font-medium text-ink',
        'disabled:cursor-not-allowed disabled:opacity-60',
        'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page',
      )}
    >
      <span
        aria-hidden="true"
        className={cn(
          'flex h-6 w-11 shrink-0 items-center rounded-full border border-border p-0.5 transition-colors duration-150',
          checked ? 'bg-accent-fill' : 'bg-surface-muted',
        )}
      >
        <span
          className={cn(
            'size-5 rounded-full bg-surface shadow-sm transition-transform duration-150',
            checked ? 'translate-x-5' : 'translate-x-0',
          )}
        />
      </span>
      <span className="min-w-0 flex-1 break-words">{label}</span>
    </button>
  );
}
