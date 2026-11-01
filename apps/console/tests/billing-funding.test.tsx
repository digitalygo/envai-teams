import { fireEvent, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import billingMessages from '../messages/it/billing.json';
import commonMessages from '../messages/it/common.json';
import { AutoRechargeSection } from '@/components/billing/auto-recharge-section';
import type { Wallet } from '@/lib/billing/schemas';
import { renderWithProviders } from './helpers';
import {
  billingCompanyId,
  billingRequests,
  billingUserId,
  fixtureWallet,
  setBillingMock,
  type BillingMockApi,
} from './billing-fixtures';
import { headerValue } from './mock-api';

function walletWith(overrides: Partial<Wallet>, auto: Partial<Wallet['auto_recharge']> = {}) {
  return {
    ...fixtureWallet,
    ...overrides,
    auto_recharge: { ...fixtureWallet.auto_recharge, ...auto },
  };
}

function renderSection(wallet: Wallet) {
  return renderWithProviders(
    <AutoRechargeSection companyId={billingCompanyId} userId={billingUserId} wallet={wallet} />,
  );
}

async function openConfigureDialog() {
  await userEvent.click(
    await screen.findByRole('button', { name: billingMessages.autoRecharge.configureAction }),
  );
  await screen.findByRole('dialog', { name: billingMessages.autoRecharge.dialogTitle });
}

async function closeConfigureDialog() {
  await userEvent.click(screen.getByRole('button', { name: billingMessages.topup.cancel }));
  await waitFor(() =>
    expect(screen.queryByText(billingMessages.autoRecharge.saveAction)).toBeNull(),
  );
}

function putsTo(mock: BillingMockApi, fragment: string) {
  return billingRequests(mock.requests, fragment).filter((request) => request.method === 'put');
}

function postsTo(mock: BillingMockApi, fragment: string) {
  return billingRequests(mock.requests, fragment).filter((request) => request.method === 'post');
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe('automatic top-up form', () => {
  it('sends nothing on mount and enforces the 10 and 5 minimums', async () => {
    const mock = setBillingMock();

    renderSection(fixtureWallet);

    expect(await screen.findByText(billingMessages.autoRecharge.title)).toBeInTheDocument();
    expect(putsTo(mock, '/billing/auto-recharge')).toHaveLength(0);
    expect(postsTo(mock, '/billing')).toHaveLength(0);

    await openConfigureDialog();
    await userEvent.click(
      screen.getByRole('checkbox', { name: billingMessages.autoRecharge.toggleLabel }),
    );
    const amountInput = screen.getByLabelText(billingMessages.autoRecharge.amountLabel);
    const thresholdInput = screen.getByLabelText(billingMessages.autoRecharge.thresholdLabel);
    await userEvent.clear(amountInput);
    await userEvent.type(amountInput, '9,99');
    await userEvent.clear(thresholdInput);
    await userEvent.type(thresholdInput, '4,99');
    await userEvent.click(
      screen.getByRole('checkbox', { name: billingMessages.autoRecharge.consentLabel }),
    );
    await userEvent.click(
      screen.getByRole('button', { name: billingMessages.autoRecharge.saveAction }),
    );

    expect(
      await screen.findByText(billingMessages.autoRecharge.errors.autoAmountBelowMinimum),
    ).toBeInTheDocument();
    expect(
      screen.getByText(billingMessages.autoRecharge.errors.autoThresholdBelowMinimum),
    ).toBeInTheDocument();
    expect(putsTo(mock, '/billing/auto-recharge')).toHaveLength(0);
  });

  it('requires explicit consent and keeps manual minimums out of the way', async () => {
    const mock = setBillingMock();

    renderSection(fixtureWallet);

    await openConfigureDialog();
    await userEvent.click(
      screen.getByRole('checkbox', { name: billingMessages.autoRecharge.toggleLabel }),
    );
    const amountInput = screen.getByLabelText(billingMessages.autoRecharge.amountLabel);
    const thresholdInput = screen.getByLabelText(billingMessages.autoRecharge.thresholdLabel);
    await userEvent.clear(amountInput);
    await userEvent.type(amountInput, '25,50');
    await userEvent.clear(thresholdInput);
    await userEvent.type(thresholdInput, '5.5');
    await userEvent.click(
      screen.getByRole('button', { name: billingMessages.autoRecharge.saveAction }),
    );

    expect(
      await screen.findByText(billingMessages.autoRecharge.errors.consentRequired),
    ).toBeInTheDocument();
    expect(putsTo(mock, '/billing/auto-recharge')).toHaveLength(0);

    await userEvent.click(
      screen.getByRole('checkbox', { name: billingMessages.autoRecharge.consentLabel }),
    );
    await userEvent.click(
      screen.getByRole('button', { name: billingMessages.autoRecharge.saveAction }),
    );

    await waitFor(() => expect(putsTo(mock, '/billing/auto-recharge')).toHaveLength(1));
    const request = putsTo(mock, '/billing/auto-recharge')[0];
    expect(request?.data).toEqual({
      enabled: true,
      amount: '25.500000000000',
      threshold: '5.500000000000',
      consent_version: '2026-10-30',
    });
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-billing-fixture');
    expect(await screen.findByText(billingMessages.autoRecharge.saved)).toBeInTheDocument();
  });

  it('disables explicitly and shows the compact disable note', async () => {
    const mock = setBillingMock();

    renderSection(walletWith({}, { enabled: true, consent_version: '2026-10-30' }));

    await openConfigureDialog();
    await userEvent.click(
      screen.getByRole('checkbox', { name: billingMessages.autoRecharge.toggleLabel }),
    );
    expect(screen.getByText(billingMessages.autoRecharge.disableNote)).toBeInTheDocument();
    await userEvent.click(
      screen.getByRole('button', { name: billingMessages.autoRecharge.saveAction }),
    );

    await waitFor(() => expect(putsTo(mock, '/billing/auto-recharge')).toHaveLength(1));
    expect(putsTo(mock, '/billing/auto-recharge')[0]?.data).toEqual({
      enabled: false,
      amount: null,
      threshold: null,
      consent_version: '2026-10-30',
    });
  });

  it('keeps an in-flight charge read-only without faking success', async () => {
    const mock = setBillingMock();

    renderSection(walletWith({}, { state: 'submitting' }));

    expect(
      await screen.findByText(billingMessages.autoRecharge.state.submitting),
    ).toBeInTheDocument();
    await openConfigureDialog();
    expect(screen.getByLabelText(billingMessages.autoRecharge.amountLabel)).toBeDisabled();
    expect(
      screen.getByRole('button', { name: billingMessages.autoRecharge.saveAction }),
    ).toBeDisabled();
    expect(screen.queryByText(billingMessages.autoRecharge.saved)).toBeNull();
    expect(putsTo(mock, '/billing/auto-recharge')).toHaveLength(0);
  });

  it('keeps an unknown outcome read-only and visible', async () => {
    const mock = setBillingMock();

    renderSection(walletWith({}, { state: 'unknown' }));

    expect(await screen.findByText(billingMessages.autoRecharge.state.unknown)).toBeInTheDocument();
    await openConfigureDialog();
    expect(
      screen.getByRole('button', { name: billingMessages.autoRecharge.saveAction }),
    ).toBeDisabled();
    expect(screen.queryByText(billingMessages.autoRecharge.saved)).toBeNull();
    expect(putsTo(mock, '/billing/auto-recharge')).toHaveLength(0);
  });
});

describe('disable at any time', () => {
  it.each(['submitting', 'pending', 'unknown'] as const)(
    'sends one disable update during %s without consent, minimums or payments',
    async (state) => {
      const mock = setBillingMock();

      renderSection(
        walletWith(
          { payments_configured: false, payment_method_configured: false },
          { enabled: true, state, consent_version: '2026-09-01' },
        ),
      );

      expect(
        await screen.findByText(billingMessages.autoRecharge.state[state]),
      ).toBeInTheDocument();
      expect(putsTo(mock, '/billing/auto-recharge')).toHaveLength(0);
      expect(
        screen.getByRole('button', { name: billingMessages.autoRecharge.disableAction }),
      ).toBeEnabled();
      expect(screen.getByText(billingMessages.autoRecharge.disableActionNote)).toBeInTheDocument();

      await openConfigureDialog();
      expect(screen.getByLabelText(billingMessages.autoRecharge.amountLabel)).toBeDisabled();
      expect(screen.getByLabelText(billingMessages.autoRecharge.thresholdLabel)).toBeDisabled();
      expect(
        screen.getByRole('checkbox', { name: billingMessages.autoRecharge.toggleLabel }),
      ).toBeDisabled();
      expect(
        screen.getByRole('button', { name: billingMessages.autoRecharge.saveAction }),
      ).toBeDisabled();
      expect(screen.getByText(billingMessages.autoRecharge.disableNote)).toBeInTheDocument();

      await closeConfigureDialog();

      await userEvent.click(
        screen.getByRole('button', { name: billingMessages.autoRecharge.disableAction }),
      );

      await waitFor(() => expect(putsTo(mock, '/billing/auto-recharge')).toHaveLength(1));
      expect(putsTo(mock, '/billing/auto-recharge')[0]?.data).toEqual({
        enabled: false,
        amount: null,
        threshold: null,
        consent_version: '2026-09-01',
      });
      expect(await screen.findByText(billingMessages.autoRecharge.disabled)).toBeInTheDocument();
      expect(screen.queryByText(billingMessages.autoRecharge.disableNote)).toBeNull();
    },
  );

  it('defends the disable action against a double click', async () => {
    const mock = setBillingMock();

    renderSection(walletWith({}, { enabled: true }));

    const button = screen.getByRole('button', {
      name: billingMessages.autoRecharge.disableAction,
    });
    fireEvent.click(button);
    fireEvent.click(button);

    await waitFor(() => expect(putsTo(mock, '/billing/auto-recharge')).toHaveLength(1));
    expect(await screen.findByText(billingMessages.autoRecharge.disabled)).toBeInTheDocument();
    expect(putsTo(mock, '/billing/auto-recharge')).toHaveLength(1);
  });

  it('keeps the enabled truth and shows a friendly error when the disable fails', async () => {
    const mock = setBillingMock({ autoRecharge: { status: 500 } });

    renderSection(walletWith({}, { enabled: true }));

    await userEvent.click(
      screen.getByRole('button', { name: billingMessages.autoRecharge.disableAction }),
    );

    expect(await screen.findByText(commonMessages.errors.server)).toBeInTheDocument();
    expect(screen.queryByText(billingMessages.autoRecharge.disabled)).toBeNull();
    expect(screen.getByText(billingMessages.autoRecharge.disableActionNote)).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: billingMessages.autoRecharge.disableAction }),
    ).toBeEnabled();
    expect(putsTo(mock, '/billing/auto-recharge')).toHaveLength(1);
  });

  it('never allows enabling while an outcome is pending', async () => {
    const mock = setBillingMock();

    renderSection(walletWith({ payments_configured: false }, { state: 'pending' }));

    await openConfigureDialog();
    const toggle = screen.getByRole('checkbox', { name: billingMessages.autoRecharge.toggleLabel });
    expect(toggle).toBeDisabled();
    await userEvent.click(toggle);
    expect(toggle).not.toBeChecked();
    expect(
      screen.getByRole('button', { name: billingMessages.autoRecharge.saveAction }),
    ).toBeDisabled();
    expect(putsTo(mock, '/billing/auto-recharge')).toHaveLength(0);
    expect(postsTo(mock, '/billing')).toHaveLength(0);
  });
});

describe('configure dialog lifecycle', () => {
  it('returns focus to the configure action after an explicit close', async () => {
    setBillingMock();

    renderSection(fixtureWallet);

    const configure = await screen.findByRole('button', {
      name: billingMessages.autoRecharge.configureAction,
    });
    await userEvent.click(configure);
    await screen.findByRole('dialog', { name: billingMessages.autoRecharge.dialogTitle });
    await closeConfigureDialog();
    expect(configure).toHaveFocus();
  });

  it('keeps the off-session consent detail in a disclosure inside the dialog', async () => {
    setBillingMock();

    renderSection(fixtureWallet);

    await openConfigureDialog();
    const summary = screen.getByText(billingMessages.autoRecharge.consentDetailsTitle);
    expect(summary).toBeInTheDocument();
    expect(summary.parentElement?.tagName).toBe('DETAILS');
    const consentNote = screen.getByText(billingMessages.autoRecharge.consentNote);
    expect(consentNote).toBeInTheDocument();
    expect(consentNote).toHaveTextContent(/una sola ricarica per volta/);
    expect(consentNote).toHaveTextContent(/senza una nuova conferma/);
    expect(consentNote).toHaveTextContent(/può partire subito dopo l'attivazione/);
    expect(consentNote).toHaveTextContent(/credito nominale/);
    expect(consentNote).toHaveTextContent(/IVA/);
    expect(consentNote).toHaveTextContent(/La banca può comunque richiedere una conferma/);
    expect(consentNote).toHaveTextContent(/in qualsiasi momento/);
    expect(consentNote).toHaveTextContent(/già autorizzato può ancora completarsi/);
    expect(
      screen.getByRole('checkbox', { name: billingMessages.autoRecharge.consentLabel }),
    ).toBeInTheDocument();
  });
});

describe('payment method setup', () => {
  it('starts the setup on click and links only the trusted hosted url', async () => {
    const mock = setBillingMock();

    renderSection(walletWith({ payment_method_configured: false }));

    expect(postsTo(mock, '/payment-methods/setup')).toHaveLength(0);
    await openConfigureDialog();
    await userEvent.click(
      screen.getByRole('button', { name: billingMessages.paymentMethod.action }),
    );

    expect(
      await screen.findByRole('link', { name: billingMessages.paymentMethod.readyAction }),
    ).toHaveAttribute('href', 'https://checkout.stripe.com/setup/cs_test_fixture');
    const request = postsTo(mock, '/payment-methods/setup')[0];
    expect(request?.data).toEqual({ consent_version: '2026-10-30' });
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-billing-fixture');
  });

  it('refuses an untrusted setup url without opening anything', async () => {
    setBillingMock({ setupUrl: 'javascript:alert(1)' });

    renderSection(walletWith({ payment_method_configured: false }));

    await openConfigureDialog();
    await userEvent.click(
      screen.getByRole('button', { name: billingMessages.paymentMethod.action }),
    );

    expect(await screen.findByText(billingMessages.paymentMethod.invalidUrl)).toBeInTheDocument();
    expect(
      screen.queryByRole('link', { name: billingMessages.paymentMethod.readyAction }),
    ).toBeNull();
  });

  it('does not offer setup while payments are unconfigured', async () => {
    const mock = setBillingMock();

    renderSection(walletWith({ payments_configured: false, payment_method_configured: false }));

    await openConfigureDialog();
    expect(
      screen.getByRole('button', { name: billingMessages.paymentMethod.action }),
    ).toBeDisabled();
    await waitFor(() => expect(postsTo(mock, '/payment-methods/setup')).toHaveLength(0));
    expect(screen.getByText(billingMessages.paymentMethod.consentNote)).toHaveTextContent(
      'Il collegamento non comporta addebiti.',
    );
    expect(screen.queryByText(/dati della carta|carta restano/i)).toBeNull();
    expect(screen.queryByText(/Stripe Tax/i)).toBeNull();
    expect(screen.queryByText(/nessun addebito a catena/)).toBeNull();
  });
});
