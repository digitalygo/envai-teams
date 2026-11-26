import { act, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { useState } from 'react';
import { MultiSelect, multiSelectOptions, type MultiSelectOption } from '@/components/multi-select';
import { renderWithProviders } from './helpers';

const options: MultiSelectOption[] = [
  { value: 'alpha', label: 'Alpha' },
  { value: 'beta', label: 'Beta' },
];

const manyOptions: MultiSelectOption[] = Array.from({ length: 10 }, (_, index) => ({
  value: `value-${index}`,
  label: `Voce ${index}`,
}));

function trigger() {
  return screen.getByLabelText('Tipo', { selector: 'button' });
}

function panel() {
  return screen.getByRole('dialog', { name: 'Tipo' });
}

function optionRow(name: string | RegExp) {
  return within(panel()).getByText(name).closest('label') as HTMLElement;
}

function Harness({
  initial = [],
  onChange = vi.fn(),
  pickerOptions = options,
  ...props
}: {
  initial?: string[];
  onChange?: (selected: string[]) => void;
  pickerOptions?: MultiSelectOption[];
  loading?: boolean;
  error?: boolean;
  onRetry?: () => void;
  keepOptionsVisible?: boolean;
  loadingLabel?: string;
  errorLabel?: string;
}) {
  const [selected, setSelected] = useState(initial);
  return (
    <MultiSelect
      id="picker"
      label="Tipo"
      options={multiSelectOptions({
        entries: pickerOptions,
        selected,
        missingLabel: () => 'Nome non disponibile',
      })}
      selected={selected}
      onChange={(next) => {
        setSelected(next);
        onChange(next);
      }}
      {...props}
    />
  );
}

const secondaryOptions: MultiSelectOption[] = [
  { value: 'alpha', label: 'Voce', secondary: 'Attiva' },
  { value: 'beta', label: 'Voce', secondary: 'Revocata' },
];

function DisabledHarness({
  disabled = false,
  onChange = vi.fn(),
}: {
  disabled?: boolean;
  onChange?: (selected: string[]) => void;
}) {
  const [selected, setSelected] = useState<string[]>([]);
  return (
    <fieldset disabled={disabled}>
      <MultiSelect
        id="picker"
        label="Tipo"
        options={options}
        selected={selected}
        onChange={(next) => {
          setSelected(next);
          onChange(next);
        }}
      />
    </fieldset>
  );
}

describe('multiSelectOptions', () => {
  it('appends selected values without an entry under a generic readable fallback', () => {
    const result = multiSelectOptions({
      entries: options,
      selected: ['alpha', 'missing'],
      missingLabel: () => 'Nome non disponibile',
    });
    expect(result).toContainEqual({ value: 'alpha', label: 'Alpha' });
    expect(result).toContainEqual({ value: 'missing', label: 'Nome non disponibile' });
  });

  it('keeps secondary info only when labels collide and drops duplicate values', () => {
    const result = multiSelectOptions({
      entries: [
        { value: 'a', label: 'Stesso nome', secondary: 'Attiva' },
        { value: 'b', label: 'Stesso nome', secondary: 'Revocata' },
        { value: 'c', label: 'Nome unico', secondary: 'Attiva' },
        { value: 'a', label: 'Stesso nome', secondary: 'Attiva' },
      ],
      selected: [],
      missingLabel: () => 'Nome non disponibile',
    });
    expect(result).toEqual([
      { value: 'a', label: 'Stesso nome', secondary: 'Attiva' },
      { value: 'b', label: 'Stesso nome', secondary: 'Revocata' },
      { value: 'c', label: 'Nome unico' },
    ]);
  });

  it('resolves every missing selection through the caller fallback', () => {
    const result = multiSelectOptions({
      entries: [],
      selected: ['one', 'two'],
      missingLabel: (value) => `Sconosciuto ${value}`,
    });
    expect(result).toEqual([
      { value: 'one', label: 'Sconosciuto one' },
      { value: 'two', label: 'Sconosciuto two' },
    ]);
  });
});

describe('MultiSelect picker', () => {
  it('shows a compact trigger with the selection summary and a labelled dialog panel', async () => {
    renderWithProviders(<Harness />);
    expect(trigger()).toHaveTextContent('Nessun filtro');
    expect(trigger()).toHaveAttribute('aria-haspopup', 'dialog');
    expect(trigger()).toHaveAttribute('aria-expanded', 'false');
    await userEvent.click(trigger());
    expect(trigger()).toHaveAttribute('aria-expanded', 'true');
    expect(trigger()).toHaveAttribute('aria-controls', panel().id);
    expect(panel()).toBeVisible();
    expect(within(panel()).getByRole('group', { name: 'Tipo' })).toBeVisible();
  });

  it('scrolls an opened panel into the nearest scrollport when supported', async () => {
    const originalScrollIntoView = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      'scrollIntoView',
    );
    const scrollIntoView = vi.fn();
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', {
      configurable: true,
      value: scrollIntoView,
    });

    try {
      renderWithProviders(<Harness />);
      await userEvent.click(trigger());
      expect(scrollIntoView).toHaveBeenCalledTimes(1);
      expect(scrollIntoView).toHaveBeenCalledWith({ block: 'nearest' });
    } finally {
      if (originalScrollIntoView === undefined) {
        Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView');
      } else {
        Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', originalScrollIntoView);
      }
    }
  });

  it('shows the selected name when exactly one value is picked', () => {
    renderWithProviders(<Harness initial={['alpha']} />);
    expect(trigger()).toHaveTextContent('Alpha');
  });

  it('falls back to the generic unavailable name when the single selection has no option row', () => {
    renderWithProviders(
      <MultiSelect id="picker" label="Tipo" options={[]} selected={['gone']} onChange={vi.fn()} />,
    );
    expect(trigger()).toHaveTextContent('Nome non disponibile');
    expect(trigger()).not.toHaveTextContent('gone');
  });

  it('uses the caller empty selection label when provided and keeps the default otherwise', () => {
    renderWithProviders(
      <MultiSelect
        id="picker"
        label="Tipo"
        options={options}
        selected={[]}
        onChange={vi.fn()}
        emptySelectionLabel="Nessuno strumento abilitato."
      />,
    );
    expect(trigger()).toHaveTextContent('Nessuno strumento abilitato.');
  });

  it('shows a count when several values are picked', () => {
    renderWithProviders(<Harness initial={['alpha', 'beta']} />);
    expect(trigger()).toHaveTextContent('2 selezionati');
  });

  it('shows a generic fallback without raw ids for a selection without a known name', () => {
    renderWithProviders(<Harness initial={['wsp_01j5rawidentifier0000000a']} />);
    expect(trigger()).toHaveTextContent('Nome non disponibile');
    expect(trigger()).not.toHaveTextContent('wsp_01j5rawidentifier');
  });

  it('toggles checkboxes without closing the panel and shows a visible tick on selected rows', async () => {
    const onChange = vi.fn();
    renderWithProviders(<Harness onChange={onChange} />);
    await userEvent.click(trigger());
    const alphaRow = optionRow('Alpha');
    expect(alphaRow).toHaveClass('min-h-11');
    expect(within(alphaRow).getByRole('checkbox')).not.toBeChecked();
    await userEvent.click(within(alphaRow).getByRole('checkbox'));
    expect(onChange).toHaveBeenLastCalledWith(['alpha']);
    expect(panel()).toBeVisible();
    expect(within(alphaRow).getByRole('checkbox')).toBeChecked();
    await userEvent.click(within(alphaRow).getByRole('checkbox'));
    expect(onChange).toHaveBeenLastCalledWith([]);
    expect(within(alphaRow).getByRole('checkbox')).not.toBeChecked();
    expect(panel()).toBeVisible();
  });

  it('keeps a removable row for selections without a known name', async () => {
    renderWithProviders(<Harness initial={['gone']} />);
    await userEvent.click(trigger());
    const missingRow = optionRow('Nome non disponibile');
    expect(within(missingRow).getByRole('checkbox')).toBeChecked();
    await userEvent.click(within(missingRow).getByRole('checkbox'));
    expect(trigger()).toHaveTextContent('Nessun filtro');
  });

  it('closes on Escape and returns focus to the trigger', async () => {
    renderWithProviders(<Harness />);
    trigger().focus();
    await userEvent.keyboard('{Enter}');
    expect(panel()).toBeVisible();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog', { name: 'Tipo' })).toBeNull();
    expect(trigger()).toHaveFocus();
  });

  it('toggles closed on a second trigger click and keeps focus on the trigger', async () => {
    renderWithProviders(<Harness />);
    await userEvent.click(trigger());
    expect(panel()).toBeVisible();
    await userEvent.click(trigger());
    expect(screen.queryByRole('dialog', { name: 'Tipo' })).toBeNull();
    expect(trigger()).toHaveFocus();
  });

  it('closes on an outside pointer press without stealing focus', async () => {
    renderWithProviders(<Harness />);
    trigger().focus();
    await userEvent.keyboard('{Enter}');
    await act(async () => {
      document.body.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true }));
    });
    expect(screen.queryByRole('dialog', { name: 'Tipo' })).toBeNull();
    expect(trigger()).not.toHaveFocus();
  });

  it('focuses the first choice on open, then closes when Tab leaves the picker', async () => {
    renderWithProviders(<Harness />);
    trigger().focus();
    await userEvent.keyboard('{Enter}');
    expect(within(optionRow('Alpha')).getByRole('checkbox')).toHaveFocus();
    await userEvent.tab();
    expect(within(optionRow('Beta')).getByRole('checkbox')).toHaveFocus();
    await userEvent.tab();
    expect(screen.queryByRole('dialog', { name: 'Tipo' })).toBeNull();
    expect(trigger()).not.toHaveFocus();
  });

  it('toggles a choice with the space key without closing the panel', async () => {
    const onChange = vi.fn();
    renderWithProviders(<Harness onChange={onChange} />);
    trigger().focus();
    await userEvent.keyboard('{Enter}');
    await userEvent.keyboard(' ');
    expect(onChange).toHaveBeenLastCalledWith(['alpha']);
    expect(panel()).toBeVisible();
  });

  it('does not offer a search input when only a few choices are available', async () => {
    renderWithProviders(<Harness />);
    await userEvent.click(trigger());
    expect(screen.queryByLabelText('Cerca nell’elenco')).toBeNull();
  });

  it('offers a search input that narrows many choices and supports a no-match state', async () => {
    renderWithProviders(<Harness pickerOptions={manyOptions} />);
    await userEvent.click(trigger());
    const search = screen.getByLabelText('Cerca nell’elenco');
    await userEvent.type(search, 'Voce 3');
    expect(screen.getByText('Voce 3')).toBeVisible();
    expect(screen.queryByText('Voce 4')).toBeNull();
    await userEvent.clear(search);
    await userEvent.type(search, 'assente');
    expect(screen.getByText('Nessuna voce disponibile.')).toBeVisible();
  });

  it('renders an explicit loading state inside the panel', async () => {
    renderWithProviders(<Harness loading />);
    await userEvent.click(trigger());
    expect(screen.getByText('Caricamento elenco…')).toBeVisible();
  });

  it('renders an explicit error state with a retry action', async () => {
    const onRetry = vi.fn();
    renderWithProviders(<Harness error onRetry={onRetry} />);
    await userEvent.click(trigger());
    expect(screen.getByRole('alert')).toHaveTextContent('Elenco momentaneamente non disponibile.');
    await userEvent.click(screen.getByRole('button', { name: 'Riprova' }));
    expect(onRetry).toHaveBeenCalledTimes(1);
    expect(panel()).toBeVisible();
  });

  it('renders an explicit empty state without pretending there was an error', async () => {
    renderWithProviders(<Harness pickerOptions={[]} />);
    await userEvent.click(trigger());
    expect(screen.getByText('Nessuna voce disponibile.')).toBeVisible();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('toggles exactly once from a whole-row click and keeps the panel open', async () => {
    const onChange = vi.fn();
    renderWithProviders(<Harness onChange={onChange} />);
    await userEvent.click(trigger());
    const alphaRow = optionRow('Alpha');
    await userEvent.click(alphaRow);
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenLastCalledWith(['alpha']);
    expect(within(alphaRow).getByRole('checkbox')).toBeChecked();
    expect(panel()).toBeVisible();
    await userEvent.click(alphaRow);
    expect(onChange).toHaveBeenCalledTimes(2);
    expect(onChange).toHaveBeenLastCalledWith([]);
    expect(within(alphaRow).getByRole('checkbox')).not.toBeChecked();
    expect(panel()).toBeVisible();
  });

  it('toggles exactly once from the text, secondary, tick and checkbox regions', async () => {
    const onChange = vi.fn();
    renderWithProviders(<Harness onChange={onChange} pickerOptions={secondaryOptions} />);
    await userEvent.click(trigger());
    const row = optionRow('Revocata');
    const checkbox = within(row).getByRole('checkbox');
    const tick = row.querySelector('span[aria-hidden="true"]') as HTMLElement;
    await userEvent.click(within(row).getByText('Voce'));
    expect(onChange).toHaveBeenCalledTimes(1);
    await userEvent.click(within(row).getByText('Revocata'));
    expect(onChange).toHaveBeenCalledTimes(2);
    expect(onChange).toHaveBeenLastCalledWith([]);
    await userEvent.click(tick);
    expect(onChange).toHaveBeenCalledTimes(3);
    await userEvent.click(checkbox);
    expect(onChange).toHaveBeenCalledTimes(4);
    expect(onChange).toHaveBeenLastCalledWith([]);
    expect(panel()).toBeVisible();
  });

  it('keeps decorative row layers click transparent and the focus ring on the native input', async () => {
    renderWithProviders(<Harness />);
    await userEvent.click(trigger());
    const alphaRow = optionRow('Alpha');
    const checkbox = within(alphaRow).getByRole('checkbox');
    const textLayer = within(alphaRow).getByText('Alpha').parentElement as HTMLElement;
    expect(alphaRow.className).toContain('min-h-11');
    expect(textLayer.className).toContain('pointer-events-none');
    expect(alphaRow.querySelector('span[aria-hidden="true"]')?.className).toContain(
      'pointer-events-none',
    );
    expect(checkbox.className).toContain('focus-visible:ring-2');
    expect(checkbox.className).toContain('focus-visible:ring-accent');
  });

  it('ignores option row clicks while the surrounding fieldset is disabled', async () => {
    const onChange = vi.fn();
    const { rerender } = renderWithProviders(<DisabledHarness onChange={onChange} />);
    await userEvent.click(trigger());
    await userEvent.click(optionRow('Alpha'));
    expect(onChange).toHaveBeenCalledTimes(1);
    rerender(<DisabledHarness disabled onChange={onChange} />);
    expect(within(panel()).getByRole('checkbox', { name: 'Beta' })).toBeDisabled();
    await userEvent.click(optionRow('Beta'));
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(within(panel()).getByRole('checkbox', { name: 'Beta' })).not.toBeChecked();
    expect(panel()).toBeVisible();
  });
});

describe('MultiSelect status options', () => {
  it('blocks the options behind the default loading state', async () => {
    renderWithProviders(<Harness loading />);
    await userEvent.click(trigger());
    expect(screen.getByText('Caricamento elenco…')).toBeVisible();
    expect(screen.queryByText('Alpha')).toBeNull();
    expect(screen.queryByText('Beta')).toBeNull();
  });

  it('blocks the options behind an explicit non persistent error state', async () => {
    renderWithProviders(<Harness error keepOptionsVisible={false} onRetry={vi.fn()} />);
    await userEvent.click(trigger());
    expect(screen.getByRole('alert')).toHaveTextContent('Elenco momentaneamente non disponibile.');
    expect(screen.queryByText('Alpha')).toBeNull();
    expect(screen.queryByText('Beta')).toBeNull();
  });

  it('keeps the available options visible alongside the loading status when requested', async () => {
    renderWithProviders(<Harness loading keepOptionsVisible />);
    await userEvent.click(trigger());
    expect(screen.getByText('Caricamento elenco…')).toBeVisible();
    expect(screen.getByText('Alpha')).toBeVisible();
    expect(screen.getByText('Beta')).toBeVisible();
    expect(screen.queryByText('Nessuna voce disponibile.')).toBeNull();
  });

  it('keeps the available options visible alongside the error alert and retry when requested', async () => {
    const onRetry = vi.fn();
    renderWithProviders(<Harness error keepOptionsVisible onRetry={onRetry} />);
    await userEvent.click(trigger());
    expect(screen.getByRole('alert')).toHaveTextContent('Elenco momentaneamente non disponibile.');
    expect(screen.getByText('Alpha')).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Riprova' }));
    expect(onRetry).toHaveBeenCalledTimes(1);
    expect(panel()).toBeVisible();
    expect(screen.getByText('Beta')).toBeVisible();
  });

  it('omits the empty warning while loading with no options', async () => {
    renderWithProviders(<Harness loading keepOptionsVisible pickerOptions={[]} />);
    await userEvent.click(trigger());
    expect(screen.getByText('Caricamento elenco…')).toBeVisible();
    expect(screen.queryByText('Nessuna voce disponibile.')).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('omits the empty warning while failing with no options', async () => {
    renderWithProviders(<Harness error keepOptionsVisible pickerOptions={[]} onRetry={vi.fn()} />);
    await userEvent.click(trigger());
    expect(screen.getByRole('alert')).toHaveTextContent('Elenco momentaneamente non disponibile.');
    expect(screen.getByRole('button', { name: 'Riprova' })).toBeVisible();
    expect(screen.queryByText('Nessuna voce disponibile.')).toBeNull();
    expect(screen.queryByText('Caricamento elenco…')).toBeNull();
  });

  it('shows the empty warning only when ready without options', async () => {
    renderWithProviders(<Harness keepOptionsVisible pickerOptions={[]} />);
    await userEvent.click(trigger());
    expect(screen.getByText('Nessuna voce disponibile.')).toBeVisible();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.queryByText('Caricamento elenco…')).toBeNull();
  });

  it('never mixes a search miss with a status message', async () => {
    renderWithProviders(<Harness loading keepOptionsVisible pickerOptions={manyOptions} />);
    await userEvent.click(trigger());
    await userEvent.type(screen.getByLabelText('Cerca nell’elenco'), 'assente');
    expect(screen.getByText('Caricamento elenco…')).toBeVisible();
    expect(screen.queryByText('Nessuna voce disponibile.')).toBeNull();
  });

  it('shows the empty search warning when ready without any matching option', async () => {
    renderWithProviders(<Harness keepOptionsVisible pickerOptions={manyOptions} />);
    await userEvent.click(trigger());
    await userEvent.type(screen.getByLabelText('Cerca nell’elenco'), 'assente');
    expect(screen.getByText('Nessuna voce disponibile.')).toBeVisible();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.queryByText('Caricamento elenco…')).toBeNull();
  });

  it('uses the caller loading label when provided', async () => {
    renderWithProviders(<Harness loading keepOptionsVisible loadingLabel="Caricamento tipi…" />);
    await userEvent.click(trigger());
    expect(screen.getByText('Caricamento tipi…')).toBeVisible();
    expect(screen.queryByText('Caricamento elenco…')).toBeNull();
  });

  it('uses the caller error label and keeps the default retry label', async () => {
    renderWithProviders(
      <Harness error keepOptionsVisible errorLabel="Catalogo non disponibile." onRetry={vi.fn()} />,
    );
    await userEvent.click(trigger());
    expect(screen.getByRole('alert')).toHaveTextContent('Catalogo non disponibile.');
    expect(screen.queryByText('Elenco momentaneamente non disponibile.')).toBeNull();
    expect(screen.getByRole('button', { name: 'Riprova' })).toBeVisible();
  });
});
