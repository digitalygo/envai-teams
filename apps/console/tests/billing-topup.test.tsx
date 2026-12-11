import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import billingMessages from '../messages/it/billing.json';
import { TopupDialog } from '@/components/billing/topup-dialog';
import { renderWithProviders } from './helpers';
import {
  billingCompanyId,
  billingRequests,
  billingUserId,
  setBillingMock,
  type BillingMockApi,
} from './billing-fixtures';
import { headerValue } from './mock-api';

function renderDialog(onClose = vi.fn(), companyId = billingCompanyId) {
  return {
    onClose,
    ...renderWithProviders(
      <TopupDialog open companyId={companyId} userId={billingUserId} onClose={onClose} />,
    ),
  };
}

function postsTo(mock: BillingMockApi, fragment: string) {
  return billingRequests(mock.requests, fragment).filter((request) => request.method === 'post');
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe('manual top-up quote', () => {
  it('never posts on mount and quotes only after an explicit click', async () => {
    const mock = setBillingMock();

    renderDialog();

    expect(await screen.findByText(billingMessages.topup.dialogTitle)).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText(billingMessages.topup.amountLabel), '100,00');
    expect(postsTo(mock, '/billing/top-up-quotes')).toHaveLength(0);

    await userEvent.click(screen.getByRole('button', { name: billingMessages.topup.quoteAction }));

    await waitFor(() => expect(postsTo(mock, '/billing/top-up-quotes')).toHaveLength(1));
    const request = postsTo(mock, '/billing/top-up-quotes')[0];
    expect(request?.data).toEqual({ credit_amount: '100.000000000000' });
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-billing-fixture');
  });

  it('shows nominal credit and the total excluding VAT without fee breakdown or tax branding', async () => {
    setBillingMock();

    renderDialog();

    await userEvent.type(screen.getByLabelText(billingMessages.topup.amountLabel), '100,00');
    await userEvent.click(screen.getByRole('button', { name: billingMessages.topup.quoteAction }));

    const dialog = within(screen.getByRole('dialog'));
    expect(await dialog.findByText(/105,50 €/)).toBeInTheDocument();
    expect(dialog.getByText(/100,00 €/)).toBeInTheDocument();
    expect(dialog.getByText(billingMessages.topup.quoteCreditLabel)).toBeInTheDocument();
    const beforeTaxLabel = dialog.getByText(billingMessages.topup.quoteBeforeTaxLabel);
    expect(beforeTaxLabel).toHaveTextContent('Totale IVA esclusa');
    expect(beforeTaxLabel.closest('dl')).not.toBeNull();
    expect(dialog.queryByText('5,50 €')).toBeNull();
    expect(dialog.queryByText(/Stripe Tax|Calcolata da/)).toBeNull();
    expect(dialog.queryByText(/Il preventivo non addebita nulla/)).toBeNull();
    expect(dialog.queryByText(/Importo in euro/)).toBeNull();
    expect(dialog.queryByText(/fee|margine|provider/i)).toBeNull();
    expect(screen.getByRole('dialog').getAttribute('aria-describedby')).toBeNull();
  });

  it('accepts manual amounts below ten euros and keeps cents precision only', async () => {
    const mock = setBillingMock();

    renderDialog();

    const input = screen.getByLabelText(billingMessages.topup.amountLabel);
    await userEvent.type(input, '0.003');
    await userEvent.click(screen.getByRole('button', { name: billingMessages.topup.quoteAction }));

    const tooPrecise = billingMessages.topup.errors.creditAmountTooPrecise;
    expect(await screen.findByRole('alert')).toHaveTextContent(tooPrecise);
    expect(within(input.parentElement as HTMLElement).getByText(tooPrecise)).toBeInTheDocument();
    expect(postsTo(mock, '/billing/top-up-quotes')).toHaveLength(0);

    await userEvent.clear(input);
    await userEvent.type(input, '5,00');
    await userEvent.click(screen.getByRole('button', { name: billingMessages.topup.quoteAction }));
    await waitFor(() => expect(postsTo(mock, '/billing/top-up-quotes')).toHaveLength(1));
    expect(screen.queryByText(tooPrecise)).toBeNull();
  });

  it('reports a failed quote once without automatic retries', async () => {
    const mock = setBillingMock({
      quote: { status: 500, body: {} },
    });

    renderDialog();

    await userEvent.type(screen.getByLabelText(billingMessages.topup.amountLabel), '10,00');
    await userEvent.click(screen.getByRole('button', { name: billingMessages.topup.quoteAction }));

    expect(await screen.findByRole('alert')).toBeInTheDocument();
    await waitFor(() => expect(postsTo(mock, '/billing/top-up-quotes')).toHaveLength(1));
    expect(postsTo(mock, '/billing/top-up-quotes')).toHaveLength(1);
  });

  it('drops the quote as soon as the amount is edited and quotes again on demand', async () => {
    const mock = setBillingMock();

    renderDialog();

    const input = screen.getByLabelText(billingMessages.topup.amountLabel);
    await userEvent.type(input, '100,00');
    await userEvent.click(screen.getByRole('button', { name: billingMessages.topup.quoteAction }));
    expect(await screen.findByText(/105,50 €/)).toBeInTheDocument();

    await userEvent.clear(input);
    await userEvent.type(input, '50,00');

    expect(screen.queryByText(billingMessages.topup.quoteBeforeTaxLabel)).toBeNull();
    expect(screen.queryByRole('button', { name: billingMessages.topup.editAction })).toBeNull();
    expect(
      screen.getByRole('button', { name: billingMessages.topup.quoteAction }),
    ).toBeInTheDocument();
    expect(postsTo(mock, '/billing/top-up-quotes')).toHaveLength(1);

    await userEvent.click(screen.getByRole('button', { name: billingMessages.topup.quoteAction }));

    await waitFor(() => expect(postsTo(mock, '/billing/top-up-quotes')).toHaveLength(2));
    expect(postsTo(mock, '/billing/top-up-quotes')[1]?.data).toEqual({
      credit_amount: '50.000000000000',
    });
  });

  it('ignores a late quote response after the company scope changed', async () => {
    const mock = setBillingMock({
      quote: { status: 200, body: { data: null }, delayMs: 150 },
    });

    const { rerender } = renderDialog();

    await userEvent.type(screen.getByLabelText(billingMessages.topup.amountLabel), '10,00');
    await userEvent.click(screen.getByRole('button', { name: billingMessages.topup.quoteAction }));
    rerender(<TopupDialog open companyId="cmp_altra" userId={billingUserId} onClose={vi.fn()} />);

    await waitFor(() => expect(postsTo(mock, '/billing/top-up-quotes')).toHaveLength(1));
    await new Promise((resolve) => setTimeout(resolve, 250));
    expect(screen.queryByText(billingMessages.topup.quoteBeforeTaxLabel)).toBeNull();
  });
});

describe('top-up checkout handoff', () => {
  it('starts the checkout only after confirmation and links only trusted urls', async () => {
    const mock = setBillingMock();

    renderDialog();

    await userEvent.type(screen.getByLabelText(billingMessages.topup.amountLabel), '100,00');
    await userEvent.click(screen.getByRole('button', { name: billingMessages.topup.quoteAction }));
    await screen.findByText(/105,50 €/);
    expect(postsTo(mock, '/billing/top-ups')).toHaveLength(0);

    await userEvent.click(
      screen.getByRole('button', { name: billingMessages.topup.continueAction }),
    );

    const link = await screen.findByRole('link', { name: billingMessages.topup.checkoutAction });
    expect(
      screen.getByText(`${billingMessages.topup.quoteCreditLabel}: 100,00 €`),
    ).toBeInTheDocument();
    expect(link).toHaveAttribute('href', 'https://checkout.stripe.com/c/pay/cs_test_fixture');
    expect(link).toHaveAttribute('rel', 'noopener noreferrer');
    const request = postsTo(mock, '/billing/top-ups')[0];
    expect(request?.data).toEqual({
      credit_amount: '100.000000000000',
      quote_version: 'quote-v1',
    });
    expect(headerValue(request?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-billing-fixture');
  });

  it('never opens an unsafe checkout url and explains it', async () => {
    setBillingMock({
      checkoutUrl: 'https://evil.example/pay',
    });

    renderDialog();

    await userEvent.type(screen.getByLabelText(billingMessages.topup.amountLabel), '10,00');
    await userEvent.click(screen.getByRole('button', { name: billingMessages.topup.quoteAction }));
    await screen.findByText(/10,55 €/);
    await userEvent.click(
      screen.getByRole('button', { name: billingMessages.topup.continueAction }),
    );

    expect(await screen.findByText(billingMessages.topup.invalidCheckoutUrl)).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: billingMessages.topup.checkoutAction })).toBeNull();
  });

  it('never claims a charge from the success redirect', async () => {
    setBillingMock();

    renderDialog();

    await userEvent.type(screen.getByLabelText(billingMessages.topup.amountLabel), '10,00');
    await userEvent.click(screen.getByRole('button', { name: billingMessages.topup.quoteAction }));
    await screen.findByText(/10,55 €/);
    await userEvent.click(
      screen.getByRole('button', { name: billingMessages.topup.continueAction }),
    );

    expect(
      await screen.findByRole('link', { name: billingMessages.topup.checkoutAction }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(`${billingMessages.topup.quoteCreditLabel}: 10,00 €`),
    ).toBeInTheDocument();
    expect(screen.queryByText(billingMessages.autoRecharge.saved)).toBeNull();
    expect(screen.queryByText(/accreditato|pagamento riuscito|addebito riuscito/i)).toBeNull();
  });
});
