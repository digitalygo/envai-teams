import { createHash, createHmac } from 'node:crypto';

export const verificationEmail = 'ada@example.com';

export const verificationUserId = 'usr_01j5abcdefghjkmnpqrstvwxyz';

export const verificationExpires = '1893456000';

export const verificationEmailHash = createHash('sha1').update(verificationEmail).digest('hex');

const verificationSignatureKey = 'envai-console-verification-contract-key';

export function verificationSignatureFor(unsignedUrl: string): string {
  return createHmac('sha256', verificationSignatureKey).update(unsignedUrl).digest('hex');
}

export function unsignedVerificationUrl(origin: string): string {
  return `${origin}/api/v1/auth/email/verify/${verificationUserId}/${verificationEmailHash}?expires=${verificationExpires}`;
}

export function signedVerificationUrl(origin: string): string {
  const unsignedUrl = unsignedVerificationUrl(origin);
  return `${unsignedUrl}&signature=${verificationSignatureFor(unsignedUrl)}`;
}
