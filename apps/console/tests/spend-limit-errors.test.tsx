import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import billingMessages from '../messages/it/billing.json';
import commonMessages from '../messages/it/common.json';
import { SpendLimitEditor } from '@/components/billing/spend-limit-editor';
import { apiClient } from '@/lib/api/client';
import { renderWithProviders } from './helpers';
import {
  billingCompanyId,
  billingProjectId,
  billingUserId,
  fixtureSpendLimit,
  setBillingMock,
} from './billing-fixtures';
import { createMockApi, type MockRoute, type RecordedRequest } from './mock-api';

function renderEditor() {
  return renderWithProviders(
    <SpendLimitEditor
      companyId={billingCompanyId}
      userId={billingUserId}
      projectId={billingProjectId}
      scopeKind="project"
      scopeId={billingProjectId}
      allowedKeyIds={[]}
      title={billingMessages.limits.projectScopeTitle}
    />,
  );
}

function limitReads(requests: RecordedRequest[]) {
  return requests.filter(
    (request) => request.method === 'get' && request.url.includes('/spend-limit'),
  );
}

function limitPuts(requests: RecordedRequest[]) {
  return requests.filter(
    (request) => request.method === 'put' && request.url.includes('/spend-limit'),
  );
}

function walletReads(requests: RecordedRequest[]) {
  return requests.filter((request) => request.url.includes('/billing/wallet'));
}

function settle(): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, 100));
}

function saveRoutes(putStatus: number, putBody: unknown): MockRoute[] {
  return [
    {
      method: 'get',
      url: `/projects/${billingProjectId}/spend-limit`,
      status: 200,
      data: { data: fixtureSpendLimit() },
    },
    {
      method: 'get',
      url: '/auth/csrf',
      status: 200,
      data: { data: { csrf_token: 'csrf-spend-limit-test' } },
    },
    {
      method: 'put',
      url: `/projects/${billingProjectId}/spend-limit`,
      status: putStatus,
      data: putBody,
    },
  ];
}

async function editAndSaveDraft() {
  await userEvent.click(
    await screen.findByRole('button', { name: billingMessages.limits.editAction }),
  );
  const amount = screen.getByLabelText(billingMessages.limits.amountLabel);
  await userEvent.clear(amount);
  await userEvent.type(amount, '0.003');
  await userEvent.click(screen.getByRole('button', { name: billingMessages.limits.saveAction }));
}

describe('spend limit load failures', () => {
  it('shows the disabled capability state for a typed billing_disabled refusal', async () => {
    const mock = setBillingMock({
      projectLimits: {
        [billingProjectId]: {
          status: 402,
          body: { error: { type: 'billing_error', code: 'billing_disabled' } },
        },
      },
    });

    renderEditor();

    expect(await screen.findByText(billingMessages.limits.disabledTitle)).toBeInTheDocument();
    expect(screen.getByText(billingMessages.limits.disabledBody)).toBeInTheDocument();
    expect(screen.queryAllByRole('button')).toHaveLength(0);
    expect(screen.queryByText(billingMessages.limits.loadErrorTitle)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.capNone)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.remainingNone)).toBeNull();
    expect(walletReads(mock.requests)).toHaveLength(0);
    expect(limitReads(mock.requests)).toHaveLength(1);
    await settle();
    expect(limitReads(mock.requests)).toHaveLength(1);
  });

  it('treats a 402 with an unknown billing code as a failure, not a disabled capability', async () => {
    const mock = setBillingMock({
      projectLimits: {
        [billingProjectId]: {
          status: 402,
          body: { error: { type: 'billing_error', code: 'billing_wallet_insufficient' } },
        },
      },
    });

    renderEditor();

    expect(await screen.findByText(billingMessages.limits.loadErrorTitle)).toBeInTheDocument();
    expect(screen.getByText(commonMessages.errors.server)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: commonMessages.actions.retry })).toBeInTheDocument();
    expect(screen.queryByText(billingMessages.limits.disabledTitle)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.disabledBody)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.capNone)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.remainingNone)).toBeNull();
    expect(screen.queryByText('billing_wallet_insufficient')).toBeNull();
    expect(walletReads(mock.requests)).toHaveLength(0);
  });

  it('treats a generic 402 without a typed body as a server failure', async () => {
    const mock = setBillingMock({
      projectLimits: { [billingProjectId]: { status: 402, body: {} } },
    });

    renderEditor();

    expect(await screen.findByText(billingMessages.limits.loadErrorTitle)).toBeInTheDocument();
    expect(screen.getByText(commonMessages.errors.server)).toBeInTheDocument();
    expect(screen.queryByText(billingMessages.limits.disabledTitle)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.capNone)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.remainingNone)).toBeNull();
    expect(walletReads(mock.requests)).toHaveLength(0);
  });

  it('keeps permission semantics on 403 and offers no retry', async () => {
    const mock = setBillingMock({
      projectLimits: {
        [billingProjectId]: { status: 403, body: { error: { type: 'forbidden' } } },
      },
    });

    renderEditor();

    expect(await screen.findByText(billingMessages.limits.loadErrorTitle)).toBeInTheDocument();
    expect(screen.getByText(commonMessages.errors.forbidden)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: commonMessages.actions.retry })).toBeNull();
    expect(screen.queryByText(billingMessages.limits.disabledTitle)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.capNone)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.remainingNone)).toBeNull();
    expect(walletReads(mock.requests)).toHaveLength(0);
  });

  it('keeps permission semantics on a 403 carrying a billing_disabled envelope', async () => {
    const mock = setBillingMock({
      projectLimits: {
        [billingProjectId]: {
          status: 403,
          body: { error: { type: 'billing_error', code: 'billing_disabled' } },
        },
      },
    });

    renderEditor();

    expect(await screen.findByText(billingMessages.limits.loadErrorTitle)).toBeInTheDocument();
    expect(screen.getByText(commonMessages.errors.forbidden)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: commonMessages.actions.retry })).toBeNull();
    expect(screen.queryByText(billingMessages.limits.disabledTitle)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.disabledBody)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.capNone)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.remainingNone)).toBeNull();
    expect(walletReads(mock.requests)).toHaveLength(0);
  });

  it('keeps server semantics on a 500 carrying a billing_disabled envelope', async () => {
    const mock = setBillingMock({
      projectLimits: {
        [billingProjectId]: {
          status: 500,
          body: { error: { type: 'billing_error', code: 'billing_disabled' } },
        },
      },
    });

    renderEditor();

    expect(await screen.findByText(billingMessages.limits.loadErrorTitle)).toBeInTheDocument();
    expect(screen.getByText(commonMessages.errors.server)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: commonMessages.actions.retry })).toBeInTheDocument();
    expect(screen.queryByText(billingMessages.limits.disabledTitle)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.disabledBody)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.remainingNone)).toBeNull();
    expect(walletReads(mock.requests)).toHaveLength(0);
  });

  it('keeps network semantics and a retry for connection failures', async () => {
    const mock = createMockApi([]);
    apiClient.defaults.adapter = mock.adapter;

    renderEditor();

    expect(await screen.findByText(billingMessages.limits.loadErrorTitle)).toBeInTheDocument();
    expect(screen.getByText(commonMessages.errors.network)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: commonMessages.actions.retry })).toBeInTheDocument();
    expect(screen.queryByText(billingMessages.limits.disabledTitle)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.capNone)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.remainingNone)).toBeNull();
    expect(walletReads(mock.requests)).toHaveLength(0);
  });

  it('retries a 5xx load failure only when the user asks', async () => {
    const mock = setBillingMock({
      projectLimits: {
        [billingProjectId]: { status: 500, body: { error: { type: 'server_error' } } },
      },
    });

    renderEditor();

    expect(await screen.findByText(billingMessages.limits.loadErrorTitle)).toBeInTheDocument();
    expect(screen.getByText(commonMessages.errors.server)).toBeInTheDocument();
    expect(screen.queryByText(billingMessages.limits.remainingNone)).toBeNull();
    expect(limitReads(mock.requests)).toHaveLength(1);

    await userEvent.click(screen.getByRole('button', { name: commonMessages.actions.retry }));

    await waitFor(() => expect(limitReads(mock.requests)).toHaveLength(2));
    expect(screen.getByText(billingMessages.limits.loadErrorTitle)).toBeInTheDocument();
  });
});

describe('spend limit save failures', () => {
  it('keeps the unsaved draft and shows the disabled state when the save finds billing disabled', async () => {
    const mock = createMockApi(
      saveRoutes(402, { error: { type: 'billing_error', code: 'billing_disabled' } }),
    );
    apiClient.defaults.adapter = mock.adapter;

    renderEditor();
    await editAndSaveDraft();

    expect(await screen.findByText(billingMessages.limits.disabledTitle)).toBeInTheDocument();
    expect(screen.getByText(billingMessages.limits.disabledBody)).toBeInTheDocument();
    expect(screen.getByLabelText(billingMessages.limits.amountLabel)).toHaveValue('0.003');
    expect(screen.queryByText(billingMessages.limits.saved)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.updateErrorTitle)).toBeNull();
    expect(screen.getByRole('button', { name: billingMessages.limits.saveAction })).toBeDisabled();
    await settle();
    expect(limitPuts(mock.requests)).toHaveLength(1);
    expect(limitReads(mock.requests)).toHaveLength(1);
    expect(walletReads(mock.requests)).toHaveLength(0);
  });

  it('keeps the update failure and the draft when a 500 save carries a billing_disabled envelope', async () => {
    const mock = createMockApi(
      saveRoutes(500, { error: { type: 'billing_error', code: 'billing_disabled' } }),
    );
    apiClient.defaults.adapter = mock.adapter;

    renderEditor();
    await editAndSaveDraft();

    expect(await screen.findByText(billingMessages.limits.updateErrorTitle)).toBeInTheDocument();
    expect(screen.getByText(commonMessages.errors.server)).toBeInTheDocument();
    expect(screen.getByLabelText(billingMessages.limits.amountLabel)).toHaveValue('0.003');
    expect(screen.queryByText(billingMessages.limits.saved)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.disabledTitle)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.disabledBody)).toBeNull();
    expect(screen.getByRole('button', { name: billingMessages.limits.saveAction })).toBeEnabled();
    await settle();
    expect(limitPuts(mock.requests)).toHaveLength(1);
    expect(walletReads(mock.requests)).toHaveLength(0);
  });

  it('keeps session semantics on a 401 save carrying a billing_disabled envelope', async () => {
    const mock = createMockApi(
      saveRoutes(401, { error: { type: 'billing_error', code: 'billing_disabled' } }),
    );
    apiClient.defaults.adapter = mock.adapter;

    renderEditor();
    await editAndSaveDraft();

    expect(await screen.findByText(billingMessages.limits.updateErrorTitle)).toBeInTheDocument();
    expect(screen.getByText(commonMessages.errors.unauthenticated)).toBeInTheDocument();
    expect(screen.getByLabelText(billingMessages.limits.amountLabel)).toHaveValue('0.003');
    expect(screen.queryByText(billingMessages.limits.saved)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.disabledTitle)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.disabledBody)).toBeNull();
    expect(screen.getByRole('button', { name: billingMessages.limits.saveAction })).toBeEnabled();
    await settle();
    expect(limitPuts(mock.requests)).toHaveLength(1);
    expect(walletReads(mock.requests)).toHaveLength(0);
  });

  it('shows the contextual update failure and keeps the draft on a server failure', async () => {
    const mock = createMockApi(saveRoutes(500, { error: { type: 'server_error' } }));
    apiClient.defaults.adapter = mock.adapter;

    renderEditor();
    await editAndSaveDraft();

    expect(await screen.findByText(billingMessages.limits.updateErrorTitle)).toBeInTheDocument();
    expect(screen.getByText(commonMessages.errors.server)).toBeInTheDocument();
    expect(screen.getByLabelText(billingMessages.limits.amountLabel)).toHaveValue('0.003');
    expect(screen.queryByText(billingMessages.limits.saved)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.disabledTitle)).toBeNull();
    expect(screen.getByRole('button', { name: billingMessages.limits.saveAction })).toBeEnabled();
    await settle();
    expect(limitPuts(mock.requests)).toHaveLength(1);
    expect(screen.queryByText(billingMessages.limits.capNone)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.remainingNone)).toBeNull();

    await userEvent.click(
      screen.getByRole('button', { name: billingMessages.limits.cancelAction }),
    );
    expect(await screen.findByText(billingMessages.limits.updateErrorTitle)).toBeInTheDocument();
    expect(screen.queryByText(billingMessages.limits.saved)).toBeNull();
  });

  it('keeps validation semantics on a failed save', async () => {
    const mock = createMockApi(
      saveRoutes(422, {
        error: {
          type: 'validation_error',
          message: 'The given data was invalid.',
          details: { amount: ['The amount field is invalid.'] },
        },
      }),
    );
    apiClient.defaults.adapter = mock.adapter;

    renderEditor();
    await editAndSaveDraft();

    expect(await screen.findByText(billingMessages.limits.updateErrorTitle)).toBeInTheDocument();
    expect(
      screen.getByText(commonMessages.errors.saveValidation, { exact: false }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText(billingMessages.limits.amountLabel)).toHaveValue('0.003');
    expect(screen.queryByText(billingMessages.limits.saved)).toBeNull();
    expect(screen.queryByText(billingMessages.limits.disabledTitle)).toBeNull();
    await settle();
    expect(limitPuts(mock.requests)).toHaveLength(1);
  });
});
