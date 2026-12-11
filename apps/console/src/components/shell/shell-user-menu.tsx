'use client';

import Link from 'next/link';
import { ChevronDown } from 'lucide-react';
import {
  useEffect,
  useId,
  useRef,
  useState,
  type KeyboardEvent,
  type MouseEvent,
  type ReactNode,
} from 'react';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import { cn } from '@/lib/cn';

export type ShellUserMenuItem =
  | {
      kind: 'link';
      id: string;
      label: string;
      href: string;
      icon?: ReactNode;
    }
  | {
      kind: 'button';
      id: string;
      label: string;
      icon?: ReactNode;
      disabled?: boolean;
      busy?: boolean;
      onActivate?: () => void;
    };

type ShellUserMenuProps = {
  label: string;
  resetKey: string;
  children: ReactNode;
  items: readonly ShellUserMenuItem[];
};

const focusableSelector = 'a[href], button, input, select, textarea, [tabindex]';

function focusableAfterMenu(menu: HTMLElement): HTMLElement | null {
  const focusables = Array.from(document.querySelectorAll<HTMLElement>(focusableSelector)).filter(
    (element) =>
      element.tabIndex >= 0 && !element.hasAttribute('disabled') && !menu.contains(element),
  );
  return (
    focusables.find((element) =>
      Boolean(menu.compareDocumentPosition(element) & Node.DOCUMENT_POSITION_FOLLOWING),
    ) ?? null
  );
}

const itemClassName = cn(
  'flex min-h-11 w-full min-w-0 items-center gap-2 rounded-lg px-2 py-2 text-sm font-normal transition-colors duration-150',
  'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface',
  'disabled:cursor-not-allowed disabled:opacity-50',
);

function ShellUserMenuPopup({ label, children, items }: Omit<ShellUserMenuProps, 'resetKey'>) {
  const [open, setOpen] = useState(false);
  const [activeIndex, setActiveIndex] = useState(0);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const itemRefs = useRef<(HTMLElement | null)[]>([]);
  const menuId = useId();

  useEffect(() => {
    if (!open) {
      return;
    }
    function handlePointerDown(event: PointerEvent) {
      const target = event.target;
      if (!(target instanceof Node)) {
        return;
      }
      if (menuRef.current?.contains(target) || triggerRef.current?.contains(target)) {
        return;
      }
      setOpen(false);
    }
    document.addEventListener('pointerdown', handlePointerDown);
    return () => {
      document.removeEventListener('pointerdown', handlePointerDown);
    };
  }, [open]);

  useEffect(() => {
    if (open) {
      itemRefs.current[activeIndex]?.focus();
    }
  }, [open, activeIndex]);

  function closeMenu(refocusTrigger: boolean) {
    setOpen(false);
    if (refocusTrigger) {
      triggerRef.current?.focus();
    }
  }

  function handleMenuKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    if (items.length === 0) {
      return;
    }
    switch (event.key) {
      case 'ArrowDown':
        event.preventDefault();
        setActiveIndex((index) => (index + 1) % items.length);
        break;
      case 'ArrowUp':
        event.preventDefault();
        setActiveIndex((index) => (index - 1 + items.length) % items.length);
        break;
      case 'Home':
        event.preventDefault();
        setActiveIndex(0);
        break;
      case 'End':
        event.preventDefault();
        setActiveIndex(items.length - 1);
        break;
      case 'Escape':
        event.preventDefault();
        closeMenu(true);
        break;
      case 'Tab': {
        const nextFocus = event.shiftKey
          ? triggerRef.current
          : focusableAfterMenu(event.currentTarget);
        event.preventDefault();
        closeMenu(false);
        nextFocus?.focus();
        break;
      }
    }
  }

  function handleLinkClick(event: MouseEvent<HTMLAnchorElement>) {
    guardNavigationClick(event);
    closeMenu(false);
  }

  return (
    <div className="relative min-w-0">
      <button
        ref={triggerRef}
        type="button"
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? menuId : undefined}
        onClick={() => setOpen((value) => !value)}
        className={cn(
          'flex min-h-11 w-full min-w-0 items-center gap-2 rounded-lg px-1 py-1 text-left transition-colors duration-150',
          'hover:bg-surface-muted',
          'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface',
        )}
      >
        {children}
        <ChevronDown
          aria-hidden="true"
          strokeWidth={1.5}
          className={cn(
            'ml-auto size-4 shrink-0 text-ink-muted transition-transform duration-150',
            open && 'rotate-180',
          )}
        />
      </button>
      {open && (
        <div
          ref={menuRef}
          id={menuId}
          role="menu"
          aria-label={label}
          aria-orientation="vertical"
          onKeyDown={handleMenuKeyDown}
          className="absolute bottom-full left-0 z-20 mb-2 w-full min-w-0 rounded-lg border border-border bg-surface p-1 shadow-lg"
        >
          {items.map((item, index) => {
            const focused = index === activeIndex;
            if (item.kind === 'link') {
              return (
                <Link
                  key={item.id}
                  ref={(node) => {
                    itemRefs.current[index] = node;
                  }}
                  href={item.href}
                  role="menuitem"
                  tabIndex={focused ? 0 : -1}
                  onFocus={() => setActiveIndex(index)}
                  onClick={handleLinkClick}
                  className={cn(
                    itemClassName,
                    'text-ink-muted hover:bg-surface-muted hover:text-ink',
                  )}
                >
                  {item.icon}
                  <span className="min-w-0 truncate">{item.label}</span>
                </Link>
              );
            }
            return (
              <button
                key={item.id}
                ref={(node) => {
                  itemRefs.current[index] = node;
                }}
                type="button"
                role="menuitem"
                tabIndex={focused ? 0 : -1}
                disabled={item.disabled}
                aria-busy={item.busy}
                onFocus={() => setActiveIndex(index)}
                onClick={item.onActivate}
                className={cn(itemClassName, 'text-ink hover:bg-surface-muted')}
              >
                {item.icon}
                <span className="min-w-0 truncate">{item.label}</span>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

export function ShellUserMenu({ label, resetKey, children, items }: ShellUserMenuProps) {
  return (
    <ShellUserMenuPopup key={resetKey} label={label} items={items}>
      {children}
    </ShellUserMenuPopup>
  );
}
