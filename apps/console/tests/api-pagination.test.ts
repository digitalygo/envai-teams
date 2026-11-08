import { describe, expect, it } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import { fetchPageClamped, pageClampMaxAttempts } from '@/lib/api/pagination';

type TestPage = {
  meta: { current_page: number; last_page: number };
};

function page(current: number, last: number): TestPage {
  return { meta: { current_page: current, last_page: last } };
}

function recordingFetcher(pages: TestPage[]) {
  const requested: number[] = [];
  let index = 0;
  return {
    requested,
    fetchPage: (target: number): Promise<TestPage> => {
      requested.push(target);
      const result = pages[Math.min(index, pages.length - 1)] ?? page(1, 1);
      index += 1;
      return Promise.resolve(result);
    },
  };
}

describe('fetchPageClamped', () => {
  it('returns the requested page without refetching when it is in range', async () => {
    const fetcher = recordingFetcher([page(1, 3)]);

    const result = await fetchPageClamped({ requestedPage: 1, fetchPage: fetcher.fetchPage });

    expect(result.meta.current_page).toBe(1);
    expect(fetcher.requested).toEqual([1]);
  });

  it('refetches the last page when the requested page is out of range', async () => {
    const fetcher = recordingFetcher([page(4, 2), page(2, 2)]);

    const result = await fetchPageClamped({ requestedPage: 4, fetchPage: fetcher.fetchPage });

    expect(result.meta.current_page).toBe(2);
    expect(fetcher.requested).toEqual([4, 2]);
  });

  it('returns the clamped page after the attempts loop when maxAttempts is one', async () => {
    const fetcher = recordingFetcher([page(3, 2), page(2, 2)]);

    const result = await fetchPageClamped({
      requestedPage: 3,
      fetchPage: fetcher.fetchPage,
      maxAttempts: 1,
    });

    expect(result.meta.current_page).toBe(2);
    expect(fetcher.requested).toEqual([3, 2]);
  });

  it('throws a server error when the pages stay out of range past the clamp attempts', async () => {
    const fetcher = recordingFetcher([page(5, 1), page(5, 1), page(5, 1), page(5, 1)]);

    const run = () =>
      fetchPageClamped({ requestedPage: 5, fetchPage: fetcher.fetchPage, maxAttempts: 2 });

    await expect(run()).rejects.toBeInstanceOf(ApiError);
    await expect(
      fetchPageClamped({ requestedPage: 5, fetchPage: fetcher.fetchPage, maxAttempts: 1 }),
    ).rejects.toMatchObject({ kind: 'server' });
    expect(fetcher.requested).toEqual([5, 1, 1, 5, 1]);
  });

  it('keeps the default clamp attempts constant', () => {
    expect(pageClampMaxAttempts).toBe(3);
  });
});
