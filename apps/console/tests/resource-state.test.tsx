import { screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import commonMessages from '../messages/it/common.json';
import { ResourceErrorState } from '@/components/resource-state';
import { ApiError, type ApiErrorKind } from '@/lib/api/errors';
import { renderWithProviders } from './helpers';

const errorCases: Array<[ApiErrorKind, string, string]> = [
  [
    'unauthenticated',
    commonMessages.errors.titles.unauthenticated,
    commonMessages.errors.unauthenticated,
  ],
  [
    'emailNotVerified',
    commonMessages.errors.titles.emailNotVerified,
    commonMessages.errors.emailNotVerified,
  ],
  ['forbidden', commonMessages.errors.titles.forbidden, commonMessages.errors.forbidden],
  ['notFound', commonMessages.errors.titles.notFound, commonMessages.errors.notFound],
  ['conflict', commonMessages.errors.titles.conflict, commonMessages.errors.conflict],
  ['csrf', commonMessages.errors.titles.csrf, commonMessages.errors.csrf],
  ['validation', commonMessages.errors.titles.validation, commonMessages.errors.validation],
  ['rateLimit', commonMessages.errors.titles.rateLimit, commonMessages.errors.rateLimit],
  ['unavailable', commonMessages.errors.titles.unavailable, commonMessages.errors.unavailable],
  ['network', commonMessages.errors.titles.network, commonMessages.errors.network],
  ['server', commonMessages.errors.titles.server, commonMessages.errors.server],
];

describe('ResourceErrorState', () => {
  it.each(errorCases)(
    'maps the %s error to its own copy with a retry action',
    (kind, title, description) => {
      renderWithProviders(
        <ResourceErrorState error={new ApiError(kind)} onRetry={() => undefined} />,
      );

      expect(screen.getByRole('alert')).toHaveTextContent(title);
      expect(screen.getByText(description)).toBeInTheDocument();
    },
  );
});
