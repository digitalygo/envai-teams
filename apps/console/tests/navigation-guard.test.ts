import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  confirmNavigationLeave,
  guardNavigationClick,
  registerNavigationGuard,
  type NavigationClickEvent,
  type NavigationGuard,
} from '@/lib/tenancy/navigation-guard';

const activeUnregisters: Array<() => void> = [];

function track(unregister: () => void): () => void {
  activeUnregisters.push(unregister);
  return unregister;
}

function clickEvent(overrides: Partial<NavigationClickEvent> = {}): NavigationClickEvent {
  return {
    defaultPrevented: false,
    button: 0,
    metaKey: false,
    ctrlKey: false,
    shiftKey: false,
    altKey: false,
    preventDefault: vi.fn(),
    ...overrides,
  };
}

function rejectingGuard(): NavigationGuard {
  return { pending: false, confirmLeave: () => false };
}

function acceptingGuard(): NavigationGuard {
  return { pending: false, confirmLeave: () => true };
}

afterEach(() => {
  while (activeUnregisters.length > 0) {
    activeUnregisters.pop()?.();
  }
});

describe('registerNavigationGuard', () => {
  it('lets navigation through without registered guards', () => {
    expect(confirmNavigationLeave()).toBe(true);
  });

  it('collects every registered decision and releases guards on unregister', () => {
    const unregisterAccepting = track(registerNavigationGuard(acceptingGuard()));
    expect(confirmNavigationLeave()).toBe(true);

    track(registerNavigationGuard(rejectingGuard()));
    expect(confirmNavigationLeave()).toBe(false);

    unregisterAccepting();
    expect(confirmNavigationLeave()).toBe(false);
  });
});

describe('guardNavigationClick', () => {
  it('lets clean plain clicks through untouched', () => {
    const event = clickEvent();

    guardNavigationClick(event);

    expect(event.preventDefault).not.toHaveBeenCalled();
    expect(confirmNavigationLeave()).toBe(true);
  });

  it('blocks plain clicks while a guard rejects', () => {
    track(registerNavigationGuard(rejectingGuard()));
    const event = clickEvent();

    guardNavigationClick(event);

    expect(event.preventDefault).toHaveBeenCalledTimes(1);
  });

  it('keeps clicks that open elsewhere untouched even while a guard rejects', () => {
    track(registerNavigationGuard(rejectingGuard()));

    for (const overrides of [
      { ctrlKey: true },
      { metaKey: true },
      { shiftKey: true },
      { altKey: true },
      { button: 1 },
      { defaultPrevented: true },
    ]) {
      const event = clickEvent(overrides);
      guardNavigationClick(event);
      expect(event.preventDefault).not.toHaveBeenCalled();
    }
  });

  it('lets plain clicks through when every guard accepts', () => {
    track(registerNavigationGuard(acceptingGuard()));
    track(registerNavigationGuard(acceptingGuard()));
    const event = clickEvent();

    guardNavigationClick(event);

    expect(event.preventDefault).not.toHaveBeenCalled();
  });
});
