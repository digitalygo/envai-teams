import type { QueryClient } from '@tanstack/react-query';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useLayoutEffect } from 'react';
import { createRoot } from 'react-dom/client';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import apikeysMessages from '../messages/it/apikeys.json';
import billingMessages from '../messages/it/billing.json';
import { fixtureKeySpendLimit } from './apikeys-fixtures';
import { ApiKeysView } from '@/components/apikeys/api-keys-view';
import { ApiError } from '@/lib/api/errors';
import { useSession } from '@/lib/auth/hooks';
import { getApiKeySpendLimit, updateApiKeySpendLimit } from '@/lib/billing/service';
import { apiKeysQueryKey, createApiKey, listApiKeys, revokeApiKey } from '@/lib/apikeys/service';
import type { ApiKeyMetadata } from '@/lib/apikeys/schemas';
import { confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';
import { ProjectProvider } from '@/lib/tenancy/project-context';
import { managementQueryKey } from '@/lib/tenancy/query-keys';
import {
  createProvidersWrapper,
  createTestQueryClient,
  renderWithProviders,
  secondaryCompany,
  secondaryProject,
  setTenancyMock,
  testCompany,
  testProject,
  testUser,
  unverifiedUser,
} from './helpers';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  push: vi.fn(),
  pathname: '/api-keys',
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

vi.mock('@/lib/apikeys/service', async () => {
  const actual =
    await vi.importActual<typeof import('@/lib/apikeys/service')>('@/lib/apikeys/service');
  return {
    ...actual,
    listApiKeys: vi.fn(),
    createApiKey: vi.fn(),
    revokeApiKey: vi.fn(),
  };
});

const mockedlistApiKeys = vi.mocked(listApiKeys);
const mockedCreate = vi.mocked(createApiKey);
const mockedRevoke = vi.mocked(revokeApiKey);

vi.mock('@/lib/billing/service', async () => {
  const actual =
    await vi.importActual<typeof import('@/lib/billing/service')>('@/lib/billing/service');
  return {
    ...actual,
    getApiKeySpendLimit: vi.fn(),
    updateApiKeySpendLimit: vi.fn(),
  };
});

const mockedGetApiKeySpendLimit = vi.mocked(getApiKeySpendLimit);
const mockedUpdateApiKeySpendLimit = vi.mocked(updateApiKeySpendLimit);

vi.mock('@/lib/auth/hooks', async () => {
  const actual = await vi.importActual<typeof import('@/lib/auth/hooks')>('@/lib/auth/hooks');
  return {
    ...actual,
    useSession: vi.fn(),
  };
});

const mockedUseSession = vi.mocked(useSession);

function sessionFor(user: typeof testUser | typeof unverifiedUser) {
  return {
    data: user,
    error: null,
    isFetchedAfterMount: true,
  } as unknown as ReturnType<typeof useSession>;
}

const syntheticToken = 'envai_sk_synthetic-view-test-token-not-real';

const activeKey: ApiKeyMetadata = {
  id: 'key_01j5viewactive0000000a',
  project_id: testProject.id,
  created_by_user_id: testUser.id,
  name: 'ci-deploy',
  scopes: ['completions:write'],
  expires_at: '2099-01-01T00:00:00.000000Z',
  revoked_at: null,
  created_at: '2026-10-01T09:00:00.000000Z',
};

const expiredKey: ApiKeyMetadata = {
  ...activeKey,
  id: 'key_01j5viewexpired000000b',
  name: 'export-one-shot',
  expires_at: '2020-01-01T00:00:00.000000Z',
};

const revokedKey: ApiKeyMetadata = {
  ...activeKey,
  id: 'key_01j5viewrevoked00000c',
  name: 'vecchia-integrazione',
  revoked_at: '2020-02-01T00:00:00.000000Z',
};

const createdKey: ApiKeyMetadata = {
  id: 'key_01j5viewcreated000000d',
  project_id: testProject.id,
  created_by_user_id: testUser.id,
  name: 'nuova-chiave',
  scopes: ['completions:write'],
  expires_at: '2099-01-01T00:00:00.000000Z',
  revoked_at: null,
  created_at: '2026-10-23T09:00:00.000000Z',
};

function deferred<Value>(): {
  promise: Promise<Value>;
  resolve: (value: Value) => void;
} {
  let resolve!: (value: Value) => void;
  const promise = new Promise<Value>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

type ReactActGlobal = typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean };

function readReactActEnvironment(): boolean | undefined {
  return (globalThis as ReactActGlobal).IS_REACT_ACT_ENVIRONMENT;
}

function writeReactActEnvironment(value: boolean | undefined) {
  (globalThis as ReactActGlobal).IS_REACT_ACT_ENVIRONMENT = value;
}

async function awaitMacrotasks(count = 2) {
  for (let task = 0; task < count; task += 1) {
    await new Promise((resolveTimer) => {
      setTimeout(resolveTimer, 0);
    });
  }
}

function CompletionDriver({
  generation,
  target,
  onTransition,
}: {
  generation: number;
  target: number;
  onTransition: () => void;
}) {
  useLayoutEffect(() => {
    if (generation === target) {
      onTransition();
    }
  }, [generation, target, onTransition]);
  return null;
}

function renderApiKeysView(user: typeof testUser = testUser) {
  mockedUseSession.mockReturnValue(sessionFor(user));
  return renderWithProviders(
    <ProjectProvider user={user}>
      <ApiKeysView />
    </ProjectProvider>,
  );
}

function createSuccess(payload: ApiKeyMetadata = createdKey, token = syntheticToken) {
  return vi.fn().mockImplementation(({ onToken }: { onToken: (token: string) => void }) => {
    onToken(token);
    return Promise.resolve(payload);
  });
}

function createDeferredWithToken(pending: Promise<ApiKeyMetadata>, token = syntheticToken) {
  return vi.fn().mockImplementationOnce(({ onToken }: { onToken: (token: string) => void }) =>
    pending.then((metadata) => {
      onToken(token);
      return metadata;
    }),
  );
}

type DialogBounds = { left: number; top: number; right: number; bottom: number };

function mockDialogBounds(dialog: HTMLElement, bounds: DialogBounds) {
  vi.spyOn(dialog, 'getBoundingClientRect').mockReturnValue({
    ...bounds,
    x: bounds.left,
    y: bounds.top,
    width: bounds.right - bounds.left,
    height: bounds.bottom - bounds.top,
    toJSON: () => ({}),
  } as DOMRect);
}

function revokeLabelFor(name: string): string {
  return apikeysMessages.list.revokeKey.replace('{name}', name);
}

function createDialog() {
  return screen.getByRole('dialog', { name: apikeysMessages.create.title });
}

function createSubmitButton() {
  return within(createDialog()).getByRole('button', { name: apikeysMessages.create.confirm });
}

function revokeDialog() {
  return screen.getByRole('dialog', { name: apikeysMessages.list.revokeTitle });
}

async function openCreateDialog(user: ReturnType<typeof userEvent.setup>) {
  await screen.findByRole('button', { name: apikeysMessages.create.submit });
  await user.click(screen.getByRole('button', { name: apikeysMessages.create.submit }));
}

function installLogSpies() {
  return ['log', 'info', 'warn', 'error', 'debug'].map((method) =>
    vi.spyOn(console, method as 'log').mockImplementation(() => {}),
  );
}

function expectTokenAbsentEverywhere(
  queryClient: QueryClient,
  logSpies: ReturnType<typeof installLogSpies>,
) {
  const queryDump = JSON.stringify(
    queryClient
      .getQueryCache()
      .getAll()
      .map((query) => query.state.data),
  );
  const mutationDump = JSON.stringify(
    queryClient
      .getMutationCache()
      .getAll()
      .map((mutation) => mutation.state),
  );
  expect(queryDump).not.toContain(syntheticToken);
  expect(mutationDump).not.toContain(syntheticToken);
  expect(sessionStorage.length).toBe(0);
  expect(localStorage.length).toBe(0);
  expect(window.location.search).not.toContain(syntheticToken);
  for (const spy of logSpies) {
    for (const call of spy.mock.calls) {
      expect(JSON.stringify(call)).not.toContain(syntheticToken);
    }
  }
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.pathname = '/api-keys';
  navigation.searchParams = new URLSearchParams(
    `company=${testCompany.id}&project=${testProject.id}`,
  );
  setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });
});

describe('ApiKeysView list', () => {
  it('renders the accessible header with the loading state', async () => {
    mockedlistApiKeys.mockReturnValue(new Promise(() => {}));
    renderApiKeysView();

    expect(
      await screen.findByRole('heading', { level: 1, name: apikeysMessages.title }),
    ).toBeInTheDocument();
    expect(screen.getByText(apikeysMessages.states.loading)).toBeInTheDocument();
    expect(mockedlistApiKeys).toHaveBeenCalledWith({
      projectId: testProject.id,
      signal: expect.anything(),
    });
  });

  it('defaults to active keys and shows every metadata state on demand', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([activeKey, expiredKey, revokedKey]);
    renderApiKeysView();

    expect(await screen.findByText('ci-deploy')).toBeInTheDocument();
    const toggle = screen.getByRole('switch', { name: apikeysMessages.list.showInactive });
    expect(toggle).not.toBeChecked();
    expect(screen.getByRole('status')).toHaveTextContent('1 chiave');
    expect(screen.queryByText('export-one-shot')).not.toBeInTheDocument();
    expect(screen.queryByText('vecchia-integrazione')).not.toBeInTheDocument();

    await user.click(toggle);
    expect(toggle).toBeChecked();
    expect(screen.getByRole('status')).toHaveTextContent('3 chiavi');
    expect(screen.getByText('export-one-shot')).toBeInTheDocument();
    expect(screen.getByText('vecchia-integrazione')).toBeInTheDocument();
    expect(screen.getByText(apikeysMessages.list.state.active)).toBeInTheDocument();
    expect(screen.getByText(apikeysMessages.list.state.expired)).toBeInTheDocument();
    expect(screen.getByText(apikeysMessages.list.state.revoked)).toBeInTheDocument();
    expect(screen.queryByText('completions:write')).not.toBeInTheDocument();
    expect(screen.queryByText(apikeysMessages.list.scopeColumn)).not.toBeInTheDocument();
    expect(screen.getByText(activeKey.id)).toBeInTheDocument();

    const revokeButtons = screen.getAllByRole('button', { name: revokeLabelFor(activeKey.name) });
    expect(revokeButtons).toHaveLength(1);
    expect(
      screen.queryByRole('button', { name: revokeLabelFor(expiredKey.name) }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: revokeLabelFor(revokedKey.name) }),
    ).not.toBeInTheDocument();
  });

  it('keeps the toggle available when the project only has inactive keys', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([revokedKey]);
    renderApiKeysView();

    expect(await screen.findByText(apikeysMessages.list.noActiveTitle)).toBeInTheDocument();
    const toggle = screen.getByRole('switch', { name: apikeysMessages.list.showInactive });
    await user.click(toggle);
    expect(screen.getByText(revokedKey.name)).toBeInTheDocument();
    await user.click(toggle);
    expect(screen.getByText(apikeysMessages.list.noActiveTitle)).toBeInTheDocument();
    expect(screen.queryByText(revokedKey.name)).not.toBeInTheDocument();
  });

  it('renders the empty state that points to the create form', async () => {
    mockedlistApiKeys.mockResolvedValue([]);
    renderApiKeysView();

    expect(await screen.findByText(apikeysMessages.list.emptyTitle)).toBeInTheDocument();
    expect(screen.getByText(apikeysMessages.list.emptyBody)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: apikeysMessages.create.submit })).toBeEnabled();
  });

  it('renders a key without expiry and falls back to raw unparseable dates', async () => {
    mockedlistApiKeys.mockResolvedValue([
      { ...activeKey, expires_at: null },
      {
        ...activeKey,
        id: 'key_01j5viewbroken000000e',
        name: 'date-rotta',
        expires_at: 'not-a-date',
      },
    ]);
    renderApiKeysView();

    expect(await screen.findByText(apikeysMessages.list.expiresNever)).toBeInTheDocument();
    expect(screen.getByText('date-rotta')).toBeInTheDocument();
    expect(screen.getByText('not-a-date')).toBeInTheDocument();
  });

  it('reports typed failures with a retry action', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockRejectedValueOnce(new ApiError('forbidden', 403));
    renderApiKeysView();

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Non hai i permessi per accedere a questa risorsa.',
    );
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    await user.click(screen.getByRole('button', { name: 'Riprova' }));

    expect(await screen.findByText('ci-deploy')).toBeInTheDocument();
  });

  it('renders nothing while the session is still loading', async () => {
    mockedUseSession.mockReturnValue({
      isFetchedAfterMount: false,
    } as unknown as ReturnType<typeof useSession>);
    renderApiKeysView();

    expect(
      screen.queryByRole('heading', { level: 1, name: apikeysMessages.title }),
    ).not.toBeInTheDocument();
  });

  it('offers the same management surface to assigned company members', async () => {
    navigation.searchParams = new URLSearchParams(
      `company=${secondaryCompany.id}&project=${secondaryProject.id}`,
    );
    setTenancyMock({
      companies: [[testCompany], [secondaryCompany]],
      projectsByCompany: {
        [testCompany.id]: [[testProject]],
        [secondaryCompany.id]: [[secondaryProject]],
      },
    });
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    renderApiKeysView();

    expect(await screen.findByText('ci-deploy')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: apikeysMessages.create.submit })).toBeEnabled();
    expect(screen.getByRole('button', { name: revokeLabelFor(activeKey.name) })).toBeEnabled();
    expect(mockedlistApiKeys).toHaveBeenCalledWith({
      projectId: secondaryProject.id,
      signal: expect.anything(),
    });
  });
});

describe('ApiKeysView create dialog', () => {
  it('opens the settings step with the create button without posting anything', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    renderApiKeysView();

    await openCreateDialog(user);
    const dialog = createDialog();
    expect(dialog).toHaveTextContent(apikeysMessages.create.scopeHint);
    expect(screen.getByLabelText(apikeysMessages.create.name)).toHaveValue('');
    expect(screen.getByLabelText(apikeysMessages.create.name)).toHaveFocus();
    expect(mockedCreate).not.toHaveBeenCalled();

    await user.click(within(dialog).getByRole('button', { name: apikeysMessages.cancel }));
    expect(screen.queryByRole('dialog', { name: apikeysMessages.create.title })).toBeNull();
    expect(mockedCreate).not.toHaveBeenCalled();
  });

  it('offers all eight presets in order and requires an explicit selection', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createSuccess());
    renderApiKeysView();

    await openCreateDialog(user);
    const expiration = screen.getByLabelText(apikeysMessages.create.expiration);
    expect(expiration).toHaveValue('');
    expect(
      within(expiration)
        .getAllByRole('option')
        .map((option) => (option as HTMLOptionElement).value),
    ).toEqual(['', '1h', '1d', '7d', '30d', '90d', '180d', '1y', 'never']);
    expect(
      within(expiration).getByRole('option', {
        name: apikeysMessages.create.expirationPlaceholder,
      }),
    ).toBeDisabled();
    expect(expiration).toBeRequired();

    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'chat-orario');
    await user.click(createSubmitButton());
    expect(screen.getByText(apikeysMessages.create.errors.expirationRequired)).toBeInTheDocument();
    expect(expiration).toHaveFocus();
    expect(mockedCreate).not.toHaveBeenCalled();
    await user.selectOptions(expiration, '1h');
    await user.click(createSubmitButton());

    await screen.findByDisplayValue(syntheticToken);
    expect(mockedCreate).toHaveBeenCalledWith({
      projectId: testProject.id,
      body: { name: 'chat-orario', expires_at: '1h' },
      onToken: expect.any(Function),
    });
  });

  it('focuses the name field when validation blocks the create', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    renderApiKeysView();

    await openCreateDialog(user);
    await user.click(createSubmitButton());

    expect(screen.getByText(apikeysMessages.create.errors.nameRequired)).toBeInTheDocument();
    expect(screen.getByText(apikeysMessages.create.errors.summary)).toBeInTheDocument();
    expect(screen.getByLabelText(apikeysMessages.create.name)).toHaveFocus();
    expect(mockedCreate).not.toHaveBeenCalled();
  });

  it('refuses a duplicate create submission before react state settles', async () => {
    const user = userEvent.setup();
    const pending = deferred<ApiKeyMetadata>();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementationOnce(() => pending.promise);
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'duplicata');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');

    const submit = createSubmitButton();
    fireEvent.click(submit);
    fireEvent.click(submit);
    fireEvent.submit(submit.closest('form') as HTMLFormElement);

    await waitFor(() => {
      expect(mockedCreate).toHaveBeenCalledTimes(1);
    });
    expect(mockedCreate).toHaveBeenCalledTimes(1);

    await act(async () => {
      pending.resolve(createdKey);
    });
    await act(async () => {});
    expect(mockedCreate).toHaveBeenCalledTimes(1);
  });

  it('blocks escape, backdrop and cancel while the create is pending', async () => {
    const user = userEvent.setup();
    const logSpies = installLogSpies();
    const pending = deferred<ApiKeyMetadata>();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createDeferredWithToken(pending.promise));
    const view = renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'in-corso');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());

    const dialog = createDialog();
    mockDialogBounds(dialog, { left: 120, top: 80, right: 568, bottom: 420 });
    fireEvent(dialog, new Event('cancel', { cancelable: true }));
    fireEvent.click(dialog, { clientX: 24, clientY: 360 });
    fireEvent.click(within(dialog).getByRole('button', { name: apikeysMessages.cancel }));
    expect(createDialog()).toBeInTheDocument();
    expect(mockedCreate).toHaveBeenCalledTimes(1);

    await act(async () => {
      pending.resolve(createdKey);
    });
    await act(async () => {});

    expect(screen.getByRole('dialog', { name: apikeysMessages.reveal.title })).toBeInTheDocument();
    expectTokenAbsentEverywhere(view.queryClient, logSpies);
    logSpies.forEach((spy) => spy.mockRestore());
  });

  it('cancels the create dialog with escape, keeps the draft and returns focus', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'bozza');
    fireEvent(createDialog(), new Event('cancel', { cancelable: true }));

    expect(screen.queryByRole('dialog', { name: apikeysMessages.create.title })).toBeNull();
    expect(screen.getByRole('button', { name: apikeysMessages.create.submit })).toHaveFocus();

    await openCreateDialog(user);
    expect(screen.getByLabelText(apikeysMessages.create.name)).toHaveValue('bozza');
  });

  it('wipes the revealed token and closes the dialog on pagehide', async () => {
    const user = userEvent.setup();
    const logSpies = installLogSpies();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createSuccess());
    const { queryClient } = renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());
    await screen.findByDisplayValue(syntheticToken);

    act(() => {
      window.dispatchEvent(new Event('pagehide'));
    });

    expect(screen.queryByDisplayValue(syntheticToken)).not.toBeInTheDocument();
    expect(screen.queryByRole('dialog')).toBeNull();
    expectTokenAbsentEverywhere(queryClient, logSpies);
    logSpies.forEach((spy) => spy.mockRestore());
  });

  it('never discloses a create that settles after a pagehide', async () => {
    const user = userEvent.setup();
    const logSpies = installLogSpies();
    const pending = deferred<ApiKeyMetadata>();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createDeferredWithToken(pending.promise));
    const view = renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());

    act(() => {
      window.dispatchEvent(new Event('pagehide'));
    });
    expect(screen.queryByRole('dialog', { name: apikeysMessages.create.title })).toBeNull();

    await act(async () => {
      pending.resolve(createdKey);
    });
    await act(async () => {});

    expect(document.body.textContent).not.toContain(syntheticToken);
    const [mutation] = view.queryClient.getMutationCache().getAll();
    expect(mutation?.state.status).toBe('success');
    expectTokenAbsentEverywhere(view.queryClient, logSpies);
    logSpies.forEach((spy) => spy.mockRestore());
  });
});

describe('ApiKeysView create form', () => {
  it('reports missing client validation without posting', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    renderApiKeysView();

    await screen.findByText(apikeysMessages.list.emptyTitle);
    await openCreateDialog(user);
    await user.click(createSubmitButton());

    expect(screen.getByText(apikeysMessages.create.errors.nameRequired)).toBeInTheDocument();
    expect(screen.getByText(apikeysMessages.create.errors.summary)).toBeInTheDocument();
    expect(mockedCreate).not.toHaveBeenCalled();
  });

  it('reports the 255 codepoint limit without posting', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    renderApiKeysView();

    await screen.findByText(apikeysMessages.list.emptyTitle);
    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), '🚀'.repeat(256));
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());

    expect(screen.getByText(apikeysMessages.create.errors.nameTooLong)).toBeInTheDocument();
    expect(mockedCreate).not.toHaveBeenCalled();
  });

  it('submits the contract body once despite repeated clicks', async () => {
    const user = userEvent.setup();
    const pending = deferred<ApiKeyMetadata>();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementationOnce(() => pending.promise);
    renderApiKeysView();

    await screen.findByText(apikeysMessages.list.emptyTitle);
    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());

    const pendingButton = within(createDialog()).getByRole('button', {
      name: apikeysMessages.create.pending,
    });
    expect(pendingButton).toBeDisabled();
    fireEvent.submit(pendingButton.closest('form') as HTMLFormElement);

    await act(async () => {
      pending.resolve(createdKey);
    });

    expect(mockedCreate).toHaveBeenCalledTimes(1);
    expect(mockedCreate).toHaveBeenCalledWith({
      projectId: testProject.id,
      body: { name: 'nuova-chiave', expires_at: '30d' },
      onToken: expect.any(Function),
    });
  });

  it('keeps the draft and shows the server field error on a rejected create', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockRejectedValue(
      new ApiError('validation', 422, { name: ['Nome già presente.'] }),
    );
    renderApiKeysView();

    await screen.findByText(apikeysMessages.list.emptyTitle);
    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'duplicata');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());

    expect(await screen.findByText('Nome già presente.')).toBeInTheDocument();
    expect(screen.getByLabelText(apikeysMessages.create.name)).toHaveValue('duplicata');
  });

  it('dismisses a failed create without reporting success and keeps the draft', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockRejectedValue(new ApiError('network'));
    renderApiKeysView();

    await screen.findByText(apikeysMessages.list.emptyTitle);
    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());

    expect(await screen.findByText('Connessione assente')).toBeInTheDocument();
    expect(screen.queryByText(apikeysMessages.reveal.title)).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: apikeysMessages.dismiss }));
    expect(screen.queryByText('Connessione assente')).not.toBeInTheDocument();
    expect(screen.getByLabelText(apikeysMessages.create.name)).toHaveValue('nuova-chiave');
  });
});

describe('ApiKeysView token reveal', () => {
  it('shows the token exactly once and never puts it in caches, storage, URL or logs', async () => {
    const user = userEvent.setup();
    const logSpies = installLogSpies();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createSuccess());
    const { queryClient } = renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());

    const tokenInput = await screen.findByLabelText(apikeysMessages.reveal.tokenLabel);
    expect(tokenInput).toHaveValue(syntheticToken);
    expect(screen.getAllByDisplayValue(syntheticToken)).toHaveLength(1);

    await waitFor(() => expect(mockedlistApiKeys).toHaveBeenCalledTimes(2));

    expectTokenAbsentEverywhere(queryClient, logSpies);
    logSpies.forEach((spy) => spy.mockRestore());
  });

  it('submits the selected expiration in the contract body', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createSuccess());
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'annuale');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '1y');
    await user.click(createSubmitButton());

    await screen.findByLabelText(apikeysMessages.reveal.tokenLabel);
    expect(mockedCreate).toHaveBeenCalledWith({
      projectId: testProject.id,
      body: { name: 'annuale', expires_at: '1y' },
      onToken: expect.any(Function),
    });
  });

  it('ignores a select change that does not match an allowed expiration', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createSuccess());
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'impostata');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    fireEvent.change(screen.getByLabelText(apikeysMessages.create.expiration), {
      target: { value: '5d' },
    });
    await user.click(createSubmitButton());

    await screen.findByLabelText(apikeysMessages.reveal.tokenLabel);
    expect(mockedCreate).toHaveBeenCalledWith({
      projectId: testProject.id,
      body: { name: 'impostata', expires_at: '30d' },
      onToken: expect.any(Function),
    });
  });

  it('clears the token on explicit dismissal and never redisplays it after refetch', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createSuccess());
    const { queryClient } = renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());
    await screen.findByDisplayValue(syntheticToken);

    await user.click(screen.getByRole('button', { name: apikeysMessages.reveal.dismiss }));
    expect(screen.queryByDisplayValue(syntheticToken)).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: apikeysMessages.create.submit })).toHaveFocus();

    mockedlistApiKeys.mockResolvedValue([createdKey]);
    await act(async () => {
      await queryClient.invalidateQueries({
        queryKey: apiKeysQueryKey({ companyId: testCompany.id, projectId: testProject.id }),
      });
    });

    expect(await screen.findByText('nuova-chiave')).toBeInTheDocument();
    expect(screen.queryByDisplayValue(syntheticToken)).not.toBeInTheDocument();
  });

  it('copies the token with the clipboard when the context is secure', async () => {
    const user = userEvent.setup();
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    Object.defineProperty(window, 'isSecureContext', { value: true, configurable: true });
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createSuccess());
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());
    await screen.findByDisplayValue(syntheticToken);

    await user.click(screen.getByRole('button', { name: apikeysMessages.reveal.copy }));

    await waitFor(() =>
      expect(screen.getByText(apikeysMessages.reveal.copied)).toBeInTheDocument(),
    );
    expect(writeText).toHaveBeenCalledWith(syntheticToken);
    Reflect.deleteProperty(window, 'isSecureContext');
    Reflect.deleteProperty(navigator, 'clipboard');
  });

  it('falls back to manual selection when the clipboard is unavailable', async () => {
    const user = userEvent.setup();
    Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true });
    Object.defineProperty(window, 'isSecureContext', { value: false, configurable: true });
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createSuccess());
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());
    await screen.findByDisplayValue(syntheticToken);

    await user.click(screen.getByRole('button', { name: apikeysMessages.reveal.copy }));

    await waitFor(() =>
      expect(screen.getByText(apikeysMessages.reveal.copyUnavailable)).toBeInTheDocument(),
    );
    const tokenInput = screen.getByLabelText(apikeysMessages.reveal.tokenLabel);
    expect(tokenInput).toHaveFocus();
    expect((tokenInput as HTMLInputElement).selectionStart).toBe(0);
    expect((tokenInput as HTMLInputElement).selectionEnd).toBe(syntheticToken.length);
    Reflect.deleteProperty(window, 'isSecureContext');
    Reflect.deleteProperty(navigator, 'clipboard');
  });

  it('falls back to manual selection when the clipboard write fails', async () => {
    const user = userEvent.setup();
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: vi.fn().mockRejectedValue(new Error('denied')) },
      configurable: true,
    });
    Object.defineProperty(window, 'isSecureContext', { value: true, configurable: true });
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createSuccess());
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());
    await screen.findByDisplayValue(syntheticToken);

    await user.click(screen.getByRole('button', { name: apikeysMessages.reveal.copy }));

    await waitFor(() =>
      expect(screen.getByText(apikeysMessages.reveal.copyFailed)).toBeInTheDocument(),
    );
    expect(screen.getByLabelText(apikeysMessages.reveal.tokenLabel)).toHaveFocus();
    Reflect.deleteProperty(window, 'isSecureContext');
    Reflect.deleteProperty(navigator, 'clipboard');
  });
});

describe('ApiKeysView revoke', () => {
  it('revokes after confirmation and marks the key revoked without a second button', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys
      .mockResolvedValueOnce([activeKey])
      .mockResolvedValue([{ ...activeKey, revoked_at: '2026-10-23T10:00:00.000000Z' }]);
    mockedRevoke.mockResolvedValue(undefined);
    renderApiKeysView();

    const revokeButton = await screen.findByRole('button', {
      name: revokeLabelFor(activeKey.name),
    });
    await user.click(revokeButton);

    const dialog = revokeDialog();
    expect(dialog).toHaveTextContent(
      apikeysMessages.list.revokeBody.replace('{name}', activeKey.name),
    );
    await user.click(
      within(dialog).getByRole('button', { name: apikeysMessages.list.revokeConfirm }),
    );

    expect(mockedRevoke).toHaveBeenCalledWith({
      projectId: testProject.id,
      keyId: activeKey.id,
    });
    await waitFor(() => expect(mockedlistApiKeys).toHaveBeenCalledTimes(2));
    expect(await screen.findByText(apikeysMessages.list.noActiveTitle)).toBeInTheDocument();
    expect(screen.queryByText(activeKey.name)).not.toBeInTheDocument();
    await user.click(screen.getByRole('switch', { name: apikeysMessages.list.showInactive }));
    expect(await screen.findByText(apikeysMessages.list.state.revoked)).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: revokeLabelFor(activeKey.name) }),
    ).not.toBeInTheDocument();
  });

  it('reports a failed revoke without marking the key revoked', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    mockedRevoke.mockRejectedValue(new ApiError('unavailable', 503));
    renderApiKeysView();

    const revokeButton = await screen.findByRole('button', {
      name: revokeLabelFor(activeKey.name),
    });
    await user.click(revokeButton);
    await user.click(
      within(revokeDialog()).getByRole('button', { name: apikeysMessages.list.revokeConfirm }),
    );

    expect(await screen.findByText('Servizio non disponibile')).toBeInTheDocument();
    expect(screen.getByText(apikeysMessages.list.state.active)).toBeInTheDocument();
    expect(screen.queryByText(apikeysMessages.list.state.revoked)).not.toBeInTheDocument();
    expect(screen.queryByRole('dialog', { name: apikeysMessages.list.revokeTitle })).toBeNull();
  });

  it('cancels the revocation without touching the backend', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    renderApiKeysView();

    const revokeButton = await screen.findByRole('button', {
      name: revokeLabelFor(activeKey.name),
    });
    await user.click(revokeButton);
    await user.click(within(revokeDialog()).getByRole('button', { name: apikeysMessages.cancel }));

    expect(mockedRevoke).not.toHaveBeenCalled();
    expect(screen.queryByRole('dialog', { name: apikeysMessages.list.revokeTitle })).toBeNull();
  });

  it('blocks navigation while a revoke is pending and ignores repeated confirmations', async () => {
    const user = userEvent.setup();
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true);
    const pending = deferred<void>();
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    mockedRevoke.mockImplementationOnce(() => pending.promise);
    renderApiKeysView();

    const revokeButton = await screen.findByRole('button', {
      name: revokeLabelFor(activeKey.name),
    });
    await user.click(revokeButton);
    const dialog = revokeDialog();
    await user.click(
      within(dialog).getByRole('button', { name: apikeysMessages.list.revokeConfirm }),
    );

    expect(mockedRevoke).toHaveBeenCalledTimes(1);
    expect(revokeButton).toBeDisabled();
    expect(confirmNavigationLeave()).toBe(false);
    expect(confirm).not.toHaveBeenCalled();

    await user.click(within(dialog).getByRole('button', { name: apikeysMessages.cancel }));
    expect(revokeDialog()).toBeInTheDocument();
    await user.click(
      within(revokeDialog()).getByRole('button', {
        name: apikeysMessages.list.revokeConfirm,
      }),
    );
    expect(mockedRevoke).toHaveBeenCalledTimes(1);

    await act(async () => {
      pending.resolve(undefined);
    });
    await act(async () => {});

    expect(screen.queryByRole('dialog', { name: apikeysMessages.list.revokeTitle })).toBeNull();
    confirm.mockRestore();
  });

  it('blocks the create submit while a revoke is pending', async () => {
    const user = userEvent.setup();
    const pending = deferred<void>();
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    mockedRevoke.mockImplementationOnce(() => pending.promise);
    renderApiKeysView();

    await screen.findByRole('button', { name: revokeLabelFor(activeKey.name) });
    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(screen.getByRole('button', { name: revokeLabelFor(activeKey.name) }));
    await user.click(
      within(revokeDialog()).getByRole('button', {
        name: apikeysMessages.list.revokeConfirm,
      }),
    );

    fireEvent.submit(document.body.querySelector('form') as HTMLFormElement);
    expect(mockedRevoke).toHaveBeenCalledTimes(1);
    expect(mockedCreate).not.toHaveBeenCalled();

    await act(async () => {
      pending.resolve(undefined);
    });
    await act(async () => {});
  });

  it('blocks the revoke confirmation while a create is pending', async () => {
    const user = userEvent.setup();
    const pending = deferred<ApiKeyMetadata>();
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    mockedCreate.mockImplementationOnce(() => pending.promise);
    renderApiKeysView();

    const revokeButton = await screen.findByRole('button', {
      name: revokeLabelFor(activeKey.name),
    });
    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());

    expect(revokeButton).toBeDisabled();
    await user.click(revokeButton);
    expect(screen.queryByRole('dialog', { name: apikeysMessages.list.revokeTitle })).toBeNull();
    expect(mockedRevoke).not.toHaveBeenCalled();

    await act(async () => {
      pending.resolve(createdKey);
    });
    await act(async () => {});
  });

  it('blocks opening the create dialog while a revoke is pending', async () => {
    const user = userEvent.setup();
    const pending = deferred<void>();
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    mockedRevoke.mockImplementationOnce(() => pending.promise);
    renderApiKeysView();

    const revokeButton = await screen.findByRole('button', {
      name: revokeLabelFor(activeKey.name),
    });
    await user.click(revokeButton);
    await user.click(
      within(revokeDialog()).getByRole('button', {
        name: apikeysMessages.list.revokeConfirm,
      }),
    );

    fireEvent.click(screen.getByRole('button', { name: apikeysMessages.create.submit }));
    expect(screen.queryByRole('dialog', { name: apikeysMessages.create.title })).toBeNull();

    await act(async () => {
      pending.resolve(undefined);
    });
    await act(async () => {});
  });

  it('ignores a deferred revoke that settles after the view unmounts', async () => {
    const user = userEvent.setup();
    const pending = deferred<void>();
    const scope = { companyId: testCompany.id, projectId: testProject.id };
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    mockedRevoke.mockImplementationOnce(() => pending.promise);
    const view = renderApiKeysView();

    await screen.findByText('ci-deploy');
    await user.click(screen.getByRole('button', { name: revokeLabelFor(activeKey.name) }));
    await user.click(
      within(revokeDialog()).getByRole('button', {
        name: apikeysMessages.list.revokeConfirm,
      }),
    );

    view.unmount();
    await act(async () => {
      pending.resolve(undefined);
    });
    await act(async () => {});

    const [mutation] = view.queryClient.getMutationCache().getAll();
    expect(mutation?.state.status).toBe('success');
    expect(view.queryClient.getQueryData(apiKeysQueryKey(scope))).toEqual([activeKey]);
    expect(mockedlistApiKeys).toHaveBeenCalledTimes(1);
  });

  it('ignores a deferred revoke after the selected project changes', async () => {
    const user = userEvent.setup();
    setTenancyMock({
      companies: [[testCompany], [secondaryCompany]],
      projectsByCompany: {
        [testCompany.id]: [[testProject]],
        [secondaryCompany.id]: [[secondaryProject]],
      },
    });
    const pending = deferred<void>();
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    mockedRevoke.mockImplementationOnce(() => pending.promise);
    const view = renderApiKeysView();

    await screen.findByText('ci-deploy');
    await user.click(screen.getByRole('button', { name: revokeLabelFor(activeKey.name) }));
    await user.click(
      within(revokeDialog()).getByRole('button', {
        name: apikeysMessages.list.revokeConfirm,
      }),
    );

    const primaryScope = { companyId: testCompany.id, projectId: testProject.id };
    const primaryList = view.queryClient.getQueryData(apiKeysQueryKey(primaryScope));

    navigation.searchParams = new URLSearchParams(
      `company=${secondaryCompany.id}&project=${secondaryProject.id}`,
    );
    await act(async () => {
      view.rerender(
        <ProjectProvider user={testUser}>
          <ApiKeysView />
        </ProjectProvider>,
      );
    });
    await act(async () => {
      pending.resolve(undefined);
    });
    await act(async () => {});

    const [mutation] = view.queryClient.getMutationCache().getAll();
    expect(mutation?.state.status).toBe('success');
    const primaryAfter = view.queryClient.getQueryData<ApiKeyMetadata[]>(
      apiKeysQueryKey(primaryScope),
    );
    expect(primaryAfter ?? primaryList).toEqual(primaryList);
    expect(
      mockedlistApiKeys.mock.calls.filter(([args]) => args.projectId === testProject.id),
    ).toHaveLength(1);
  });

  it('ignores a deferred revoke after the session user changes', async () => {
    const user = userEvent.setup();
    const switchedUser = {
      ...testUser,
      id: 'usr_01j7abcdefghjkmnpqrstvwxyz',
      name: 'Alan Turing',
      email: 'alan@example.com',
    };
    const pending = deferred<void>();
    let currentUser = testUser;
    mockedUseSession.mockImplementation(() => sessionFor(currentUser));
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    mockedRevoke.mockImplementationOnce(() => pending.promise);
    const view = renderWithProviders(
      <ProjectProvider user={currentUser}>
        <ApiKeysView />
      </ProjectProvider>,
    );

    await screen.findByText('ci-deploy');
    await user.click(screen.getByRole('button', { name: revokeLabelFor(activeKey.name) }));
    await user.click(
      within(revokeDialog()).getByRole('button', {
        name: apikeysMessages.list.revokeConfirm,
      }),
    );

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    const cachedList = view.queryClient.getQueryData(apiKeysQueryKey(scope));
    let sawRevokedWrite = false;
    const unsubscribeCache = view.queryClient.getQueryCache().subscribe((event) => {
      const data = event.query?.state.data as ApiKeyMetadata[] | undefined;
      if (
        Array.isArray(data) &&
        data.some((key) => key.id === activeKey.id && key.revoked_at !== null)
      ) {
        sawRevokedWrite = true;
      }
    });

    currentUser = switchedUser;
    await act(async () => {
      view.rerender(
        <ProjectProvider user={switchedUser}>
          <ApiKeysView />
        </ProjectProvider>,
      );
    });
    await act(async () => {
      pending.resolve(undefined);
    });
    await act(async () => {});
    unsubscribeCache();

    const [mutation] = view.queryClient.getMutationCache().getAll();
    expect(mutation?.state.status).toBe('success');
    expect(sawRevokedWrite).toBe(false);
    expect(view.queryClient.getQueryData(apiKeysQueryKey(scope))).toEqual(cachedList);
    expect(screen.queryByRole('dialog', { name: apikeysMessages.list.revokeTitle })).toBeNull();
  });
});

describe('ApiKeysView identity transitions', () => {
  it('never restores the token when the view is gone before the response', async () => {
    const user = userEvent.setup();
    const logSpies = installLogSpies();
    const pending = deferred<ApiKeyMetadata>();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createDeferredWithToken(pending.promise));
    const view = renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());
    view.unmount();

    await act(async () => {
      pending.resolve(createdKey);
    });
    await act(async () => {});

    expect(document.body.textContent).not.toContain(syntheticToken);
    expectTokenAbsentEverywhere(view.queryClient, logSpies);
    logSpies.forEach((spy) => spy.mockRestore());
  });

  it('does not invalidate the list when a create settles after the view unmounts', async () => {
    const user = userEvent.setup();
    const pending = deferred<ApiKeyMetadata>();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createDeferredWithToken(pending.promise));
    const view = renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());
    view.unmount();

    await act(async () => {
      pending.resolve(createdKey);
    });
    await act(async () => {});

    const [mutation] = view.queryClient.getMutationCache().getAll();
    expect(mutation?.state.status).toBe('success');
    expect(mockedlistApiKeys).toHaveBeenCalledTimes(1);
    expect(document.body.textContent).not.toContain(syntheticToken);
  });

  it('ignores a deferred create after the selected project changes', async () => {
    const user = userEvent.setup();
    const logSpies = installLogSpies();
    setTenancyMock({
      companies: [[testCompany], [secondaryCompany]],
      projectsByCompany: {
        [testCompany.id]: [[testProject]],
        [secondaryCompany.id]: [[secondaryProject]],
      },
    });
    const pending = deferred<ApiKeyMetadata>();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createDeferredWithToken(pending.promise));
    const view = renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());

    navigation.searchParams = new URLSearchParams(
      `company=${secondaryCompany.id}&project=${secondaryProject.id}`,
    );
    await act(async () => {
      view.rerender(
        <ProjectProvider user={testUser}>
          <ApiKeysView />
        </ProjectProvider>,
      );
    });
    await act(async () => {
      pending.resolve({ ...createdKey, project_id: secondaryProject.id });
    });
    await act(async () => {});

    expect(document.body.textContent).not.toContain(syntheticToken);
    const [mutation] = view.queryClient.getMutationCache().getAll();
    expect(mutation?.state.status).toBe('success');
    expectTokenAbsentEverywhere(view.queryClient, logSpies);
    logSpies.forEach((spy) => spy.mockRestore());
  });

  it('ignores a create that resolves between a user change and its passive effects', async () => {
    const switchedUser = {
      ...testUser,
      id: 'usr_01j7abcdefghjkmnpqrstvwxyz',
      name: 'Alan Turing',
      email: 'alan@example.com',
    };
    const queryClient = createTestQueryClient();
    const pending = deferred<ApiKeyMetadata>();
    let currentUser = testUser;
    mockedUseSession.mockImplementation(() => sessionFor(currentUser));
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createDeferredWithToken(pending.promise));
    const Providers = createProvidersWrapper(queryClient);
    const container = document.body.appendChild(document.createElement('div'));
    const root = createRoot(container);
    let generation = 0;
    const treeFor = (user: typeof testUser) => {
      generation += 1;
      return (
        <Providers>
          <CompletionDriver
            generation={generation}
            target={2}
            onTransition={() => {
              pending.resolve(createdKey);
            }}
          />
          <ProjectProvider user={user}>
            <ApiKeysView />
          </ProjectProvider>
        </Providers>
      );
    };
    const previousActEnvironment = readReactActEnvironment();
    try {
      await act(async () => {
        root.render(treeFor(testUser));
      });
      await waitFor(() =>
        expect(screen.getByRole('button', { name: apikeysMessages.create.submit })).toBeEnabled(),
      );

      await act(async () => {
        fireEvent.click(screen.getByRole('button', { name: apikeysMessages.create.submit }));
      });
      await act(async () => {
        fireEvent.change(screen.getByLabelText(apikeysMessages.create.name), {
          target: { value: 'nuova-chiave' },
        });
        fireEvent.change(screen.getByLabelText(apikeysMessages.create.expiration), {
          target: { value: '30d' },
        });
        fireEvent.click(createSubmitButton());
      });
      expect(mockedCreate).toHaveBeenCalledTimes(1);

      currentUser = switchedUser;
      writeReactActEnvironment(false);
      root.render(treeFor(switchedUser));
      await awaitMacrotasks();
      writeReactActEnvironment(previousActEnvironment);

      const [mutation] = queryClient.getMutationCache().getAll();
      expect(mutation?.state.status).toBe('success');
      expect(document.body.textContent).not.toContain(syntheticToken);
    } finally {
      writeReactActEnvironment(previousActEnvironment);
      act(() => {
        root.unmount();
      });
      container.remove();
    }
  });

  it('ignores a deferred create after the session user changes', async () => {
    const user = userEvent.setup();
    const logSpies = installLogSpies();
    const switchedUser = {
      ...testUser,
      id: 'usr_01j7abcdefghjkmnpqrstvwxyz',
      name: 'Alan Turing',
      email: 'alan@example.com',
    };
    const pending = deferred<ApiKeyMetadata>();
    let currentUser = testUser;
    mockedUseSession.mockImplementation(() => sessionFor(currentUser));
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createDeferredWithToken(pending.promise));
    const view = renderWithProviders(
      <ProjectProvider user={currentUser}>
        <ApiKeysView />
      </ProjectProvider>,
    );

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());

    currentUser = switchedUser;
    await act(async () => {
      view.rerender(
        <ProjectProvider user={switchedUser}>
          <ApiKeysView />
        </ProjectProvider>,
      );
    });
    await act(async () => {
      pending.resolve(createdKey);
    });
    await act(async () => {});

    expect(document.body.textContent).not.toContain(syntheticToken);
    expectTokenAbsentEverywhere(view.queryClient, logSpies);
    logSpies.forEach((spy) => spy.mockRestore());
  });

  it('clears the management cache when a create turns unauthenticated', async () => {
    const user = userEvent.setup();
    const queryClient = createTestQueryClient();
    const scope = { companyId: testCompany.id, projectId: testProject.id };
    queryClient.setQueryData(apiKeysQueryKey(scope), [activeKey]);
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    mockedCreate.mockRejectedValue(new ApiError('unauthenticated', 401));
    mockedUseSession.mockReturnValue(sessionFor(testUser));
    renderWithProviders(
      <ProjectProvider user={testUser}>
        <ApiKeysView />
      </ProjectProvider>,
      { queryClient },
    );

    await screen.findByText('ci-deploy');
    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());

    await waitFor(() => expect(queryClient.getQueryData(apiKeysQueryKey(scope))).toBeUndefined());
  });
});

describe('ApiKeysView navigation guard', () => {
  it('asks before leaving with a dirty draft and honors the answer', async () => {
    const user = userEvent.setup();
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
    mockedlistApiKeys.mockResolvedValue([]);
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'bozza');

    expect(confirmNavigationLeave()).toBe(false);
    expect(confirm).toHaveBeenCalledWith(apikeysMessages.create.leaveWarning);

    confirm.mockReturnValue(true);
    expect(confirmNavigationLeave()).toBe(true);
    confirm.mockRestore();
  });

  it('blocks leaving while the create is pending without asking', async () => {
    const user = userEvent.setup();
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true);
    const pending = deferred<ApiKeyMetadata>();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementationOnce(() => pending.promise);
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'nuova-chiave');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());

    expect(confirmNavigationLeave()).toBe(false);
    expect(confirm).not.toHaveBeenCalled();

    await act(async () => {
      pending.resolve(createdKey);
    });
    confirm.mockRestore();
  });
});

function limitActionLabelFor(name: string): string {
  return apikeysMessages.list.limitActionKey.replace('{name}', name);
}

const limitAmountLabel = () => screen.getByLabelText(apikeysMessages.create.limit.amount);
const limitResetModeLabel = () => screen.getByLabelText(apikeysMessages.create.limit.resetMode);

describe('ApiKeysView initial key limit', () => {
  it('shows the compact limit fieldset and sends an explicit zero cap', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createSuccess());
    renderApiKeysView();

    await openCreateDialog(user);
    expect(limitAmountLabel()).toBeInTheDocument();
    expect(screen.getByLabelText(apikeysMessages.create.limit.resetMode)).toHaveValue('none');
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'chiave-zero');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.type(limitAmountLabel(), '0');
    await user.click(createSubmitButton());

    await screen.findByLabelText(apikeysMessages.reveal.tokenLabel);
    expect(mockedCreate).toHaveBeenCalledWith({
      projectId: testProject.id,
      body: {
        name: 'chiave-zero',
        expires_at: '30d',
        spend_limit: { amount: '0.000000000000', reset: null },
      },
      onToken: expect.any(Function),
    });
  });

  it('omits spend_limit when the limit amount is left blank', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createSuccess());
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'chiave-libera');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.selectOptions(limitResetModeLabel(), 'calendar');
    await user.selectOptions(limitResetModeLabel(), 'none');
    await user.click(createSubmitButton());

    await screen.findByLabelText(apikeysMessages.reveal.tokenLabel);
    expect(mockedCreate).toHaveBeenCalledWith({
      projectId: testProject.id,
      body: { name: 'chiave-libera', expires_at: '30d' },
      onToken: expect.any(Function),
    });
  });

  it('sends the calendar reset schedule in the create body', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createSuccess());
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'chiave-ciclo');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.type(limitAmountLabel(), '25,50');
    await user.selectOptions(limitResetModeLabel(), 'calendar');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.limit.unit), 'week');
    fireEvent.change(screen.getByLabelText(apikeysMessages.create.limit.every), {
      target: { value: '2' },
    });
    fireEvent.change(screen.getByLabelText(apikeysMessages.create.limit.anchor), {
      target: { value: '2026-11-01T09:00' },
    });
    await user.selectOptions(
      screen.getByLabelText(apikeysMessages.create.limit.timezone),
      'Europe/Rome',
    );
    await user.click(createSubmitButton());

    await screen.findByLabelText(apikeysMessages.reveal.tokenLabel);
    expect(mockedCreate).toHaveBeenCalledWith({
      projectId: testProject.id,
      body: {
        name: 'chiave-ciclo',
        expires_at: '30d',
        spend_limit: {
          amount: '25.500000000000',
          reset: {
            unit: 'week',
            every: 2,
            anchor_at: '2026-11-01T09:00:00Z',
            timezone: 'Europe/Rome',
          },
        },
      },
      onToken: expect.any(Function),
    });
  });

  it('blocks the create on invalid limit values without posting', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'non-valida');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.type(limitAmountLabel(), '9,12345678901234');
    await user.click(createSubmitButton());

    expect(screen.getByText(apikeysMessages.create.limit.errors.limitAmountInvalid)).toBeVisible();
    expect(screen.getByText(apikeysMessages.create.errors.summary)).toBeInTheDocument();
    expect(limitAmountLabel()).toHaveFocus();
    expect(mockedCreate).not.toHaveBeenCalled();

    fireEvent.change(limitAmountLabel(), { target: { value: '5' } });
    await user.selectOptions(limitResetModeLabel(), 'calendar');
    fireEvent.change(screen.getByLabelText(apikeysMessages.create.limit.every), {
      target: { value: '0' },
    });
    await user.click(createSubmitButton());

    expect(screen.getByText(apikeysMessages.create.limit.errors.limitEveryInvalid)).toBeVisible();
    expect(screen.getByText(apikeysMessages.create.limit.errors.limitAnchorRequired)).toBeVisible();
    expect(mockedCreate).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText(apikeysMessages.create.limit.every), {
      target: { value: '1' },
    });
    fireEvent.change(screen.getByLabelText(apikeysMessages.create.limit.anchor), {
      target: { value: '2026-11-01T09:00' },
    });
    fireEvent.change(screen.getByLabelText(apikeysMessages.create.limit.timezone), {
      target: { value: 'Mars/Phobos' },
    });
    await user.click(createSubmitButton());

    expect(
      screen.getByText(apikeysMessages.create.limit.errors.limitTimezoneInvalid),
    ).toBeVisible();
    expect(mockedCreate).not.toHaveBeenCalled();
  });

  it('keeps the draft and shows nested server errors beside the limit fields', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockRejectedValue(
      new ApiError('validation', 422, {
        'spend_limit.amount': ['Tetto oltre il massimo consentito.'],
        'spend_limit.reset.unit': ['Unità non valida.'],
        'spend_limit.reset.every': ['Frequenza non valida.'],
        'spend_limit.reset.anchor_at': ['Inizio non valido.'],
        'spend_limit.reset.timezone': ['Fuso orario non valido.'],
      }),
    );
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'con-limiti');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.type(limitAmountLabel(), '10');
    await user.selectOptions(limitResetModeLabel(), 'calendar');
    fireEvent.change(screen.getByLabelText(apikeysMessages.create.limit.every), {
      target: { value: '2' },
    });
    fireEvent.change(screen.getByLabelText(apikeysMessages.create.limit.anchor), {
      target: { value: '2026-11-01T09:00' },
    });
    await user.click(createSubmitButton());

    expect(await screen.findByText('Tetto oltre il massimo consentito.')).toBeVisible();
    expect(screen.getByText('Unità non valida.')).toBeVisible();
    expect(screen.getByText('Frequenza non valida.')).toBeVisible();
    expect(screen.getByText('Inizio non valido.')).toBeVisible();
    expect(screen.getByText('Fuso orario non valido.')).toBeVisible();
    expect(limitAmountLabel()).toHaveValue('10');
    expect(screen.getByLabelText(apikeysMessages.create.name)).toHaveValue('con-limiti');
    expect(screen.queryByLabelText(apikeysMessages.reveal.tokenLabel)).toBeNull();
  });

  it('maps a bare spend_limit server error to the amount field', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockRejectedValue(
      new ApiError('validation', 422, { spend_limit: ['Limite non applicabile.'] }),
    );
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'chiave-limite');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.type(limitAmountLabel(), '10');
    await user.click(createSubmitButton());

    expect(await screen.findByText('Limite non applicabile.')).toBeVisible();
    expect(screen.getByLabelText(apikeysMessages.create.name)).toHaveValue('chiave-limite');
  });

  it('hides the fieldset for assigned company members and creates an ordinary key', async () => {
    const user = userEvent.setup();
    setTenancyMock({
      companies: [[{ ...testCompany, role: 'user' }]],
      projects: [[testProject]],
    });
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createSuccess());
    renderApiKeysView();

    await openCreateDialog(user);
    expect(screen.queryByLabelText(apikeysMessages.create.limit.amount)).toBeNull();
    expect(screen.queryByRole('group', { name: apikeysMessages.create.limit.title })).toBeNull();
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'chiave-utente');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.click(createSubmitButton());

    await screen.findByLabelText(apikeysMessages.reveal.tokenLabel);
    expect(mockedCreate).toHaveBeenCalledWith({
      projectId: testProject.id,
      body: { name: 'chiave-utente', expires_at: '30d' },
      onToken: expect.any(Function),
    });
  });

  it('shows the fieldset to global super admins without a company admin role', async () => {
    const user = userEvent.setup();
    const superUser = { ...testUser, is_super_admin: true };
    setTenancyMock({
      companies: [[{ ...testCompany, role: 'user' }]],
      projects: [[testProject]],
    });
    mockedlistApiKeys.mockResolvedValue([]);
    renderApiKeysView(superUser);

    await openCreateDialog(user);
    expect(limitAmountLabel()).toBeVisible();
  });

  it('sends an ordinary body when the company role demotes before submit', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createSuccess());
    const view = renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'chiave-caduta');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.type(limitAmountLabel(), '5');
    act(() => {
      view.queryClient.setQueryData(managementQueryKey(null, 'companies'), [
        { ...testCompany, role: 'user' },
      ]);
    });
    await waitFor(() =>
      expect(screen.queryByLabelText(apikeysMessages.create.limit.amount)).toBeNull(),
    );
    await user.click(createSubmitButton());

    await screen.findByLabelText(apikeysMessages.reveal.tokenLabel);
    expect(mockedCreate).toHaveBeenCalledWith({
      projectId: testProject.id,
      body: { name: 'chiave-caduta', expires_at: '30d' },
      onToken: expect.any(Function),
    });
  });

  it('reveals the token created with a limit when the company role demotes mid-flight', async () => {
    const user = userEvent.setup();
    const logSpies = installLogSpies();
    const pending = deferred<ApiKeyMetadata>();
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementation(createDeferredWithToken(pending.promise));
    const view = renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'chiave-creata');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.type(limitAmountLabel(), '5');
    await user.click(createSubmitButton());
    act(() => {
      view.queryClient.setQueryData(managementQueryKey(null, 'companies'), [
        { ...testCompany, role: 'user' },
      ]);
    });

    await act(async () => {
      pending.resolve(createdKey);
    });
    await act(async () => {});

    expect(await screen.findByDisplayValue(syntheticToken)).toBeInTheDocument();
    expect(mockedCreate).toHaveBeenCalledWith({
      projectId: testProject.id,
      body: expect.objectContaining({
        spend_limit: { amount: '5.000000000000', reset: null },
      }),
      onToken: expect.any(Function),
    });
    expectTokenAbsentEverywhere(view.queryClient, logSpies);
    logSpies.forEach((spy) => spy.mockRestore());
  });

  it('ignores nested limit errors from a create that settles after the scope changes', async () => {
    const user = userEvent.setup();
    setTenancyMock({
      companies: [[testCompany], [secondaryCompany]],
      projectsByCompany: {
        [testCompany.id]: [[testProject]],
        [secondaryCompany.id]: [[secondaryProject]],
      },
    });
    let rejectCreate!: (error: unknown) => void;
    const createPromise = new Promise<ApiKeyMetadata>((_resolve, reject) => {
      rejectCreate = reject;
    });
    mockedlistApiKeys.mockResolvedValue([]);
    mockedCreate.mockImplementationOnce(() => createPromise);
    const view = renderApiKeysView();

    await openCreateDialog(user);
    await user.type(screen.getByLabelText(apikeysMessages.create.name), 'chiave-stantia');
    await user.selectOptions(screen.getByLabelText(apikeysMessages.create.expiration), '30d');
    await user.type(limitAmountLabel(), '5');
    await user.click(createSubmitButton());

    navigation.searchParams = new URLSearchParams(
      `company=${secondaryCompany.id}&project=${secondaryProject.id}`,
    );
    await act(async () => {
      view.rerender(
        <ProjectProvider user={testUser}>
          <ApiKeysView />
        </ProjectProvider>,
      );
    });
    await act(async () => {
      rejectCreate(
        new ApiError('validation', 422, { 'spend_limit.amount': ['Tetto non valido.'] }),
      );
    });
    await act(async () => {});

    expect(screen.queryByText('Tetto non valido.')).toBeNull();
    expect(screen.queryByRole('dialog', { name: apikeysMessages.create.title })).toBeNull();
    expect(document.body.textContent).not.toContain(syntheticToken);
  });

  it('guards navigation with a dirty limit draft', async () => {
    const user = userEvent.setup();
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
    mockedlistApiKeys.mockResolvedValue([]);
    renderApiKeysView();

    await openCreateDialog(user);
    await user.type(limitAmountLabel(), '5');

    expect(confirmNavigationLeave()).toBe(false);
    expect(confirm).toHaveBeenCalledWith(apikeysMessages.create.leaveWarning);
    confirm.mockRestore();
  });
});

describe('ApiKeysView key limit dialog', () => {
  it('reads the limit only for the explicitly selected key', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([activeKey, createdKey]);
    mockedGetApiKeySpendLimit.mockResolvedValue(fixtureKeySpendLimit());
    renderApiKeysView();

    await screen.findByText('ci-deploy');
    expect(mockedGetApiKeySpendLimit).not.toHaveBeenCalled();

    await user.click(screen.getByRole('button', { name: limitActionLabelFor('ci-deploy') }));
    expect(
      await screen.findByRole('dialog', { name: apikeysMessages.list.limitDialogTitle }),
    ).toBeInTheDocument();
    expect(mockedGetApiKeySpendLimit).toHaveBeenCalledTimes(1);
    expect(mockedGetApiKeySpendLimit).toHaveBeenCalledWith({
      projectId: testProject.id,
      apiKeyId: activeKey.id,
      allowedKeyIds: [activeKey.id],
      signal: expect.anything(),
    });

    fireEvent(
      screen.getByRole('dialog', { name: apikeysMessages.list.limitDialogTitle }),
      new Event('cancel', { cancelable: true }),
    );
    await waitFor(() =>
      expect(
        screen.queryByRole('dialog', { name: apikeysMessages.list.limitDialogTitle }),
      ).toBeNull(),
    );

    await user.click(screen.getByRole('button', { name: limitActionLabelFor('nuova-chiave') }));
    await screen.findByRole('dialog', { name: apikeysMessages.list.limitDialogTitle });
    expect(mockedGetApiKeySpendLimit).toHaveBeenCalledTimes(2);
    expect(mockedGetApiKeySpendLimit).toHaveBeenLastCalledWith({
      projectId: testProject.id,
      apiKeyId: createdKey.id,
      allowedKeyIds: [createdKey.id],
      signal: expect.anything(),
    });
  });

  it('shows the read-only editor when the server denies management', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    mockedGetApiKeySpendLimit.mockResolvedValue(fixtureKeySpendLimit({ can_manage: false }));
    renderApiKeysView();

    await screen.findByText('ci-deploy');
    await user.click(screen.getByRole('button', { name: limitActionLabelFor('ci-deploy') }));

    expect(await screen.findByText(billingMessages.limits.readOnlyNote)).toBeVisible();
    expect(screen.queryByRole('button', { name: billingMessages.limits.editAction })).toBeNull();
  });

  it('updates the cap of the selected key through the billing editor', async () => {
    const user = userEvent.setup();
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    mockedGetApiKeySpendLimit.mockResolvedValue(fixtureKeySpendLimit());
    mockedUpdateApiKeySpendLimit.mockResolvedValue(
      fixtureKeySpendLimit({ amount: '75.000000000000' }),
    );
    renderApiKeysView();

    await screen.findByText('ci-deploy');
    await user.click(screen.getByRole('button', { name: limitActionLabelFor('ci-deploy') }));
    const dialog = await screen.findByRole('dialog', {
      name: apikeysMessages.list.limitDialogTitle,
    });
    await user.click(
      within(dialog).getByRole('button', { name: billingMessages.limits.editAction }),
    );
    const amount = within(dialog).getByLabelText(billingMessages.limits.amountLabel);
    await user.clear(amount);
    await user.type(amount, '75');
    await user.click(
      within(dialog).getByRole('button', { name: billingMessages.limits.saveAction }),
    );

    expect(await screen.findByText(billingMessages.limits.saved)).toBeVisible();
    expect(mockedUpdateApiKeySpendLimit).toHaveBeenCalledTimes(1);
    expect(mockedUpdateApiKeySpendLimit).toHaveBeenCalledWith({
      projectId: testProject.id,
      apiKeyId: activeKey.id,
      allowedKeyIds: [activeKey.id],
      update: { amount: '75.000000000000', reset: null },
    });
  });

  it('ignores a deferred limit save that settles after the scope changes', async () => {
    const user = userEvent.setup();
    setTenancyMock({
      companies: [[testCompany], [secondaryCompany]],
      projectsByCompany: {
        [testCompany.id]: [[testProject]],
        [secondaryCompany.id]: [[secondaryProject]],
      },
    });
    const pending = deferred<ReturnType<typeof fixtureKeySpendLimit>>();
    mockedlistApiKeys.mockResolvedValue([activeKey]);
    mockedGetApiKeySpendLimit.mockResolvedValue(fixtureKeySpendLimit());
    mockedUpdateApiKeySpendLimit.mockImplementationOnce(() => pending.promise);
    const view = renderApiKeysView();

    await screen.findByText('ci-deploy');
    await user.click(screen.getByRole('button', { name: limitActionLabelFor('ci-deploy') }));
    const dialog = await screen.findByRole('dialog', {
      name: apikeysMessages.list.limitDialogTitle,
    });
    await user.click(
      within(dialog).getByRole('button', { name: billingMessages.limits.editAction }),
    );
    const amount = within(dialog).getByLabelText(billingMessages.limits.amountLabel);
    await user.clear(amount);
    await user.type(amount, '75');
    await user.click(
      within(dialog).getByRole('button', { name: billingMessages.limits.saveAction }),
    );
    expect(mockedUpdateApiKeySpendLimit).toHaveBeenCalledTimes(1);

    navigation.searchParams = new URLSearchParams(
      `company=${secondaryCompany.id}&project=${secondaryProject.id}`,
    );
    await act(async () => {
      view.rerender(
        <ProjectProvider user={testUser}>
          <ApiKeysView />
        </ProjectProvider>,
      );
    });
    await act(async () => {
      pending.resolve(fixtureKeySpendLimit({ amount: '75.000000000000' }));
    });
    await act(async () => {});

    expect(
      screen.queryByRole('dialog', { name: apikeysMessages.list.limitDialogTitle }),
    ).toBeNull();
    expect(screen.queryByText(billingMessages.limits.saved)).toBeNull();
  });
});
