'use client';

import { CheckCircle2, CircleAlert, X } from 'lucide-react';
import { useTranslations } from 'next-intl';
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { createPortal } from 'react-dom';
import { Button } from '@/components/ui/button';
import type { ApiError } from '@/lib/api/errors';
import { cn } from '@/lib/cn';

type Outcome = {
  kind: 'success' | 'error';
  message: string;
  title?: string;
  reload?: () => void;
  route: string | null;
  source: string | null;
  restoreFocus: HTMLElement | null;
  dialogHost: HTMLElement | null;
};

function keyFor(href: string) {
  const url = new URL(href, 'http://localhost');
  const pathname = url.pathname.replace(/^\/console(?=\/|$)/, '').replace(/\/$/, '') || '/';
  url.searchParams.sort();
  return `${pathname}?${url.searchParams.toString()}`;
}

type Show = (
  kind: Outcome['kind'],
  message: string,
  href?: string,
  title?: string,
  reload?: () => void,
) => void;

type Clear = (options?: { reserveSpace: boolean }) => void;

const Context = createContext<{ show: Show; clear: Clear } | null>(null);

export function SaveOutcomeProvider({ children, route }: { children: ReactNode; route?: string }) {
  const t = useTranslations('common.actions');
  const [outcome, setOutcome] = useState<Outcome | null>(null);
  const previousControl = useRef<HTMLElement | null>(null);
  const region = useRef<HTMLDivElement>(null);
  const [reservation, setReservation] = useState<{ route: string | null; height: number } | null>(
    null,
  );
  const routeKey = route === undefined ? null : keyFor(route);
  const show = useCallback<Show>(
    (kind, message, href, title, reload) => {
      const source = routeKey;
      const active = document.activeElement;
      const restoreFocus =
        previousControl.current ?? (active instanceof HTMLElement ? active : null);
      const dialogHost =
        restoreFocus
          ?.closest('dialog[open]')
          ?.querySelector<HTMLElement>('[data-save-outcome-dialog]') ?? null;
      setOutcome({
        kind,
        message,
        title,
        reload,
        source,
        route: href === undefined || source === null ? source : keyFor(href),
        restoreFocus,
        dialogHost,
      });
    },
    [routeKey],
  );
  const clear = useCallback<Clear>(
    (options) => {
      const active = document.activeElement;
      previousControl.current =
        active instanceof HTMLElement && active !== document.body ? active : null;
      const banner = region.current;
      setReservation(
        options?.reserveSpace && banner?.hasAttribute('data-save-outcome')
          ? { route: routeKey, height: banner.getBoundingClientRect().height }
          : null,
      );
      setOutcome(null);
    },
    [routeKey],
  );
  const controls = useMemo(() => ({ show, clear }), [show, clear]);
  const visible = outcome !== null && routeKey === outcome.route ? outcome : null;
  const success = visible?.kind === 'success';
  const minHeight = reservation?.route === routeKey ? reservation.height : undefined;

  useEffect(() => {
    const frame = requestAnimationFrame(() => {
      setReservation((current) => (current?.route === routeKey ? current : null));
      setOutcome((current) => {
        if (current === null) return current;
        if (routeKey === current.route) {
          return current.source === current.route ? current : { ...current, source: current.route };
        }
        return routeKey === current.source ? current : null;
      });
    });
    return () => cancelAnimationFrame(frame);
  }, [routeKey]);

  const notice = (
    <div
      ref={region}
      style={{ minHeight }}
      data-save-outcome-region
      data-save-outcome={visible?.kind}
      className={cn(
        visible === null
          ? !minHeight && 'sr-only'
          : cn(
              'sticky z-20 flex min-w-0 flex-wrap items-center gap-2 rounded-xl border px-3 py-1 sm:gap-3 sm:px-4',
              visible.dialogHost ? 'top-0 mb-4' : 'top-20',
            ),
        visible !== null &&
          (success
            ? 'border-success/35 bg-success-soft text-success'
            : 'border-danger/40 bg-[color-mix(in_srgb,var(--color-danger)_8%,var(--color-surface))] text-danger'),
      )}
    >
      {visible !== null &&
        (success ? (
          <CheckCircle2 aria-hidden="true" className="size-5 shrink-0" />
        ) : (
          <CircleAlert aria-hidden="true" className="size-5 shrink-0" />
        ))}
      <p
        role={success ? 'status' : undefined}
        aria-live="polite"
        aria-atomic="true"
        className={cn('min-w-0 flex-1 text-sm font-semibold text-ink', !success && 'sr-only')}
      >
        {success ? visible?.message : ''}
      </p>
      <div
        role={visible?.kind === 'error' ? 'alert' : undefined}
        aria-live="assertive"
        aria-atomic="true"
        className={cn('min-w-0 flex-1 text-sm text-ink', success && 'sr-only')}
      >
        {visible?.kind === 'error' && (
          <>
            {visible.title && <p className="font-semibold">{visible.title}</p>}
            <p className={visible.title ? 'mt-0.5' : 'font-semibold'}>{visible.message}</p>
          </>
        )}
      </div>
      {visible?.reload && (
        <Button
          variant="ghost"
          className="shrink-0 text-danger"
          onClick={() => {
            clear();
            visible.reload?.();
          }}
        >
          {t('retry')}
        </Button>
      )}
      {visible !== null && (
        <Button
          variant="ghost"
          className={cn(
            'size-11 shrink-0 px-0',
            success ? 'text-success hover:bg-success/10' : 'text-danger hover:bg-danger/10',
          )}
          aria-label={t(success ? 'dismissSaveConfirmation' : 'dismissSaveError')}
          onClick={() => {
            clear();
            const target = visible.restoreFocus;
            if (
              target !== null &&
              target !== document.body &&
              target.isConnected &&
              target.closest('dialog:not([open])') === null
            ) {
              target.focus({ preventScroll: true });
            } else {
              document.getElementById('console-content')?.focus({ preventScroll: true });
            }
          }}
        >
          <X aria-hidden="true" className="size-4" />
        </Button>
      )}
    </div>
  );
  return (
    <Context.Provider value={controls}>
      {visible?.dialogHost?.isConnected ? createPortal(notice, visible.dialogHost) : notice}
      {children}
    </Context.Provider>
  );
}

export function useSaveOutcome() {
  const controls = useContext(Context);
  const t = useTranslations('common');
  return {
    clear: controls?.clear,
    success: (message: string, href?: string) => controls?.show('success', message, href),
    invalid: (message?: string) => controls?.show('error', message ?? t('errors.saveValidation')),
    failure: (error: ApiError, message?: string, title?: string, reload?: () => void) => {
      const byKind: Record<ApiError['kind'], string> = {
        unauthenticated: t('errors.unauthenticated'),
        emailNotVerified: t('errors.emailNotVerified'),
        forbidden: t('errors.forbidden'),
        notFound: t('errors.notFound'),
        conflict: t('errors.conflict'),
        csrf: t('errors.csrf'),
        validation: `${t('errors.titles.validation')}. ${t('errors.saveValidation')}`,
        unavailable: t('errors.unavailable'),
        rateLimit: t('errors.rateLimit'),
        network: t('errors.network'),
        server: t('errors.server'),
      };
      controls?.show('error', message ?? byKind[error.kind], undefined, title, reload);
    },
  };
}

export function saveOutcomeHref(overrides: Record<string, string>) {
  const url = new URL(window.location.href);
  for (const [name, value] of Object.entries(overrides)) url.searchParams.set(name, value);
  return url.href;
}

export function focusInvalidSaveField(id: string) {
  function next(attempts: number) {
    requestAnimationFrame(() => {
      const field = document.getElementById(id);
      if (field === null || field.matches(':disabled')) {
        if (attempts > 0) next(attempts - 1);
        return;
      }
      field.focus({ preventScroll: true });
      const rect = field.getBoundingClientRect();
      if (rect.height === 0) return;
      const header = document.querySelector('[data-management-header]')?.getBoundingClientRect();
      const banner = document.querySelector('[data-save-outcome]')?.getBoundingClientRect();
      const footer = document.querySelector('[data-editor-action-bar]')?.getBoundingClientRect();
      const top = Math.max(0, header?.bottom ?? 0, banner?.bottom ?? 0) + 12;
      const bottom = Math.min(window.innerHeight, footer?.top ?? window.innerHeight) - 12;
      if (rect.top < top || rect.bottom > bottom) {
        const center = rect.height < bottom - top ? (bottom - top - rect.height) / 2 : 0;
        window.scrollBy({ top: rect.top - top - center, behavior: 'instant' });
      }
    });
  }
  next(3);
}
