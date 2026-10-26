export type NavigationGuard = {
  pending: boolean;
  confirmLeave: () => boolean;
};

export type NavigationClickEvent = {
  defaultPrevented: boolean;
  button: number;
  metaKey: boolean;
  ctrlKey: boolean;
  shiftKey: boolean;
  altKey: boolean;
  preventDefault: () => void;
};

const registeredGuards = new Set<NavigationGuard>();

export function registerNavigationGuard(guard: NavigationGuard): () => void {
  registeredGuards.add(guard);
  return () => {
    registeredGuards.delete(guard);
  };
}

export function confirmNavigationLeave(): boolean {
  for (const guard of registeredGuards) {
    if (!guard.confirmLeave()) {
      return false;
    }
  }
  return true;
}

export function guardNavigationClick(event: NavigationClickEvent): void {
  const opensOutside =
    event.defaultPrevented ||
    event.button !== 0 ||
    event.metaKey ||
    event.ctrlKey ||
    event.shiftKey ||
    event.altKey;
  if (opensOutside) {
    return;
  }
  if (!confirmNavigationLeave()) {
    event.preventDefault();
  }
}
