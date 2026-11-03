import { invitationTokenSchema } from '@/lib/auth/schemas';

export function parseInvitationToken(fragment: string): string | null {
  const raw = fragment.startsWith('#') ? fragment.slice(1) : fragment;
  if (raw === '') {
    return null;
  }
  const candidate = new URLSearchParams(raw).get('token');
  if (candidate === null) {
    return null;
  }
  const validated = invitationTokenSchema.safeParse(candidate);
  return validated.success ? validated.data : null;
}
