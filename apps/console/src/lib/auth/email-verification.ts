const verificationFragmentPrefix = 'verification_url=';

const verificationPathPattern =
  /^\/api\/v1\/auth\/email\/verify\/usr_[0-9A-HJKMNP-TV-Za-hjkmnp-tv-z]{26}\/[0-9a-fA-F]{40}$/;

const verificationExpiresPattern = /^\d+$/;

const verificationSignaturePattern = /^[0-9a-fA-F]{64}$/;

const forbiddenCandidateCharacters = /[\s"<>`\\^{}|]/;

export function parseVerificationFragment(fragment: string): string | null {
  const raw = fragment.startsWith('#') ? fragment.slice(1) : fragment;
  if (!raw.startsWith(verificationFragmentPrefix)) {
    return null;
  }
  const encoded = raw.slice(verificationFragmentPrefix.length);
  if (encoded === '' || encoded.includes('&') || encoded.includes('#')) {
    return null;
  }
  try {
    return decodeURIComponent(encoded);
  } catch {
    return null;
  }
}

export function verificationUrlIsAllowed(candidate: string, origin: string): boolean {
  if (candidate.trim() !== candidate || forbiddenCandidateCharacters.test(candidate)) {
    return false;
  }
  let parsed: URL;
  try {
    parsed = new URL(candidate);
  } catch {
    return false;
  }
  if (parsed.origin !== origin) {
    return false;
  }
  if (parsed.username !== '' || parsed.password !== '') {
    return false;
  }
  if (parsed.hash !== '') {
    return false;
  }
  if (!verificationPathPattern.test(parsed.pathname)) {
    return false;
  }
  const params = parsed.searchParams;
  if (params.size !== 2) {
    return false;
  }
  if (params.getAll('expires').length !== 1 || params.getAll('signature').length !== 1) {
    return false;
  }
  if (!verificationExpiresPattern.test(params.get('expires') ?? '')) {
    return false;
  }
  if (!verificationSignaturePattern.test(params.get('signature') ?? '')) {
    return false;
  }
  for (const key of params.keys()) {
    if (key !== 'expires' && key !== 'signature') {
      return false;
    }
  }
  return true;
}

export function resolveVerificationTarget(fragment: string, origin: string): string | null {
  const candidate = parseVerificationFragment(fragment);
  if (candidate === null) {
    return null;
  }
  return verificationUrlIsAllowed(candidate, origin) ? candidate : null;
}
