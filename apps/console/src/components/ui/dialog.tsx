'use client';

import { useEffect, useId, useRef, type ReactNode } from 'react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/cn';

export type DialogProps = {
  open: boolean;
  title: string;
  description?: string;
  children?: ReactNode;
  onClose: () => void;
  dismissible?: boolean;
  className?: string;
};

const focusableSelector = [
  'button:not([disabled])',
  'input:not([disabled])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  'a[href]',
  '[tabindex]:not([tabindex="-1"])',
].join(', ');

function isTabbable(element: HTMLElement): boolean {
  if (element.tabIndex < 0) {
    return false;
  }
  if (element.closest('[hidden]') !== null) {
    return false;
  }
  if (element.closest('fieldset[disabled]') !== null) {
    return false;
  }
  if (element instanceof HTMLInputElement && element.type === 'hidden') {
    return false;
  }
  if (window.getComputedStyle(element).visibility === 'hidden') {
    return false;
  }
  for (let node: HTMLElement | null = element; node !== null; node = node.parentElement) {
    if (window.getComputedStyle(node).display === 'none') {
      return false;
    }
  }
  return true;
}

function tabbableElements(container: HTMLElement): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>(focusableSelector)).filter(isTabbable);
}

export function Dialog({
  open,
  title,
  description,
  children,
  onClose,
  dismissible = true,
  className,
}: DialogProps) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const descriptionId = useId();

  useEffect(() => {
    const dialog = dialogRef.current;
    if (dialog === null || !open) {
      return;
    }
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    if (typeof dialog.showModal === 'function') {
      if (!dialog.open) {
        dialog.showModal();
      }
    } else {
      dialog.open = true;
    }
    const firstFocusable = tabbableElements(dialog)[0];
    (firstFocusable ?? dialog).focus();
    return () => {
      if (typeof dialog.close === 'function') {
        if (dialog.open) {
          dialog.close();
        }
      } else {
        dialog.open = false;
      }
      if (opener !== null && opener.isConnected) {
        opener.focus();
      }
    };
  }, [open]);

  return (
    <dialog
      ref={dialogRef}
      tabIndex={-1}
      aria-labelledby={titleId}
      aria-describedby={description === undefined ? undefined : descriptionId}
      onCancel={(event) => {
        event.preventDefault();
        if (dismissible) {
          onClose();
        }
      }}
      onKeyDown={(event) => {
        if (event.key !== 'Tab') {
          return;
        }
        const dialog = dialogRef.current;
        if (dialog === null) {
          return;
        }
        const tabbables = tabbableElements(dialog);
        const first = tabbables[0];
        const last = tabbables[tabbables.length - 1];
        if (first === undefined || last === undefined) {
          event.preventDefault();
          dialog.focus();
          return;
        }
        const active = document.activeElement;
        const activeInside = active instanceof HTMLElement && dialog.contains(active);
        if (event.shiftKey) {
          if (!activeInside || active === first) {
            event.preventDefault();
            last.focus();
          }
        } else if (!activeInside || active === last) {
          event.preventDefault();
          first.focus();
        }
      }}
      onClick={(event) => {
        const dialog = dialogRef.current;
        if (dialog === null || event.target !== dialog || !dismissible) {
          return;
        }
        const bounds = dialog.getBoundingClientRect();
        const outside =
          event.clientX < bounds.left ||
          event.clientX > bounds.right ||
          event.clientY < bounds.top ||
          event.clientY > bounds.bottom;
        if (outside) {
          onClose();
        }
      }}
      className={cn(
        'm-auto max-h-[calc(100dvh_-_2rem_-_env(safe-area-inset-top)_-_env(safe-area-inset-bottom))] w-[min(28rem,calc(100%_-_2rem_-_env(safe-area-inset-left)_-_env(safe-area-inset-right)))] overflow-y-auto overscroll-contain rounded-lg border border-border bg-surface p-0 text-ink shadow-lg backdrop:bg-backdrop/60',
        className,
      )}
    >
      {open && (
        <div className="flex flex-col gap-4 p-6">
          <h2 id={titleId} className="text-lg font-semibold leading-snug">
            {title}
          </h2>
          {description !== undefined && (
            <p id={descriptionId} className="text-base leading-relaxed text-ink-muted">
              {description}
            </p>
          )}
          {children}
        </div>
      )}
    </dialog>
  );
}

export type ConfirmDialogProps = {
  open: boolean;
  title: string;
  description?: string;
  confirmLabel: string;
  cancelLabel: string;
  onConfirm: () => void;
  onCancel: () => void;
};

export function ConfirmDialog({
  open,
  title,
  description,
  confirmLabel,
  cancelLabel,
  onConfirm,
  onCancel,
}: ConfirmDialogProps) {
  return (
    <Dialog open={open} title={title} description={description} onClose={onCancel}>
      <div className="flex flex-wrap justify-end gap-3">
        <Button variant="secondary" onClick={onCancel}>
          {cancelLabel}
        </Button>
        <Button variant="danger" onClick={onConfirm}>
          {confirmLabel}
        </Button>
      </div>
    </Dialog>
  );
}
