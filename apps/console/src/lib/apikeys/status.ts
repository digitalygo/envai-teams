import type { ApiKeyMetadata } from './schemas';

export type ApiKeyStatus = 'active' | 'expired' | 'revoked';

export function apiKeyStatus(key: ApiKeyMetadata, now: Date = new Date()): ApiKeyStatus {
  if (key.revoked_at !== null) {
    return 'revoked';
  }
  if (key.expires_at !== null && new Date(key.expires_at).getTime() <= now.getTime()) {
    return 'expired';
  }
  return 'active';
}
