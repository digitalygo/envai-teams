import { describe, expect, it } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ModelCostCard } from '@/components/agents/model-cost-card';
import { modelCatalogEntrySchema, type ModelCostEstimate } from '@/lib/agents/schemas';
import { renderWithProviders } from './helpers';

const estimate = {
  currency: 'EUR',
  aggregate: {
    status: 'available',
    p25: '0.000000000003',
    p75: '0.013400000000',
    p95: '0.090000000000',
    band: 'medium',
  },
  by_reasoning: {
    high: { status: 'insufficient_data' },
    low: {
      status: 'available',
      p25: '0.000200000000',
      p75: '0.007000000000',
      p95: '0.009000000000',
      band: 'low',
    },
  },
} satisfies ModelCostEstimate;

describe('ModelCostCard', () => {
  it('starts on aggregate, preserves sub-cent precision and shows the chosen reasoning level', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ModelCostCard estimate={estimate} />);
    const card = screen.getByRole('region', { name: 'Costo stimato per richiesta' });
    const output = within(card).getByRole('status');
    const scope = within(card).getByRole('combobox', { name: 'Livello di ragionamento' });
    expect(scope).toHaveValue('');
    expect(output).toHaveTextContent('Da 0,000000000003 € a 0,0134 €');
    expect(output).toHaveTextContent('Costo medio');

    await user.selectOptions(scope, 'low');
    expect(output).toHaveTextContent('Da 0,0002 € a 0,007 €');
    expect(output).toHaveTextContent('Costo basso');

    await user.selectOptions(scope, 'high');
    expect(output).toHaveTextContent('Dati insufficienti');
    expect(output).not.toHaveTextContent('Costo medio');

    await user.selectOptions(scope, '');
    expect(output).toHaveTextContent('Costo medio');
  });

  it('shows insufficient data without a selector when reasoning observations are absent', () => {
    renderWithProviders(
      <ModelCostCard
        estimate={{
          currency: 'EUR',
          aggregate: { status: 'insufficient_data' },
          by_reasoning: {},
        }}
      />,
    );

    expect(screen.queryByRole('combobox')).not.toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('Dati insufficienti');
  });

  it('distinguishes unavailable estimates from insufficient observations', () => {
    renderWithProviders(<ModelCostCard estimate={null} />);
    expect(screen.getByRole('status')).toHaveTextContent('Stima non disponibile');
  });

  it('shows an unrecognized reasoning identifier without treating it as aggregate', async () => {
    const user = userEvent.setup();
    const available = {
      ...estimate,
      by_reasoning: { experimental_level: estimate.by_reasoning.low },
    };
    renderWithProviders(<ModelCostCard estimate={available} />);

    const scope = screen.getByRole('combobox', { name: 'Livello di ragionamento' });
    expect(within(scope).getByRole('option', { name: 'experimental_level' })).toBeVisible();
    await user.selectOptions(scope, 'experimental_level');
    expect(screen.getByRole('status')).toHaveTextContent('Costo basso');
  });
});

describe('model catalog estimate parsing', () => {
  const model = { id: 'vendor/model', type: 'llm' };
  it('keeps older catalog entries and validates estimates without leaking sample metadata into the card', () => {
    expect(modelCatalogEntrySchema.parse(model).cost_estimate).toBeUndefined();
    const payload = {
      ...estimate,
      updated_at: '2026-12-17T00:00:00Z',
      aggregate: { ...estimate.aggregate, sample_count: 10 },
    };
    expect(
      modelCatalogEntrySchema.parse({ ...model, cost_estimate: payload }).cost_estimate,
    ).toEqual(estimate);
  });

  it('treats a malformed estimate as unavailable without hiding the catalog entry', () => {
    const parsed = modelCatalogEntrySchema.parse({
      ...model,
      cost_estimate: { ...estimate, aggregate: { ...estimate.aggregate, p25: '-0.01' } },
    });
    expect(parsed.id).toBe(model.id);
    expect(parsed.cost_estimate).toBeNull();
  });
});
