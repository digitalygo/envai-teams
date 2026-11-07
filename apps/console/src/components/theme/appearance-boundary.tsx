'use client';

import { useLayoutEffect } from 'react';
import { usePathname } from 'next/navigation';
import {
  appearanceDocumentAttribute,
  appearanceForPath,
  currentAppearancePreference,
} from '@/lib/theme/appearance';
import {
  readSystemAppearance,
  useAppearancePreference,
  useSystemAppearance,
} from '@/lib/theme/use-appearance';

export function AppearanceBoundary() {
  const pathname = usePathname();
  const preference = useAppearancePreference();
  const system = useSystemAppearance();

  useLayoutEffect(() => {
    const appearance = appearanceForPath(
      pathname,
      currentAppearancePreference(),
      readSystemAppearance(),
    );
    document.documentElement.setAttribute(appearanceDocumentAttribute, appearance);
  }, [pathname, preference, system]);

  return null;
}
