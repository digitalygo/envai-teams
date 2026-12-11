import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import billingMessages from '../messages/it/billing.json';
import { LimitsSection } from '@/components/billing/limits-section';
import type { ApiKeyMetadata } from '@/lib/apikeys/schemas';
import { renderWithProviders, testCompany, testProject } from './helpers';
import {
  billingCompanyId,
  billingProjectId,
  billingRequests,
  billingUserId,
  fixtureSpendLimit,
  setBillingMock,
  type BillingMockApi,
} from './billing-fixtures';
import { headerValue } from './mock-api';

const projectB = {
  ...testProject,
  id: 'prj_01j6abcdefghjkmnpqrstvwxyz',
  name: 'Progetto Beta',
};

const keyA: ApiKeyMetadata = {
  id: 'key_01j5demoapikey00000000a',
  project_id: billingProjectId,
  created_by_user_id: billingUserId,
  name: 'chiave-demo',
  scopes: ['completions:write'],
  expires_at: null,
  revoked_at: null,
  created_at: '2026-10-01T09:00:00.000000Z',
};

const keyB: ApiKeyMetadata = {
  ...keyA,
  id: 'key_01j6demoapikey00000000b',
  project_id: projectB.id,
  name: 'chiave-beta',
};

function renderLimits(projects = [testProject, projectB], defaultOpen = false) {
  return renderWithProviders(
    <LimitsSection
      companyId={billingCompanyId}
      userId={billingUserId}
      projects={projects}
      defaultOpen={defaultOpen}
    />,
  );
}

async function openLimits() {
  await userEvent.click(screen.getByText(billingMessages.limits.title));
}

function putsTo(mock: BillingMockApi, fragment: string) {
  return billingRequests(mock.requests, fragment).filter((request) => request.method === 'put');
}

function keyLimitReads(mock: BillingMockApi) {
  return billingRequests(mock.requests, '/api-keys/').filter(
    (request) => request.method === 'get' && request.url.includes('/spend-limit'),
  );
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe('spend limit disclosure', () => {
  it('keeps the editors behind a collapsed disclosure until opened', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject, projectB]],
      apiKeys: [keyA, keyB],
      projectLimits: { [billingProjectId]: fixtureSpendLimit() },
    });

    renderLimits();

    await screen.findByText('50,00 €');
    const disclosure = screen.getByText(billingMessages.limits.title).closest('details');
    expect(disclosure).not.toBeNull();
    expect(disclosure).not.toHaveAttribute('open');

    await openLimits();

    expect(disclosure).toHaveAttribute('open');
    expect(
      screen.getByRole('button', { name: billingMessages.limits.editAction }),
    ).toBeInTheDocument();
  });

  it('opens by default when requested for read-only audiences', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject, projectB]],
      apiKeys: [keyA, keyB],
      projectLimits: { [billingProjectId]: fixtureSpendLimit({ can_manage: false }) },
    });

    renderLimits([testProject, projectB], true);

    expect(await screen.findByText(billingMessages.limits.readOnlyNote)).toBeInTheDocument();
    const disclosure = screen.getByText(billingMessages.limits.title).closest('details');
    expect(disclosure).toHaveAttribute('open');
  });
});

describe('project spend limit editor', () => {
  it('shows the cap, the reset schedule and the current period', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject, projectB]],
      apiKeys: [keyA, keyB],
      projectLimits: { [billingProjectId]: fixtureSpendLimit() },
    });

    renderLimits();

    expect(await screen.findByText('50,00 €')).toBeInTheDocument();
    expect(
      screen.getByText(
        billingMessages.limits.resetOf
          .replace('{every}', '1')
          .replace('{unit}', billingMessages.limits.resetUnit.day),
      ),
    ).toBeInTheDocument();
    expect(screen.getByText(billingMessages.limits.periodTitle)).toBeInTheDocument();
    expect(screen.getByText('12,00 €')).toBeInTheDocument();
    expect(screen.getByText('0,50 €')).toBeInTheDocument();
    expect(screen.getByText('37,50 €')).toBeInTheDocument();
  });

  it('distinguishes an explicit zero cap from an absent cap', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject, projectB]],
      apiKeys: [keyA, keyB],
      projectLimits: {
        [billingProjectId]: fixtureSpendLimit({
          amount: '0.000000000000',
          reset: null,
          period: fixtureSpendLimit().period,
        }),
      },
    });

    renderLimits();

    expect(await screen.findByText(billingMessages.limits.capZeroNote)).toBeInTheDocument();
    expect(screen.getByText('0,00 €')).toBeInTheDocument();
    expect(screen.queryByText(billingMessages.limits.capNone)).toBeNull();
    expect(screen.getByText(billingMessages.limits.resetNone)).toBeInTheDocument();
  });

  it('edits an exact twelve digit cap and keeps the current period untouched', async () => {
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject, projectB]],
      apiKeys: [keyA, keyB],
      projectLimits: { [billingProjectId]: fixtureSpendLimit() },
    });

    renderLimits();

    await openLimits();
    await userEvent.click(
      await screen.findByRole('button', { name: billingMessages.limits.editAction }),
    );
    const amount = screen.getByLabelText(billingMessages.limits.amountLabel);
    await userEvent.clear(amount);
    await userEvent.type(amount, '0.003');
    await userEvent.click(screen.getByRole('button', { name: billingMessages.limits.saveAction }));

    await waitFor(() => expect(putsTo(mock, '/projects/')).toHaveLength(1));
    const request = putsTo(mock, '/projects/')[0];
    expect(request?.data).toEqual({
      amount: '0.003000000000',
      reset: {
        unit: 'day',
        every: 1,
        anchor_at: '2026-10-29T00:00:00Z',
        timezone: 'Europe/Rome',
      },
    });
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-billing-fixture');
    expect(headerValue(request?.headers ?? {}, 'X-Envai-Project-Id')).toBe(billingProjectId);
  });

  it('sends null amount and null reset for a lifetime without cap', async () => {
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject, projectB]],
      apiKeys: [keyA, keyB],
      projectLimits: { [billingProjectId]: fixtureSpendLimit() },
    });

    renderLimits();

    await openLimits();
    await userEvent.click(
      await screen.findByRole('button', { name: billingMessages.limits.editAction }),
    );
    const amount = screen.getByLabelText(billingMessages.limits.amountLabel);
    await userEvent.clear(amount);
    await userEvent.selectOptions(
      screen.getByLabelText(billingMessages.limits.resetModeLabel),
      'none',
    );
    await userEvent.click(screen.getByRole('button', { name: billingMessages.limits.saveAction }));

    await waitFor(() => expect(putsTo(mock, '/projects/')).toHaveLength(1));
    expect(putsTo(mock, '/projects/')[0]?.data).toEqual({ amount: null, reset: null });
  });

  it('warns that a schedule change keeps past spend at the next future boundary', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject, projectB]],
      apiKeys: [keyA, keyB],
      projectLimits: {
        [billingProjectId]: fixtureSpendLimit({ amount: null, reset: null }),
      },
    });

    renderLimits();

    await openLimits();
    await userEvent.click(
      await screen.findByRole('button', { name: billingMessages.limits.editAction }),
    );
    await userEvent.selectOptions(
      screen.getByLabelText(billingMessages.limits.resetModeLabel),
      'calendar',
    );

    expect(screen.getByText(billingMessages.limits.scheduleWarning)).toBeInTheDocument();
    const every = screen.getByLabelText(billingMessages.limits.everyLabel);
    await userEvent.clear(every);
    await userEvent.type(every, '0');
    await userEvent.click(screen.getByRole('button', { name: billingMessages.limits.saveAction }));
    expect(
      await screen.findByText(billingMessages.limits.errors.limitAnchorRequired),
    ).toBeInTheDocument();
    expect(screen.getByText(billingMessages.limits.errors.limitEveryInvalid)).toBeInTheDocument();
  });

  it('restores the draft when the edit is cancelled', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject, projectB]],
      apiKeys: [keyA, keyB],
      projectLimits: { [billingProjectId]: fixtureSpendLimit() },
    });

    renderLimits();

    await openLimits();
    await userEvent.click(
      await screen.findByRole('button', { name: billingMessages.limits.editAction }),
    );
    const amount = screen.getByLabelText(billingMessages.limits.amountLabel);
    await userEvent.clear(amount);
    await userEvent.type(amount, '99');
    await userEvent.click(
      screen.getByRole('button', { name: billingMessages.limits.cancelAction }),
    );

    expect(await screen.findByText('50,00 €')).toBeInTheDocument();
    expect(screen.queryByLabelText(billingMessages.limits.amountLabel)).toBeNull();
    expect(screen.queryByText('99,00 €')).toBeNull();
  });

  it('shows the read-only view without any management button when cannot manage', async () => {
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject, projectB]],
      apiKeys: [keyA, keyB],
      projectLimits: {
        [billingProjectId]: fixtureSpendLimit({ can_manage: false }),
      },
    });

    renderLimits();

    await openLimits();
    expect(await screen.findByText(billingMessages.limits.readOnlyNote)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: billingMessages.limits.editAction })).toBeNull();
    expect(putsTo(mock, '/projects/')).toHaveLength(0);
  });
});

describe('api key spend limit editor', () => {
  it('requests no key limit until a key from the scoped list is selected', async () => {
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject, projectB]],
      apiKeys: [keyA, keyB],
      projectLimits: { [billingProjectId]: fixtureSpendLimit() },
      keyLimits: {
        [keyA.id]: fixtureSpendLimit({
          scope: 'api_key',
          scope_id: keyA.id,
          api_key_id: keyA.id,
        }),
      },
    });

    renderLimits();

    await openLimits();
    await screen.findByText('50,00 €');
    expect(keyLimitReads(mock)).toHaveLength(0);

    await userEvent.selectOptions(
      screen.getByLabelText(billingMessages.limits.keySelectLabel),
      keyA.id,
    );

    await waitFor(() => expect(keyLimitReads(mock)).toHaveLength(1));
    const request = keyLimitReads(mock)[0];
    expect(request?.url).toContain(`/api-keys/${keyA.id}/spend-limit`);
    expect(headerValue(request?.headers ?? {}, 'X-Envai-Project-Id')).toBe(billingProjectId);
  });

  it('clears the key selection when the project scope changes', async () => {
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject, projectB]],
      apiKeys: [keyA, keyB],
      projectLimits: {
        [billingProjectId]: fixtureSpendLimit(),
        [projectB.id]: fixtureSpendLimit({ project_id: projectB.id, scope_id: projectB.id }),
      },
      keyLimits: {
        [keyA.id]: fixtureSpendLimit({
          scope: 'api_key',
          scope_id: keyA.id,
          api_key_id: keyA.id,
        }),
        [keyB.id]: fixtureSpendLimit({
          scope: 'api_key',
          scope_id: keyB.id,
          api_key_id: keyB.id,
          project_id: projectB.id,
        }),
      },
    });

    renderLimits();

    await openLimits();
    await userEvent.selectOptions(
      await screen.findByLabelText(billingMessages.limits.keySelectLabel),
      keyA.id,
    );
    await waitFor(() => expect(keyLimitReads(mock)).toHaveLength(1));

    await userEvent.selectOptions(
      screen.getByLabelText(billingMessages.limits.projectSelectLabel),
      projectB.id,
    );

    await screen.findByText(billingMessages.limits.keySelectPlaceholder);
    expect(keyLimitReads(mock)).toHaveLength(1);
    expect(keyLimitReads(mock)[0]?.url).toContain(keyA.id);
  });

  it('never loads a key limit for an unknown or foreign key id', async () => {
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject, projectB]],
      apiKeys: [keyA],
      projectLimits: { [billingProjectId]: fixtureSpendLimit() },
      keyLimits: {
        key_foreign: fixtureSpendLimit({
          scope: 'api_key',
          scope_id: 'key_foreign',
          api_key_id: 'key_foreign',
        }),
      },
    });

    renderLimits();

    await openLimits();
    await screen.findByText('50,00 €');
    const select = screen.getByLabelText(billingMessages.limits.keySelectLabel);
    expect(within(select).getAllByRole('option')).toHaveLength(2);
    expect(keyLimitReads(mock)).toHaveLength(0);
    expect(billingRequests(mock.requests, 'key_foreign')).toHaveLength(0);
  });
});
