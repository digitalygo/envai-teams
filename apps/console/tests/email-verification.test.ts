import { createHash } from 'node:crypto';
import { describe, expect, it } from 'vitest';
import {
  parseVerificationFragment,
  resolveVerificationTarget,
  verificationUrlIsAllowed,
} from '@/lib/auth/email-verification';
import {
  unsignedVerificationUrl,
  verificationEmailHash as fileHash,
  verificationExpires,
  verificationSignatureFor,
  verificationUserId as userId,
} from './email-verification-fixtures';

const origin = 'http://localhost:3000';

const unsignedUrl = unsignedVerificationUrl(origin);
const signature = verificationSignatureFor(unsignedUrl);
const signedUrl = `${unsignedUrl}&signature=${signature}`;

function fragmentFor(candidate: string): string {
  return `#verification_url=${encodeURIComponent(candidate)}`;
}

describe('parseVerificationFragment', () => {
  it('decodes the rawurlencoded signed api url', () => {
    expect(parseVerificationFragment(fragmentFor(signedUrl))).toBe(signedUrl);
  });

  it('accepts a fragment without the leading hash marker', () => {
    expect(parseVerificationFragment(`verification_url=${encodeURIComponent(signedUrl)}`)).toBe(
      signedUrl,
    );
  });

  it('rejects missing, empty, or unknown fragment content', () => {
    expect(parseVerificationFragment('')).toBeNull();
    expect(parseVerificationFragment('#')).toBeNull();
    expect(parseVerificationFragment('#token=abc')).toBeNull();
    expect(parseVerificationFragment('#verification_url=')).toBeNull();
    expect(parseVerificationFragment('#VERIFICATION_URL=abc')).toBeNull();
  });

  it('rejects extra fragment fields and raw separators inside the value', () => {
    expect(parseVerificationFragment(fragmentFor(signedUrl) + '&extra=1')).toBeNull();
    expect(parseVerificationFragment(`#verification_url=${signedUrl}`)).toBeNull();
    expect(parseVerificationFragment(`#verification_url=${signedUrl}#tail`)).toBeNull();
    expect(parseVerificationFragment('#verification_url=abc&verification_url=def')).toBeNull();
  });

  it('rejects undecodable percent encoding', () => {
    expect(parseVerificationFragment('#verification_url=%E0%A4%A')).toBeNull();
    expect(parseVerificationFragment('#verification_url=100%')).toBeNull();
  });
});

describe('verificationUrlIsAllowed', () => {
  it('accepts the canonical same-origin signed verification url', () => {
    expect(verificationUrlIsAllowed(signedUrl, origin)).toBe(true);
  });

  it('accepts uppercase hex and lowercase ulid characters', () => {
    const mixedCase = `${origin}/api/v1/auth/email/verify/usr_01j5abcdefghjkmnpqrstvwxyz/ABCDEF0123456789ABCDEF0123456789ABCDEF01?expires=1893456000&signature=${signature.toUpperCase()}`;
    expect(verificationUrlIsAllowed(mixedCase, origin)).toBe(true);
  });

  it('rejects any other origin, scheme, host, or port', () => {
    expect(verificationUrlIsAllowed(signedUrl, 'http://127.0.0.1:4173')).toBe(false);
    expect(
      verificationUrlIsAllowed(signedUrl.replace(origin, 'https://localhost:3000'), origin),
    ).toBe(false);
    expect(
      verificationUrlIsAllowed(signedUrl.replace(origin, 'http://127.0.0.1:3000'), origin),
    ).toBe(false);
    expect(
      verificationUrlIsAllowed(signedUrl.replace(origin, 'http://localhost:3001'), origin),
    ).toBe(false);
  });

  it('rejects any other path shape', () => {
    const cases = [
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}/`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash.slice(0, 39)}`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}0`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash.replace(/^./, 'z')}`,
      `${origin}/api/v1/auth/email/verify/usr_${userId}/${fileHash}`,
      `${origin}/api/v1/auth/email/verify/${userId.slice(4)}/${fileHash}`,
      `${origin}/api/v1/auth/email/verify/${userId.replace('01j5', '01j')}/${fileHash}`,
      `${origin}/api/v1/auth/email/verify/${userId.toUpperCase()}-extra/${fileHash}`,
      `${origin}/api/v1/auth/email/verify/${userId}/../${fileHash}`,
      `${origin}/api/v1/auth/email/verify//${userId}/${fileHash}`,
      `${origin}/api/v1/auth/login/${userId}/${fileHash}`,
      `${origin}/console/api/v1/auth/email/verify/${userId}/${fileHash}`,
      `${origin}/API/v1/auth/email/verify/${userId}/${fileHash}`,
    ];
    for (const candidate of cases) {
      const withQuery = candidate.includes('?')
        ? candidate
        : `${candidate}?expires=1&signature=${signature}`;
      expect(verificationUrlIsAllowed(withQuery, origin), candidate).toBe(false);
    }
  });

  it('rejects credentials, embedded fragments, and ambiguous characters', () => {
    expect(
      verificationUrlIsAllowed(signedUrl.replace('localhost', 'user:pass@localhost'), origin),
    ).toBe(false);
    expect(verificationUrlIsAllowed(`${signedUrl}#section`, origin)).toBe(false);
    expect(verificationUrlIsAllowed(` ${signedUrl}`, origin)).toBe(false);
    expect(verificationUrlIsAllowed(`${signedUrl} `, origin)).toBe(false);
    expect(verificationUrlIsAllowed(signedUrl.replace('?', ' ?'), origin)).toBe(false);
    expect(verificationUrlIsAllowed(signedUrl.replace('=', '="'), origin)).toBe(false);
    expect(verificationUrlIsAllowed('not a url', origin)).toBe(false);
  });

  it('rejects missing, unknown, duplicate, or malformed query fields', () => {
    const cases = [
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}?expires=1893456000`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}?signature=${signature}`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}?expires=1893456000&signature=${signature}&extra=1`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}?expires=1893456000&expires=1893456000&signature=${signature}`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}?expires=1893456000&signature=${signature}&signature=${signature}`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}?expires=abc&signature=${signature}`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}?expires=&signature=${signature}`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}?expires=1.5&signature=${signature}`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}?expires=1893456000&signature=short`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}?expires=1893456000&signature=${signature}0`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}?expires=1893456000&signature=${signature.replace(/^./, 'z')}`,
      `${origin}/api/v1/auth/email/verify/${userId}/${fileHash}?Expires=1893456000&signature=${signature}`,
    ];
    for (const candidate of cases) {
      expect(verificationUrlIsAllowed(candidate, origin), candidate).toBe(false);
    }
  });
});

describe('real signature algorithm contract', () => {
  const verificationPath = `/api/v1/auth/email/verify/${userId}/${fileHash}`;

  it('accepts a genuine 64 hex sha256 signature as produced by laravel signed urls', () => {
    const sha256Signature = createHash('sha256').update(unsignedUrl).digest('hex');
    expect(sha256Signature).toMatch(/^[0-9a-f]{64}$/);
    expect(
      verificationUrlIsAllowed(
        `${origin}${verificationPath}?expires=${verificationExpires}&signature=${sha256Signature}`,
        origin,
      ),
    ).toBe(true);
  });

  it('rejects a 40 hex sha1 signature from the legacy sha1 signing scheme', () => {
    const sha1Signature = createHash('sha1').update(unsignedUrl).digest('hex');
    expect(sha1Signature).toMatch(/^[0-9a-f]{40}$/);
    expect(
      verificationUrlIsAllowed(
        `${origin}${verificationPath}?expires=${verificationExpires}&signature=${sha1Signature}`,
        origin,
      ),
    ).toBe(false);
  });

  it('binds the shared contract fixture to the sha256 signature and sha1 email hash lengths', () => {
    expect(signature).toMatch(/^[0-9a-f]{64}$/);
    expect(fileHash).toMatch(/^[0-9a-f]{40}$/);
    expect(signedUrl).toBe(`${unsignedUrl}&signature=${signature}`);
    expect(verificationUrlIsAllowed(signedUrl, origin)).toBe(true);
  });
});

describe('resolveVerificationTarget', () => {
  it('returns the exact signed candidate bytes for a valid fragment', () => {
    expect(resolveVerificationTarget(fragmentFor(signedUrl), origin)).toBe(signedUrl);
  });

  it('returns null for malformed fragments and disallowed candidates', () => {
    expect(resolveVerificationTarget('', origin)).toBeNull();
    expect(resolveVerificationTarget('#verification_url=not-a-url', origin)).toBeNull();
    expect(
      resolveVerificationTarget(fragmentFor('https://evil.example/verify'), origin),
    ).toBeNull();
  });
});
