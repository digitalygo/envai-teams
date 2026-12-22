export const imageNotificationsReceiptPath = '/api/v1/atp/v3/image-generations/notifications';

export type PlatformWebhookResolution =
  { enabled: true; url: string } | { enabled: false; reason: 'http' | 'disabled' };

export function resolvePlatformWebhook(options?: {
  origin?: string;
  protocol?: string;
  notificationsEnabled?: boolean;
}): PlatformWebhookResolution {
  const notificationsEnabled =
    options?.notificationsEnabled ?? process.env.NEXT_PUBLIC_IMAGE_NOTIFICATIONS_ENABLED === 'true';

  if (!notificationsEnabled) {
    return { enabled: false, reason: 'disabled' };
  }

  const protocol =
    options?.protocol ?? (typeof window !== 'undefined' ? window.location.protocol : '');
  const origin = options?.origin ?? (typeof window !== 'undefined' ? window.location.origin : '');

  if (protocol !== 'https:' || origin === '') {
    return { enabled: false, reason: 'http' };
  }

  try {
    const url = new URL(imageNotificationsReceiptPath, origin);
    if (url.protocol !== 'https:' || url.origin !== origin) {
      return { enabled: false, reason: 'http' };
    }
    return { enabled: true, url: url.toString() };
  } catch {
    return { enabled: false, reason: 'http' };
  }
}
