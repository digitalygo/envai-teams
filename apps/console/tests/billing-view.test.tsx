import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import billingMessages from '../messages/it/billing.json';
import commonMessages from '../messages/it/common.json';
import shellMessages from '../messages/it/shell.json';
import tenancyMessages from '../messages/it/tenancy.json';
import { BillingView } from '@/components/billing/billing-view';
import { ManagementShell } from '@/components/shell/management-shell';
import { fetchMe } from '@/lib/auth/service';
import { renderWithProviders, testCompany, testProject, testUser, unverifiedUser } from './helpers';
import {
  billingRequests,
  disabledWallet,
  fixtureTransaction,
  fixtureWallet,
  negativeWallet,
  reviewWallet,
  setBillingMock,
  tinyWallet,
  unknownReasonWallet,
  unconfiguredWallet,
  fixtureTopupTransaction,
  type BillingMockApi,
} from './billing-fixtures';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  push: vi.fn(),
  pathname: '/settings/company/billing',
  searchParams: new URLSearchParams(''),
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: navigation.replace,
    push: navigation.push,
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
  usePathname: () => navigation.pathname,
  useSearchParams: () => navigation.searchParams,
}));

vi.mock('@/lib/auth/service', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/auth/service')>();
  return { ...actual, fetchMe: vi.fn() };
});

const mockedFetchMe = vi.mocked(fetchMe);

function renderBilling() {
  return renderWithProviders(
    <ManagementShell projectScoped={false}>
      <BillingView />
    </ManagementShell>,
  );
}

function postRequests(mock: BillingMockApi) {
  return mock.requests.filter((request) => request.method === 'post');
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.pathname = '/settings/company/billing';
  navigation.searchParams = new URLSearchParams('');
  mockedFetchMe.mockResolvedValue(testUser);
});

describe('billing page states', () => {
  it('shows the loading state before the wallet arrives', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: { status: 200, body: { data: fixtureWallet }, delayMs: 250 },
    });

    renderBilling();

    expect(await screen.findByText(billingMessages.states.loading)).toBeInTheDocument();
    expect(await screen.findByText('1.234,06 €')).toBeInTheDocument();
  });

  it('reports the wallet read failure and retries only on demand', async () => {
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: { status: 500, body: {} },
    });

    renderBilling();

    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(billingRequests(mock.requests, '/billing/wallet')).toHaveLength(1);

    const retry = screen.getByRole('button', { name: 'Riprova' });
    await userEvent.click(retry);
    await waitFor(() => expect(billingRequests(mock.requests, '/billing/wallet')).toHaveLength(2));
  });

  it('shows the empty companies state without touching billing endpoints', async () => {
    const mock = setBillingMock({ companies: [], projects: [] });

    renderBilling();

    expect(await screen.findByText(billingMessages.states.emptyCompaniesTitle)).toBeInTheDocument();
    expect(billingRequests(mock.requests, '/billing')).toHaveLength(0);
    expect(billingRequests(mock.requests, '/spend-limit')).toHaveLength(0);
  });

  it('reports an explicitly missing company instead of inventing one', async () => {
    navigation.searchParams = new URLSearchParams('company=cmp_mancante');
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
    });

    renderBilling();

    expect(
      await screen.findByText(tenancyMessages.states.companyNotFoundTitle),
    ).toBeInTheDocument();
    expect(screen.queryByText(billingMessages.states.emptyCompaniesTitle)).toBeNull();
    expect(billingRequests(mock.requests, '/billing')).toHaveLength(0);
    expect(mock.requests.filter((request) => request.url.includes('/billing/wallet'))).toHaveLength(
      0,
    );
  });

  it('keeps the wallet usable for an admin when the company has no projects', async () => {
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [],
      wallet: fixtureWallet,
    });

    renderBilling();

    expect(await screen.findByText('1.234,06 €')).toBeInTheDocument();
    expect(screen.queryByText(billingMessages.states.noProjectsTitle)).toBeNull();
    expect(billingRequests(mock.requests, '/spend-limit')).toHaveLength(0);
  });
});

describe('wallet presentation', () => {
  it('renders exact tiny sub-cent amounts instead of a rounded zero', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: tinyWallet,
    });

    renderBilling();

    expect(await screen.findByText('0,002 €')).toBeInTheDocument();
    expect(screen.queryByText('0,00 €')).not.toBeInTheDocument();
    expect(screen.queryByText('0,003000000000')).not.toBeInTheDocument();
    expect(screen.queryByText('0,003 €')).toBeNull();
    expect(screen.queryByText('0,001 €')).toBeNull();
  });

  it('signals a technically negative balance without inventing credit', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: negativeWallet,
    });

    renderBilling();

    expect(await screen.findByText(billingMessages.wallet.negativeNote)).toBeInTheDocument();
    const walletRegion = screen.getByRole('region', { name: billingMessages.wallet.title });
    const availableRow = within(walletRegion).getByText(
      billingMessages.wallet.availableLabel,
    ).parentElement;
    expect(within(availableRow as HTMLElement).getByText('-0,003 €')).toBeInTheDocument();
    expect(within(walletRegion).getAllByText('-0,003 €')).toHaveLength(1);
    expect(within(walletRegion).queryByText('Credito contabilizzato')).toBeNull();
    expect(within(walletRegion).queryByText('Riservato')).toBeNull();
  });

  it('states the disabled capability without showing a fabricated zero balance', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: disabledWallet,
    });

    renderBilling();

    expect(await screen.findByText(billingMessages.wallet.disabledTitle)).toBeInTheDocument();
    expect(screen.getAllByText('—')).toHaveLength(1);
    expect(screen.queryByText('Credito contabilizzato')).toBeNull();
    expect(screen.queryByText('0,00 €')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: billingMessages.topup.action })).toBeDisabled();
  });

  it('states unconfigured payments truthfully and keeps funding disabled', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: unconfiguredWallet,
    });

    renderBilling();

    expect(
      await screen.findByText(billingMessages.wallet.paymentsNotConfiguredTitle),
    ).toBeInTheDocument();
    expect(screen.getByText('1.234,06 €')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: billingMessages.topup.action })).toBeDisabled();
  });

  it('renders movement rows with nominal credit, final amount and VAT only', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: fixtureWallet,
      transactions: [fixtureTopupTransaction],
    });

    renderBilling();

    const list = await screen.findByRole('list', {
      name: billingMessages.transactions.tableLabel,
    });
    expect(
      await within(list).findByText(billingMessages.transactions.kind.topup_credit),
    ).toBeInTheDocument();
    expect(within(list).getAllByText('100,00 €').length).toBeGreaterThanOrEqual(1);
    expect(within(list).getByText('105,50 €')).toBeInTheDocument();
    expect(within(list).getByText('23,21 €')).toBeInTheDocument();
    expect(within(list).queryByText('5,50 €')).not.toBeInTheDocument();
    expect(within(list).queryByText(/fee|commissione/i)).not.toBeInTheDocument();
  });

  it('paginates movements without touching other pages on mount', async () => {
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: fixtureWallet,
      transactions: {
        status: 200,
        body: {
          data: [fixtureTransaction],
          links: {},
          meta: { current_page: 1, last_page: 3, per_page: 10, total: 25 },
        },
      },
    });

    renderBilling();

    await screen.findByText(billingMessages.transactions.kind.consumption);
    const transactionReads = billingRequests(mock.requests, '/billing/transactions');
    expect(transactionReads).toHaveLength(1);
    expect(transactionReads[0]?.params).toMatchObject({ page: 1 });

    await userEvent.click(screen.getByRole('button', { name: billingMessages.transactions.next }));
    await waitFor(() =>
      expect(billingRequests(mock.requests, '/billing/transactions')).toHaveLength(2),
    );
    expect(billingRequests(mock.requests, '/billing/transactions')[1]?.params).toMatchObject({
      page: 2,
    });
  });
});

describe('financial role rights', () => {
  it('never requests the wallet for an assigned company user', async () => {
    const mock = setBillingMock({
      companies: [[{ ...testCompany, role: 'user' }]],
      projects: [[testProject]],
      wallet: fixtureWallet,
    });

    renderBilling();

    expect(await screen.findByText(billingMessages.wallet.forbiddenNote)).toBeInTheDocument();
    expect(billingRequests(mock.requests, '/billing/wallet')).toHaveLength(0);
    expect(billingRequests(mock.requests, '/billing/transactions')).toHaveLength(0);
    expect(billingRequests(mock.requests, '/billing/top-up')).toHaveLength(0);
    expect(screen.queryByRole('button', { name: billingMessages.topup.action })).toBeNull();
    expect(billingRequests(mock.requests, '/spend-limit')).toHaveLength(0);
    expect(screen.queryByText(billingMessages.limits.title)).toBeNull();
    const projectSettingsLink = screen.getByRole('link', {
      name: billingMessages.limits.projectSettingsLink,
    });
    await waitFor(() =>
      expect(projectSettingsLink).toHaveAttribute(
        'href',
        `/settings/project?company=${testCompany.id}&project=${testProject.id}`,
      ),
    );
  });

  it('lets a super admin manage the wallet even without the company admin role', async () => {
    mockedFetchMe.mockResolvedValue({ ...testUser, is_super_admin: true });
    setBillingMock({
      companies: [[{ ...testCompany, role: 'user' }]],
      projects: [[testProject]],
      wallet: fixtureWallet,
    });

    renderBilling();

    expect(await screen.findByText('1.234,06 €')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: billingMessages.topup.action })).toBeEnabled();
  });

  it('sends no mutating request before any explicit user action', async () => {
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: fixtureWallet,
      transactions: [],
    });

    renderBilling();

    await screen.findByText('1.234,06 €');
    await screen.findByText(billingMessages.transactions.emptyTitle);
    expect(postRequests(mock)).toHaveLength(0);
    expect(mock.requests.filter((request) => request.method === 'put')).toHaveLength(0);
    expect(screen.getByRole('heading', { level: 1, name: billingMessages.title })).toBeVisible();
    expect(
      await screen.findByRole('link', { name: shellMessages.nav.fatturazione }),
    ).toHaveAttribute('href', `/settings/company/billing?company=${testCompany.id}`);
    expect(screen.getByRole('link', { name: shellMessages.nav.projectSettings })).toHaveAttribute(
      'href',
      `/settings/project?company=${testCompany.id}&project=${testProject.id}`,
    );
  });
});

describe('financial review state', () => {
  it('explains the review state without zeroing the real balance', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: reviewWallet,
    });

    renderBilling();

    expect(await screen.findByText(billingMessages.wallet.reviewTitle)).toBeInTheDocument();
    expect(screen.getByText(billingMessages.wallet.reviewReason.refundPartial)).toBeInTheDocument();
    expect(screen.getByText(billingMessages.wallet.reviewBody)).toBeInTheDocument();
    expect(screen.getByText('1.234,06 €')).toBeInTheDocument();
    expect(screen.queryByText('0,00 €')).not.toBeInTheDocument();
  });

  it('never displays a raw unknown review reason', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: unknownReasonWallet,
    });

    renderBilling();

    expect(
      await screen.findByText(billingMessages.wallet.reviewReason.unknown),
    ).toBeInTheDocument();
    expect(screen.queryByText('motivo_sconosciuto_42')).not.toBeInTheDocument();
  });

  it('shows no review banner for a normal wallet', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: fixtureWallet,
    });

    renderBilling();

    await screen.findByText('1.234,06 €');
    expect(screen.queryByText(billingMessages.wallet.reviewTitle)).toBeNull();
  });
});

describe('unverified email guard', () => {
  it('performs no wallet or funding call before the email is verified', async () => {
    mockedFetchMe.mockResolvedValue(unverifiedUser);
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: fixtureWallet,
    });

    renderBilling();

    expect(
      await screen.findByText(commonMessages.errors.titles.emailNotVerified),
    ).toBeInTheDocument();
    expect(screen.getByText(shellMessages.verification.title)).toBeInTheDocument();
    expect(billingRequests(mock.requests, '/billing')).toHaveLength(0);
    expect(mock.requests.filter((request) => request.url.includes('verification'))).toHaveLength(0);
  });
});

describe('concise billing presentation', () => {
  it('renders a concise page without inline auto top-up form or policy text', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: fixtureWallet,
      transactions: [],
    });

    renderBilling();

    expect(await screen.findByText('1.234,06 €')).toBeInTheDocument();
    expect(screen.getByText('Credito disponibile')).toBeInTheDocument();
    expect(screen.queryByText('Credito contabilizzato')).toBeNull();
    expect(screen.queryByText('Riservato')).toBeNull();
    expect(screen.queryByText('1.234,56 €')).toBeNull();
    expect(screen.queryByText('0,50 €')).toBeNull();
    expect(screen.queryByText(/Stripe Tax|Calcolata da/)).toBeNull();
    expect(
      screen.getByText(billingMessages.companyLabel.replace('{name}', testCompany.name)),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('checkbox', { name: billingMessages.autoRecharge.toggleLabel }),
    ).toBeNull();
    expect(screen.queryByText(billingMessages.autoRecharge.consentLabel)).toBeNull();
    expect(screen.queryByText(billingMessages.autoRecharge.consentNote)).toBeNull();
    expect(screen.queryByText(billingMessages.autoRecharge.disableNote)).toBeNull();
    expect(screen.queryByText(billingMessages.autoRecharge.amountLabel)).toBeNull();
    expect(screen.queryByText(/5,5/)).toBeNull();
    expect(
      screen.getByRole('button', { name: billingMessages.autoRecharge.configureAction }),
    ).toBeInTheDocument();
  });

  it('keeps project limits out of company billing', async () => {
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: fixtureWallet,
    });

    renderBilling();

    await screen.findByText('1.234,06 €');
    expect(screen.queryByText(billingMessages.limits.title)).toBeNull();
    expect(billingRequests(mock.requests, '/spend-limit')).toHaveLength(0);
  });

  it('opens the recharge dialog from the card and returns focus after closing', async () => {
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: fixtureWallet,
      transactions: [],
    });

    renderBilling();

    const trigger = await screen.findByRole('button', { name: billingMessages.topup.action });
    await userEvent.click(trigger);
    expect(
      await screen.findByRole('dialog', { name: billingMessages.topup.dialogTitle }),
    ).toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: billingMessages.topup.cancel }));

    await waitFor(() => expect(screen.queryByText(billingMessages.topup.quoteAction)).toBeNull());
    expect(trigger).toHaveFocus();
  });

  it('uses a compact accessible refresh, updates wallet and transactions, and never writes', async () => {
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      wallet: fixtureWallet,
      transactions: {
        status: 200,
        delayMs: 300,
        body: {
          data: [fixtureTransaction],
          links: { first: null, last: null, prev: null, next: null },
          meta: { current_page: 1, from: 1, last_page: 1, per_page: 10, to: 1, total: 1 },
        },
      },
    });

    renderBilling();

    expect(await screen.findByRole('heading', { level: 1, name: 'Fatturazione' })).toBeVisible();
    expect(screen.queryByRole('navigation', { name: 'Percorso' })).not.toBeInTheDocument();
    expect(await screen.findByRole('list', { name: 'Transazioni' })).toBeVisible();
    expect(screen.getByRole('heading', { level: 2, name: 'Transazioni' })).toBeVisible();
    expect(billingRequests(mock.requests, '/billing/wallet')).toHaveLength(1);
    expect(billingRequests(mock.requests, '/billing/transactions')).toHaveLength(1);

    const refresh = screen.getByRole('button', { name: billingMessages.refresh });
    expect(refresh).toHaveAttribute('title', billingMessages.refresh);
    expect(refresh).toHaveTextContent(/^$/);
    expect(refresh).toBeEnabled();

    await userEvent.click(refresh);
    await waitFor(() => expect(refresh).toBeDisabled());

    await waitFor(() => expect(billingRequests(mock.requests, '/billing/wallet')).toHaveLength(2));
    await waitFor(() =>
      expect(billingRequests(mock.requests, '/billing/transactions')).toHaveLength(2),
    );
    await waitFor(() => expect(refresh).toBeEnabled());
    expect(postRequests(mock)).toHaveLength(0);
    expect(mock.requests.filter((request) => request.method === 'put')).toHaveLength(0);
  });
});
