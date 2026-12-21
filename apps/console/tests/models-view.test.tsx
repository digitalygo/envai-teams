import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ModelDetailDialog } from '@/components/models/model-dialogs';
import { ModelDirectory, ModelsView } from '@/components/models/models-view';
import { modelCatalogEntrySchema, type ModelCatalogEntry } from '@/lib/agents/schemas';
import { renderWithProviders, testProject } from './helpers';

const mocks = vi.hoisted(() => ({
  scope: { companyId: 'company', projectId: 'project' } as {
    companyId: string;
    projectId: string;
  } | null,
  list: vi.fn(),
}));

vi.mock('@/lib/tenancy/project-context', () => ({
  useProjectContext: () => ({ scope: mocks.scope }),
}));
vi.mock('@/lib/agents/service', () => ({
  agentModelsQueryKey: (scope: { companyId: string; projectId: string }) => [
    'models',
    scope.companyId,
    scope.projectId,
  ],
  listLlmModels: mocks.list,
}));

const suite: [ModelCatalogEntry, ...ModelCatalogEntry[]] = [
  {
    id: 'one/vision-tools',
    type: 'llm',
    display_name: 'Vision tools',
    owned_by: 'openai',
    description: 'Descrizione reale',
    context_length: 262_144,
    max_completion_tokens: 8192,
    architecture: { input_modalities: ['text', 'image', 'audio'], output_modalities: ['text'] },
    supported_parameters: ['tools', 'reasoning', 'structured_outputs'],
    catalog_pricing: { prompt: 0.2, completion: 1.2 },
    routing_only: ['openai'],
    open_weights: true,
    selectable: true,
  },
  {
    id: 'two/vision',
    type: 'llm',
    display_name: 'Vision base',
    owned_by: 'anthropic',
    architecture: { input_modalities: ['image'], output_modalities: ['text'] },
    supported_parameters: [],
    selectable: false,
    deprecated: true,
  },
  {
    id: 'three/text',
    type: 'llm',
    display_name: 'Solo testo',
    routing_only: [],
    supported_parameters: ['tools'],
  },
  { id: 'envai/team', type: 'team', display_name: 'Team fixture' },
];

function table() {
  return within(screen.getByRole('table'));
}

afterEach(() => {
  vi.unstubAllGlobals();
  mocks.list.mockReset();
  mocks.scope = { companyId: 'company', projectId: testProject.id };
});

describe('ModelDirectory', () => {
  it('combines capability filters, searches and resets results', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ModelDirectory entries={suite} />);
    expect(table().queryByText('Team fixture')).toBeNull();
    expect(table().getByRole('button', { name: 'Solo testo' })).toBeVisible();

    await user.click(screen.getByRole('checkbox', { name: 'Immagini' }));
    expect(table().queryByRole('button', { name: 'Solo testo' })).toBeNull();
    await user.click(screen.getByRole('checkbox', { name: 'Tool calling' }));
    expect(table().queryByRole('button', { name: 'Vision base' })).toBeNull();
    expect(table().getByRole('button', { name: 'Vision tools' })).toBeVisible();

    await user.type(screen.getByRole('searchbox'), 'non-esiste');
    expect(screen.getByText('Nessun modello corrispondente')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Azzera filtri' }));
    expect(table().getByRole('button', { name: 'Vision base' })).toBeVisible();
    await user.selectOptions(screen.getByLabelText('Ordina per'), 'prompt');
    expect(table().getAllByRole('row')[1]).toHaveTextContent('Vision tools');

    await user.click(screen.getByText('Laboratori', { selector: 'summary' }));
    await user.click(screen.getByRole('checkbox', { name: 'Anthropic' }));
    expect(table().getAllByRole('row')).toHaveLength(2);
    await user.click(screen.getByRole('checkbox', { name: 'OpenAI' }));
    expect(table().getAllByRole('row')).toHaveLength(3);
  });

  it('shows details, distinguishes missing prices and compares up to three models', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ModelDirectory entries={suite} />);
    await user.click(table().getByRole('button', { name: 'Dettagli di Vision tools' }));
    const detail = within(screen.getByRole('dialog', { name: 'Vision tools' }));
    expect(detail.getByText('Descrizione reale')).toBeVisible();
    const providers = within(detail.getByRole('region', { name: 'Provider' }));
    expect(providers.getByText('Laboratorio')).toBeVisible();
    expect(providers.getByText('Gateway per le chiamate gestite')).toBeVisible();
    expect(providers.getByText('OpenRouter', { exact: true })).toBeVisible();
    expect(providers.getByText('Vincoli del catalogo')).toBeVisible();
    expect(providers.getAllByText('OpenAI')).toHaveLength(2);
    expect(providers.getByText('L’elenco degli endpoint non è disponibile.')).toBeVisible();
    expect(detail.getByText('262.144')).toBeVisible();
    expect(detail.getByText('1,2')).toBeVisible();
    await user.click(detail.getByRole('button', { name: 'Copia ID' }));
    expect(await detail.findByRole('status')).toHaveTextContent('ID copiato');
    await user.keyboard('{Escape}');

    await user.click(table().getByRole('button', { name: 'Vision base' }));
    const base = within(screen.getByRole('dialog', { name: 'Vision base' }));
    expect(base.getByText('Non selezionabile per un agente')).toBeVisible();
    expect(
      within(base.getByRole('region', { name: 'Provider' })).getByText('Non disponibile'),
    ).toBeVisible();
    expect(base.getByText('Tariffe non riportate nel catalogo.')).toBeVisible();
    await user.click(base.getByRole('button', { name: 'Chiudi' }));

    await user.click(table().getByRole('checkbox', { name: 'Seleziona Vision tools' }));
    await user.click(table().getByRole('checkbox', { name: 'Seleziona Solo testo' }));
    await user.click(screen.getByRole('button', { name: 'Confronta (2)' }));
    const comparison = within(screen.getByRole('dialog', { name: 'Confronta modelli' }));
    expect(comparison.getByText('Nessun vincolo sugli endpoint OpenRouter')).toBeVisible();
    expect(comparison.getByRole('columnheader', { name: 'Solo testo' })).toBeVisible();
    await user.click(comparison.getByRole('button', { name: 'Chiudi' }));
    await user.click(screen.getByRole('button', { name: 'Svuota selezione' }));
    expect(screen.getByRole('button', { name: 'Confronta' })).toBeDisabled();
  });

  it('distinguishes upstream endpoint inventory from the catalog allowlist and leaves availability unguaranteed', () => {
    const model = { ...suite[0], routing_only: ['openai', 'openrouter-new-region'] };
    renderWithProviders(
      <ModelDetailDialog
        model={model}
        onClose={vi.fn()}
        endpointInventory={{
          status: 'available',
          endpoints: [
            { provider_name: 'OpenAI', name: 'OpenAI', tag: null },
            { provider_name: 'Example Cloud', name: 'Example Cloud Europe', tag: 'eu-dedicated' },
          ],
        }}
      />,
    );

    const providers = within(screen.getByRole('region', { name: 'Provider' }));
    const [restrictions, upstream] = providers.getAllByRole('list');
    expect(restrictions).toHaveTextContent('openrouter-new-region');
    expect(restrictions).not.toHaveTextContent('Example Cloud');
    expect(upstream).toHaveTextContent('Example Cloud Europe');
    expect(upstream).toHaveTextContent('eu-dedicated');
    expect(upstream).not.toHaveTextContent('openrouter-new-region');
    expect(providers.getByText(/non garantisce disponibilità per il tuo account/)).toBeVisible();
  });

  it('distinguishes loading, empty and unavailable OpenRouter lists without changing the catalog restriction', () => {
    const model = { ...suite[0], routing_only: [] };
    const close = vi.fn();
    const { rerender } = renderWithProviders(
      <ModelDetailDialog model={model} onClose={close} endpointInventory={{ status: 'loading' }} />,
    );

    const providers = within(screen.getByRole('region', { name: 'Provider' }));
    expect(providers.getByRole('status')).toHaveTextContent('Caricamento degli endpoint');
    rerender(
      <ModelDetailDialog
        model={model}
        onClose={close}
        endpointInventory={{ status: 'available', endpoints: [] }}
      />,
    );
    expect(
      providers.getByText('OpenRouter non ha riportato endpoint per questo modello.'),
    ).toBeVisible();
    rerender(
      <ModelDetailDialog
        model={model}
        onClose={close}
        endpointInventory={{ status: 'unavailable' }}
      />,
    );
    expect(providers.getByText('L’elenco degli endpoint non è disponibile.')).toBeVisible();
    expect(providers.getByText('Nessun vincolo sugli endpoint OpenRouter')).toBeVisible();
  });

  it.each([
    { percentage: 20.25, expected: '20,25%' },
    { percentage: 0, expected: '0%' },
    { percentage: 0.001, expected: 'Meno di 0,01%' },
  ])(
    'shows a measured cache-read share ($percentage) without changing prices',
    async ({ percentage, expected }) => {
      const user = userEvent.setup();
      const model = modelCatalogEntrySchema.parse({
        ...suite[0],
        observed_cache_read: { percentage, measured_calls: 2, window_days: 30 },
      });
      renderWithProviders(<ModelDirectory entries={[model]} />);
      await user.click(table().getByRole('button', { name: 'Dettagli di Vision tools' }));

      const detail = within(screen.getByRole('dialog', { name: 'Vision tools' }));
      expect(
        detail.getByRole('heading', { name: 'Token di input letti dalla cache' }),
      ).toBeVisible();
      expect(detail.getByText(expected, { exact: true })).toBeVisible();
      const statement = detail.getByText(/negli ultimi 30 giorni/);
      expect(statement).toHaveTextContent('2 chiamate con dati');
      expect(detail.getByRole('heading', { name: 'Tariffe per 1 milione di token' })).toBeVisible();
    },
  );

  it.each([undefined, null, { percentage: 0, measured_calls: 0, window_days: 30 }])(
    'omits cache percentages when the API did not measure any calls (%j)',
    async (observed_cache_read) => {
      const user = userEvent.setup();
      const model = modelCatalogEntrySchema.parse({ ...suite[0], observed_cache_read });
      renderWithProviders(<ModelDirectory entries={[model]} />);
      await user.click(table().getByRole('button', { name: 'Dettagli di Vision tools' }));
      const detail = within(screen.getByRole('dialog', { name: 'Vision tools' }));
      expect(
        detail.queryByRole('heading', { name: 'Token di input letti dalla cache' }),
      ).not.toBeInTheDocument();
    },
  );

  it('shows available percentiles separately from token rates and switches reasoning scope', async () => {
    const user = userEvent.setup();
    const model: ModelCatalogEntry = {
      ...suite[0],
      display_name: 'Mistral 5 Flash',
      cost_estimate: {
        currency: 'EUR',
        aggregate: {
          status: 'available',
          p25: '0.000102750000',
          p75: '0.000712710000',
          p95: '0.000768150000',
          band: 'low',
        },
        by_reasoning: {
          low: {
            status: 'available',
            p25: '0.000100000000',
            p75: '0.000200000000',
            p95: '0.000300000000',
            band: 'low',
          },
          high: { status: 'insufficient_data' },
        },
      },
    };
    renderWithProviders(<ModelDirectory entries={[model]} />);
    await user.click(table().getByRole('button', { name: 'Dettagli di Mistral 5 Flash' }));
    const detail = within(screen.getByRole('dialog', { name: 'Mistral 5 Flash' }));
    const costs = within(detail.getByRole('region', { name: 'Costo stimato per richiesta' }));
    expect(costs.getByText('P25', { exact: true })).toBeVisible();
    expect(costs.getByText('0,00010275 €', { exact: true })).toBeVisible();
    expect(costs.getByText('P75', { exact: true })).toBeVisible();
    expect(costs.getByText('0,00071271 €', { exact: true })).toBeVisible();
    expect(costs.getByText('P95', { exact: true })).toBeVisible();
    expect(costs.getByText('0,00076815 €', { exact: true })).toBeVisible();
    expect(detail.getByRole('heading', { name: 'Tariffe per 1 milione di token' })).toBeVisible();

    const scope = costs.getByRole('combobox', { name: 'Livello di ragionamento' });
    await user.selectOptions(scope, 'low');
    expect(costs.getByText('0,0003 €', { exact: true })).toBeVisible();
    await user.selectOptions(scope, 'high');
    expect(costs.getByRole('status')).toHaveTextContent('Dati insufficienti');
    expect(costs.queryByText('0,0003 €', { exact: true })).not.toBeInTheDocument();
  });

  it.each([
    undefined,
    null,
    { currency: 'EUR', aggregate: { status: 'insufficient_data' }, by_reasoning: {} },
  ] as const)(
    'omits the percentiles section when no percentiles are available (%j)',
    async (cost_estimate) => {
      const user = userEvent.setup();
      renderWithProviders(<ModelDirectory entries={[{ ...suite[0], cost_estimate }]} />);
      await user.click(table().getByRole('button', { name: 'Dettagli di Vision tools' }));
      const detail = within(screen.getByRole('dialog', { name: 'Vision tools' }));
      expect(
        detail.queryByRole('region', { name: 'Costo stimato per richiesta' }),
      ).not.toBeInTheDocument();
      expect(detail.getByRole('heading', { name: 'Tariffe per 1 milione di token' })).toBeVisible();
    },
  );

  it('appends each batch once and resets visible rows when filters change', async () => {
    const user = userEvent.setup();
    const fixtures = Array.from({ length: 28 }, (_, index): ModelCatalogEntry => ({
      ...suite[0],
      type: 'llm',
      id: `vendor/model-${index}`,
      display_name: `Modello ${index}`,
    }));
    const callbacks: IntersectionObserverCallback[] = [];
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        constructor(callback: IntersectionObserverCallback) {
          callbacks.push(callback);
        }
        observe() {}
        disconnect() {}
      },
    );
    renderWithProviders(<ModelDirectory entries={fixtures} />);
    expect(table().getAllByRole('row')).toHaveLength(13);
    const fire = (index: number) => {
      const notify = callbacks[index];
      if (notify === undefined) throw new Error('Expected the scroll observer to be connected');
      notify([{ isIntersecting: true } as IntersectionObserverEntry], {} as IntersectionObserver);
    };
    act(() => {
      fire(0);
      fire(0);
    });
    expect(table().getAllByRole('row')).toHaveLength(25);
    act(() => fire(callbacks.length - 1));
    expect(table().getAllByRole('row')).toHaveLength(29);
    expect(screen.queryByRole('button', { name: 'Carica altri modelli' })).toBeNull();

    await user.type(screen.getByRole('searchbox'), 'Modello 27');
    expect(table().getAllByRole('row')).toHaveLength(2);
    await user.click(screen.getByRole('button', { name: 'Azzera filtri' }));
    expect(table().getAllByRole('row')).toHaveLength(13);
  });

  it('allows loading the next batch from the keyboard without an observer', async () => {
    const user = userEvent.setup();
    vi.stubGlobal('IntersectionObserver', undefined);
    const entries = Array.from({ length: 14 }, (_, index) => ({
      ...suite[0],
      type: 'llm',
      id: `vendor/${index}`,
    }));
    renderWithProviders(<ModelDirectory entries={entries} />);
    await user.click(screen.getByRole('button', { name: 'Carica altri modelli' }));
    expect(table().getAllByRole('row')).toHaveLength(15);
  });
});

describe('ModelsView', () => {
  it('fetches the catalog for the selected project and shows loading before data', async () => {
    mocks.list.mockResolvedValue({ object: 'list', data: suite, defaults: {} });
    renderWithProviders(<ModelsView />);
    expect(screen.getByText('Caricamento dei modelli')).toBeVisible();
    await screen.findByText('3 modelli');
    expect(mocks.list).toHaveBeenCalledWith({
      projectId: mocks.scope?.projectId,
      signal: expect.any(AbortSignal),
    });
  });

  it('refreshes only catalog data and preserves the active search on failure and success', async () => {
    const user = userEvent.setup();
    mocks.list
      .mockResolvedValueOnce({ object: 'list', data: suite, defaults: {} })
      .mockRejectedValueOnce({ kind: 'network' })
      .mockResolvedValueOnce({ object: 'list', data: suite, defaults: {} });
    renderWithProviders(<ModelsView />);
    await screen.findByText('3 modelli');
    const search = screen.getByRole('searchbox');
    await user.type(search, 'Vision tools');
    await user.click(screen.getByRole('button', { name: 'Aggiorna dati' }));
    expect(await screen.findByText(/^Aggiornamento non riuscito/)).toHaveAttribute(
      'role',
      'status',
    );
    expect(search).toHaveValue('Vision tools');
    expect(table().getByRole('button', { name: /^Vision tools$/ })).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Aggiorna dati' }));
    await waitFor(() => expect(screen.queryByText(/^Aggiornamento non riuscito/)).toBeNull());
    expect(search).toHaveValue('Vision tools');
    expect(mocks.list).toHaveBeenCalledTimes(3);
  });

  it('does not request the catalog before project selection', () => {
    mocks.scope = null;
    renderWithProviders(<ModelsView />);
    expect(screen.queryByRole('heading', { name: 'Modelli' })).toBeNull();
    expect(mocks.list).not.toHaveBeenCalled();
  });

  it('renders the error state and retries the same project', async () => {
    const user = userEvent.setup();
    mocks.list
      .mockRejectedValueOnce({ kind: 'network' })
      .mockResolvedValueOnce({ object: 'list', data: [], defaults: {} });
    renderWithProviders(<ModelsView />);
    const alert = await screen.findByRole('alert');
    await user.click(within(alert).getByRole('button', { name: 'Riprova' }));
    expect(await screen.findByText('Nessun modello disponibile')).toBeVisible();
    expect(mocks.list).toHaveBeenCalledTimes(2);
  });
});
