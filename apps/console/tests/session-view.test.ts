import { describe, expect, it } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import { sessionViewFor } from '@/lib/auth/hooks';
import { testUser } from './helpers';

describe('sessionViewFor', () => {
  it('waits for a me request that settled after mount', () => {
    expect(sessionViewFor({ data: testUser, error: null, isFetchedAfterMount: false })).toEqual({
      status: 'loading',
    });
  });

  it('never trusts cached data over an unauthenticated verdict', () => {
    expect(
      sessionViewFor({
        data: testUser,
        error: new ApiError('unauthenticated', 401),
        isFetchedAfterMount: true,
      }),
    ).toEqual({ status: 'unauthenticated' });
  });

  it('reports retriable failures instead of cached identity', () => {
    const error = new ApiError('network');
    expect(sessionViewFor({ data: testUser, error, isFetchedAfterMount: true })).toEqual({
      status: 'failed',
      error,
    });
  });

  it('exposes the user only after a fresh me response', () => {
    expect(sessionViewFor({ data: testUser, error: null, isFetchedAfterMount: true })).toEqual({
      status: 'authenticated',
      user: testUser,
    });
  });

  it('stays in loading when the me request produced no user', () => {
    expect(sessionViewFor({ data: undefined, error: null, isFetchedAfterMount: true })).toEqual({
      status: 'loading',
    });
  });
});
