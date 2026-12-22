import type { ReactNode } from 'react';

export function EditorActionBar({
  busy,
  feedback,
  children,
}: {
  busy: boolean;
  feedback: ReactNode;
  children: ReactNode;
}) {
  return (
    <div
      data-editor-action-bar=""
      className="sticky bottom-0 z-10 rounded-t-xl border border-border bg-surface px-3 pt-2 pb-[max(0.5rem,env(safe-area-inset-bottom))] shadow-[0_-8px_24px_#0001] sm:px-4"
    >
      {feedback && (
        <div className="mb-2 flex max-h-[34dvh] flex-col gap-2 overflow-y-auto break-words">
          {feedback}
        </div>
      )}
      <div
        aria-busy={busy}
        className="flex flex-wrap items-center gap-2 [&>button]:h-auto [&>button]:min-h-11 [&>button]:px-3 [&>button]:py-1.5 [&>button]:text-sm"
      >
        {children}
      </div>
    </div>
  );
}
