import { act, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { useState } from 'react';
import { ModelSelect, type ModelSelectChoice } from '@/components/agents/model-select';
import { modelSelectOptions, type ModelSelectLabels } from '@/lib/agents/model-catalog';
import type { ModelCatalogEntry } from '@/lib/agents/schemas';
import { renderWithProviders } from './helpers';

const labels: ModelSelectLabels = {
  defaultLabel: 'Predefinito (assegnato dal sistema)',
  outOfCatalogLabel: (model) => `${model} (fuori catalogo)`,
  deprecatedSuffix: '(deprecato)',
};

const catalogEntries: ModelCatalogEntry[] = [
  { id: 'openai/gpt-5', type: 'llm', display_name: 'GPT-5', deprecated: false },
  { id: 'liquid/lfm-3-1.7b:free', type: 'llm', display_name: 'LFM-3', deprecated: false },
  { id: 'anthropic/claude-4', type: 'llm', display_name: null, deprecated: true },
  { id: 'team_crm', type: 'team', display_name: 'Team CRM', deprecated: false },
];

const componentOptions: ModelSelectChoice[] = [
  { id: '', label: 'Predefinito (assegnato dal sistema)', deprecated: false },
  { id: 'openai/gpt-5', label: 'GPT-5 · openai/gpt-5', deprecated: false },
  { id: 'liquid/lfm-3-1.7b:free', label: 'LFM-3 · liquid/lfm-3-1.7b:free', deprecated: false },
  { id: 'anthropic/claude-4', label: 'anthropic/claude-4 (deprecato)', deprecated: true },
];

function input() {
  return screen.getByRole('combobox', { name: 'Modello' }) as HTMLInputElement;
}

function listbox() {
  return screen.getByRole('listbox', { name: 'Modello' });
}

function Harness({ initial = 'openai/gpt-5' }: { initial?: string }) {
  const [value, setValue] = useState(initial);
  return (
    <ModelSelect
      id="agent-model"
      label="Modello"
      value={value}
      options={componentOptions}
      searchPlaceholder="Cerca un modello per nome o identificatore"
      emptyLabel="Nessun modello corrisponde alla ricerca."
      onChange={setValue}
    />
  );
}

describe('modelSelectOptions', () => {
  it('offers llm models only, with name and id and the deprecated marker', () => {
    const options = modelSelectOptions({ entries: catalogEntries, legacyModel: null, labels });
    expect(options.map((option) => option.id)).toEqual([
      '',
      'openai/gpt-5',
      'liquid/lfm-3-1.7b:free',
      'anthropic/claude-4',
    ]);
    expect(options[1]?.label).toBe('GPT-5 · openai/gpt-5');
    expect(options[3]?.label).toBe('anthropic/claude-4 (deprecato)');
    expect(options[3]?.deprecated).toBe(true);
  });

  it('keeps an out-of-catalog model as a selectable option and never duplicates a known model', () => {
    const legacy = modelSelectOptions({
      entries: catalogEntries,
      legacyModel: 'openrouter/unknown',
      labels,
    });
    expect(legacy.map((option) => option.id)).toContain('openrouter/unknown');
    expect(legacy.find((option) => option.id === 'openrouter/unknown')?.label).toBe(
      'openrouter/unknown (fuori catalogo)',
    );

    const known = modelSelectOptions({
      entries: catalogEntries,
      legacyModel: 'openai/gpt-5',
      labels,
    });
    expect(known.filter((option) => option.id === 'openai/gpt-5')).toHaveLength(1);
  });

  it('keeps the default and the legacy model when the catalog is unavailable', () => {
    const options = modelSelectOptions({ entries: [], legacyModel: 'openai/gpt-5', labels });
    expect(options.map((option) => option.id)).toEqual(['', 'openai/gpt-5']);
    expect(options[0]?.label).toBe('Predefinito (assegnato dal sistema)');
  });

  it('falls back to the raw id when the catalog has no display name', () => {
    const options = modelSelectOptions({
      entries: [{ id: 'solo/id', type: 'llm', display_name: null, deprecated: null }],
      legacyModel: null,
      labels,
    });
    expect(options[1]?.label).toBe('solo/id');
  });
});

describe('ModelSelect combobox', () => {
  it('shows the selected display name and id in the closed input', () => {
    renderWithProviders(<Harness />);
    expect(input()).toHaveValue('GPT-5 · openai/gpt-5');
  });

  it('lists every option with name, id and the deprecated marker', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Harness />);
    await user.click(input());

    const options = within(listbox()).getAllByRole('option');
    expect(options.map((option) => option.textContent)).toEqual([
      'Predefinito (assegnato dal sistema)',
      'GPT-5 · openai/gpt-5',
      'LFM-3 · liquid/lfm-3-1.7b:free',
      'anthropic/claude-4 (deprecato)',
    ]);
  });

  it('filters by display name and by id case-insensitively', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Harness />);
    await user.click(input());

    await user.type(input(), 'lfm');
    expect(within(listbox()).getAllByRole('option')).toHaveLength(1);
    expect(
      within(listbox()).getByRole('option', { name: 'LFM-3 · liquid/lfm-3-1.7b:free' }),
    ).toBeVisible();

    await user.clear(input());
    await user.type(input(), 'GPT-5');
    expect(within(listbox()).getAllByRole('option')).toHaveLength(1);

    await user.clear(input());
    await user.type(input(), 'liquid/lfm-3-1.7b');
    expect(within(listbox()).getAllByRole('option')).toHaveLength(1);

    await user.clear(input());
    await user.type(input(), 'claude-4 (deprecato)');
    expect(within(listbox()).getAllByRole('option')).toHaveLength(1);
  });

  it('shows the empty label when no option matches', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Harness />);
    await user.click(input());
    await user.type(input(), 'zzz');
    expect(screen.getByText('Nessun modello corrisponde alla ricerca.')).toBeVisible();
    expect(within(listbox()).queryAllByRole('option')).toHaveLength(0);
  });

  it('does not commit typed text and resets the query to the selected label on close', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Harness />);
    await user.click(input());
    await user.type(input(), 'zzz');
    await user.keyboard('{Escape}');

    expect(input()).toHaveValue('GPT-5 · openai/gpt-5');
    expect(screen.queryByRole('listbox')).toBeNull();

    await user.click(input());
    await user.type(input(), 'arbitrary-model-id');
    await act(async () => {
      document.body.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true }));
    });
    expect(input()).toHaveValue('GPT-5 · openai/gpt-5');
  });

  it('moves the active option with the arrow keys and selects it with Enter', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Harness />);
    await user.click(input());
    await user.keyboard('{ArrowDown}');
    expect(input()).toHaveAttribute('aria-activedescendant', 'agent-model-listbox-option-2');
    await user.keyboard('{Enter}');

    expect(input()).toHaveValue('LFM-3 · liquid/lfm-3-1.7b:free');
    expect(screen.queryByRole('listbox')).toBeNull();

    await user.click(input());
    await user.keyboard('{ArrowUp}');
    await user.keyboard('{ArrowUp}');
    await user.keyboard('{Enter}');
    expect(input()).toHaveValue('Predefinito (assegnato dal sistema)');
  });

  it('selects an option with the pointer', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Harness />);
    await user.click(input());
    await user.click(
      within(listbox()).getByRole('option', { name: 'anthropic/claude-4 (deprecato)' }),
    );

    expect(input()).toHaveValue('anthropic/claude-4 (deprecato)');
    expect(screen.queryByRole('listbox')).toBeNull();
  });

  it('commits the default option as an empty model', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Harness />);
    await user.click(input());
    await user.click(
      within(listbox()).getByRole('option', { name: 'Predefinito (assegnato dal sistema)' }),
    );
    expect(input()).toHaveValue('Predefinito (assegnato dal sistema)');
  });

  it('closes on Tab without committing the typed query', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Harness />);
    await user.click(input());
    await user.type(input(), 'LFM');
    await user.tab();

    expect(screen.queryByRole('listbox')).toBeNull();
    expect(input()).toHaveValue('GPT-5 · openai/gpt-5');
  });

  it('keeps 44px option targets and wraps long ids', async () => {
    const user = userEvent.setup();
    renderWithProviders(<Harness />);
    await user.click(input());
    const option = within(listbox()).getByRole('option', {
      name: 'LFM-3 · liquid/lfm-3-1.7b:free',
    });
    expect(option.className).toContain('min-h-11');
    expect(within(option).getByText('LFM-3 · liquid/lfm-3-1.7b:free').className).toContain(
      'break-words',
    );
    expect(listbox().className).toContain('max-w-full');
  });

  it('scrolls the whole bounded listbox into the viewport on open and after the option count changes', async () => {
    const user = userEvent.setup();
    const scrollIntoView = vi.fn();
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', {
      configurable: true,
      writable: true,
      value: scrollIntoView,
    });
    try {
      renderWithProviders(<Harness />);
      await user.click(input());

      const listboxElement = listbox();
      const activeOption = document.getElementById('agent-model-listbox-option-1');
      const targets = scrollIntoView.mock.instances;
      expect(targets.at(-1)).toBe(listboxElement);
      expect(targets.filter((target: unknown) => target === listboxElement).length).toBeGreaterThan(
        0,
      );
      expect(targets.filter((target: unknown) => target === activeOption).length).toBeGreaterThan(
        0,
      );
      expect(scrollIntoView).toHaveBeenLastCalledWith({ block: 'nearest' });

      await user.keyboard('{ArrowDown}');
      expect(scrollIntoView.mock.instances.at(-1)).toBe(
        document.getElementById('agent-model-listbox-option-2'),
      );

      await user.type(input(), 'lfm');
      expect(within(listboxElement).getAllByRole('option')).toHaveLength(1);
      expect(scrollIntoView.mock.instances.at(-1)).toBe(listboxElement);

      await user.clear(input());
      expect(within(listboxElement).getAllByRole('option')).toHaveLength(componentOptions.length);
      expect(scrollIntoView.mock.instances.at(-1)).toBe(listboxElement);
    } finally {
      delete (HTMLElement.prototype as unknown as { scrollIntoView?: unknown }).scrollIntoView;
    }
  });

  it('keeps the listbox usable when scrollIntoView is unavailable', async () => {
    const originalScrollIntoView = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      'scrollIntoView',
    );
    Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView');
    try {
      const user = userEvent.setup();
      renderWithProviders(<Harness />);
      await user.click(input());

      expect(listbox()).toBeVisible();
      expect(within(listbox()).getAllByRole('option')).toHaveLength(componentOptions.length);
      await user.keyboard('{ArrowDown}');
      expect(input()).toHaveAttribute('aria-activedescendant', 'agent-model-listbox-option-2');
      await user.keyboard('{Escape}');
      expect(screen.queryByRole('listbox')).toBeNull();
    } finally {
      if (originalScrollIntoView === undefined) {
        Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView');
      } else {
        Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', originalScrollIntoView);
      }
    }
  });
});
