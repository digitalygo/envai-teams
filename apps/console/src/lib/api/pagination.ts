import { ApiError } from '@/lib/api/errors';

export type ClampablePage = {
  meta: {
    current_page: number;
    last_page: number;
  };
};

export const pageClampMaxAttempts = 3;

export async function fetchPageClamped<Page extends ClampablePage>(args: {
  requestedPage: number;
  fetchPage: (page: number) => Promise<Page>;
  maxAttempts?: number;
}): Promise<Page> {
  const maxAttempts = args.maxAttempts ?? pageClampMaxAttempts;
  let result = await args.fetchPage(args.requestedPage);
  for (let attempt = 1; attempt <= maxAttempts; attempt += 1) {
    if (result.meta.current_page <= result.meta.last_page) {
      return result;
    }
    result = await args.fetchPage(result.meta.last_page);
  }
  if (result.meta.current_page > result.meta.last_page) {
    throw new ApiError('server');
  }
  return result;
}
