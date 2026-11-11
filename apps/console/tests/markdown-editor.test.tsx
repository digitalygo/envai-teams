import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useState } from 'react';
import { MarkdownEditor } from '@/components/markdown-editor';
import { renderWithProviders } from './helpers';

const label = 'Prompt di sistema';

const toolbarLabels = [
  'Titolo di sezione',
  'Grassetto',
  'Corsivo',
  'Elenco puntato',
  'Elenco numerato',
  'Citazione',
  'Codice inline',
  'Blocco di codice',
  'Collegamento',
];

type EditorOptions = {
  initialValue?: string;
  disabled?: boolean;
  hint?: string;
  error?: string;
  inDisabledFieldset?: boolean;
  applyChanges?: boolean;
  transformValue?: (next: string) => string;
};

function setup(options: EditorOptions = {}) {
  const onChange = vi.fn();
  const applyChanges = options.applyChanges ?? true;

  function Bound() {
    const [value, setValue] = useState(options.initialValue ?? '');
    return (
      <MarkdownEditor
        id="agent-prompt"
        label={label}
        value={value}
        onChange={(next) => {
          onChange(next);
          if (applyChanges) {
            setValue(options.transformValue ? options.transformValue(next) : next);
          }
        }}
        hint={options.hint}
        error={options.error}
        disabled={options.disabled}
      />
    );
  }

  const view = renderWithProviders(
    options.inDisabledFieldset ? (
      <fieldset disabled>
        <Bound />
      </fieldset>
    ) : (
      <Bound />
    ),
  );

  return { onChange, ...view };
}

function promptTextarea(): HTMLTextAreaElement {
  const textarea = screen.getByRole('textbox', { name: label });
  expect(textarea).toBeInstanceOf(HTMLTextAreaElement);
  return textarea as HTMLTextAreaElement;
}

function selectText(start: number, end: number) {
  const textarea = promptTextarea();
  textarea.focus();
  textarea.setSelectionRange(start, end);
  return textarea;
}

function toolbarButton(name: string) {
  return screen.getByRole('button', { name });
}

async function openPreview() {
  await userEvent.click(toolbarButton('Anteprima'));
  return screen.getByRole('region', { name: 'Anteprima del prompt' });
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('field semantics', () => {
  it('renders the native textarea under the field label with the agreed id and hardening', () => {
    setup({ initialValue: 'Contenuto iniziale' });
    const textarea = promptTextarea();
    expect(textarea.id).toBe('agent-prompt');
    expect(textarea).toHaveAttribute('spellcheck', 'false');
    expect(textarea).toHaveValue('Contenuto iniziale');
    expect(textarea).toHaveClass('font-mono');
    expect(textarea).toHaveClass('text-base');
    expect(textarea).toHaveClass('sm:text-sm');
    expect(textarea).toHaveClass('min-w-0');
    expect(screen.getByText(label)).toHaveAttribute('for', 'agent-prompt');
  });

  it('forwards hint and error into aria-describedby and aria-invalid', () => {
    setup({ hint: 'Obbligatorio per ogni agente.', error: 'Il prompt è obbligatorio.' });
    const textarea = promptTextarea();
    expect(textarea).toHaveAttribute('aria-describedby', 'agent-prompt-hint agent-prompt-error');
    expect(textarea).toHaveAttribute('aria-invalid', 'true');
    expect(screen.getByText('Obbligatorio per ogni agente.')).toHaveAttribute(
      'id',
      'agent-prompt-hint',
    );
    expect(screen.getByText('Il prompt è obbligatorio.')).toHaveAttribute(
      'id',
      'agent-prompt-error',
    );
  });

  it('omits aria attributes when hint and error are absent', () => {
    setup();
    const textarea = promptTextarea();
    expect(textarea).not.toHaveAttribute('aria-describedby');
    expect(textarea).not.toHaveAttribute('aria-invalid');
    expect(screen.queryByText('Obbligatorio per ogni agente.')).not.toBeInTheDocument();
  });

  it('keeps raw typing byte exact without normalization', async () => {
    const { onChange } = setup();
    const raw = '  inizio con spazi   \n\nriga vuota sopra  \t\n';
    fireEvent.change(promptTextarea(), { target: { value: raw } });
    expect(onChange).toHaveBeenCalledWith(raw);
    expect(promptTextarea()).toHaveValue(raw);
    await userEvent.type(promptTextarea(), 'coda');
    expect(onChange).toHaveBeenLastCalledWith(`${raw}coda`);
    expect(promptTextarea()).toHaveValue(`${raw}coda`);
  });

  it('stays fully controlled when the parent rejects the change', () => {
    const { onChange } = setup({ applyChanges: false });
    fireEvent.change(promptTextarea(), { target: { value: 'bozza rifiutata' } });
    expect(onChange).toHaveBeenCalledWith('bozza rifiutata');
    expect(promptTextarea()).toHaveValue('');
  });
});

describe('toolbar edits', () => {
  it.each([
    ['Titolo di sezione', '## '],
    ['Elenco puntato', '- '],
    ['Citazione', '> '],
  ])('inserts %s at the caret of an empty document', async (name, prefix) => {
    const { onChange } = setup();
    await userEvent.click(toolbarButton(name));
    expect(onChange).toHaveBeenLastCalledWith(prefix);
    expect(promptTextarea()).toHaveValue(prefix);
    expect(promptTextarea().selectionStart).toBe(prefix.length);
    expect(promptTextarea().selectionEnd).toBe(prefix.length);
    expect(document.activeElement).toBe(promptTextarea());
  });

  it('wraps the selected text with bold markers and preserves the surrounding bytes', async () => {
    const { onChange } = setup({ initialValue: 'Benvenuto nel team' });
    selectText(10, 13);
    await userEvent.click(toolbarButton('Grassetto'));
    expect(onChange).toHaveBeenLastCalledWith('Benvenuto **nel** team');
    const textarea = promptTextarea();
    expect(textarea).toHaveValue('Benvenuto **nel** team');
    expect(textarea.selectionStart).toBe(12);
    expect(textarea.selectionEnd).toBe(15);
    expect(document.activeElement).toBe(textarea);
  });

  it('unwraps the exact marker pair when the selection includes it', async () => {
    const { onChange } = setup({ initialValue: 'Benvenuto **nel** team' });
    selectText(10, 17);
    await userEvent.click(toolbarButton('Grassetto'));
    expect(onChange).toHaveBeenLastCalledWith('Benvenuto nel team');
    expect(promptTextarea().selectionStart).toBe(10);
    expect(promptTextarea().selectionEnd).toBe(13);
  });

  it('inserts the bold pair at the caret of an empty document', async () => {
    const { onChange } = setup();
    await userEvent.click(toolbarButton('Grassetto'));
    expect(onChange).toHaveBeenLastCalledWith('****');
    expect(promptTextarea().selectionStart).toBe(2);
    expect(promptTextarea().selectionEnd).toBe(2);
  });

  it('restores the caret without a pending edit when the toolbar changes nothing', async () => {
    const { onChange } = setup({ initialValue: 'x\n\n\ny' });
    selectText(2, 3);
    await userEvent.click(toolbarButton('Elenco puntato'));
    expect(onChange).toHaveBeenLastCalledWith('x\n\n\ny');
    const textarea = promptTextarea();
    expect(textarea).toHaveValue('x\n\n\ny');
    expect(document.activeElement).toBe(textarea);
    expect([textarea.selectionStart, textarea.selectionEnd]).toEqual([2, 3]);
  });

  it('continues typing at the restored caret after a toolbar insert', async () => {
    setup();
    await userEvent.click(toolbarButton('Grassetto'));
    const textarea = promptTextarea();
    expect(document.activeElement).toBe(textarea);
    expect(textarea.selectionStart).toBe(2);
    expect(textarea.selectionEnd).toBe(2);
    await userEvent.keyboard('pippo');
    expect(promptTextarea()).toHaveValue('**pippo**');
  });

  it('activates toolbar actions with the keyboard', async () => {
    const { onChange } = setup({ initialValue: 'testo' });
    await userEvent.tab();
    await userEvent.keyboard('{Enter}');
    expect(onChange).toHaveBeenLastCalledWith('## testo');
  });

  it('prefixes every meaningful line and skips blank lines with the bulleted list', async () => {
    const { onChange } = setup({ initialValue: 'uno\n\ndue' });
    selectText(0, 8);
    await userEvent.click(toolbarButton('Elenco puntato'));
    expect(onChange).toHaveBeenLastCalledWith('- uno\n\n- due');
    expect(promptTextarea().selectionStart).toBe(0);
    expect(promptTextarea().selectionEnd).toBe(12);
  });

  it('numbers meaningful lines incrementally', async () => {
    const { onChange } = setup({ initialValue: 'uno\ndue' });
    selectText(0, 7);
    await userEvent.click(toolbarButton('Elenco numerato'));
    expect(onChange).toHaveBeenLastCalledWith('1. uno\n2. due');
  });

  it('wraps the selection with inline code markers', async () => {
    const { onChange } = setup({ initialValue: 'valore' });
    selectText(0, 6);
    await userEvent.click(toolbarButton('Codice inline'));
    expect(onChange).toHaveBeenLastCalledWith('`valore`');
    expect(promptTextarea().selectionStart).toBe(1);
    expect(promptTextarea().selectionEnd).toBe(7);
  });

  it('fences the selected lines and keeps the selection on the content', async () => {
    const { onChange } = setup({ initialValue: 'contesto' });
    selectText(0, 8);
    await userEvent.click(toolbarButton('Blocco di codice'));
    expect(onChange).toHaveBeenLastCalledWith('```\ncontesto\n```');
    expect(promptTextarea().selectionStart).toBe(4);
    expect(promptTextarea().selectionEnd).toBe(12);
  });

  it('inserts the link placeholder and selects it on an empty selection', async () => {
    const { onChange } = setup();
    await userEvent.click(toolbarButton('Collegamento'));
    expect(onChange).toHaveBeenLastCalledWith('[testo del collegamento](https://)');
    expect(promptTextarea().selectionStart).toBe(1);
    expect(promptTextarea().selectionEnd).toBe(23);
  });

  it('wraps the selected text into a link and selects the URL', async () => {
    const { onChange } = setup({ initialValue: 'vedi fonte qui' });
    selectText(5, 10);
    await userEvent.click(toolbarButton('Collegamento'));
    expect(onChange).toHaveBeenLastCalledWith('vedi [fonte](https://) qui');
    expect(promptTextarea().selectionStart).toBe(13);
    expect(promptTextarea().selectionEnd).toBe(21);
  });
});

describe('write and preview switch', () => {
  it('toggles modes with accessible pressed state without touching the value', async () => {
    const { onChange } = setup({ initialValue: 'Contenuto **di prova**' });
    const write = toolbarButton('Scrivi');
    const preview = toolbarButton('Anteprima');
    expect(write).toHaveAttribute('aria-pressed', 'true');
    expect(preview).toHaveAttribute('aria-pressed', 'false');

    const region = await openPreview();
    expect(screen.queryByRole('textbox', { name: label })).not.toBeInTheDocument();
    expect(region).toBeInTheDocument();
    expect(preview).toHaveAttribute('aria-pressed', 'true');
    expect(write).toHaveAttribute('aria-pressed', 'false');
    expect(onChange).not.toHaveBeenCalled();

    await userEvent.click(write);
    expect(screen.getByRole('textbox', { name: label })).toHaveValue('Contenuto **di prova**');
    expect(write).toHaveAttribute('aria-pressed', 'true');
    expect(preview).toHaveAttribute('aria-pressed', 'false');
    expect(onChange).not.toHaveBeenCalled();
  });

  it('renders allowed markdown with styled links and bounded code in preview', async () => {
    const content = [
      '# Ruolo',
      'Sei un assistente **attento** con *precisione*.',
      '- Primo punto',
      '- Secondo punto',
      '> Nota importante',
      'Codice inline `x = 1` e blocco:',
      '```ts\nconst valore = 1;\n```',
      '[Fonte valida](https://example.com/fonte)',
    ].join('\n\n');
    setup({ initialValue: content });
    const region = await openPreview();
    expect(screen.getByRole('heading', { name: 'Ruolo', level: 1 })).toBeInTheDocument();
    await waitFor(() =>
      expect(region.querySelector('[data-streamdown=strong]')).toHaveTextContent('attento'),
    );
    expect(within(region).getByText('precisione').closest('em')).not.toBeNull();
    expect(within(region).getAllByRole('listitem')).toHaveLength(2);
    expect(within(region).getByText('Nota importante').closest('blockquote')).not.toBeNull();
    expect(within(region).getByText('x = 1').closest('code')).not.toBeNull();
    await waitFor(() =>
      expect(region.querySelector('pre')?.textContent).toContain('const valore = 1;'),
    );
    const link = within(region).getByRole('link', { name: 'Fonte valida' });
    expect(link).toHaveAttribute('href', 'https://example.com/fonte');
    expect(link).toHaveAttribute('target', '_blank');
    expect(link).toHaveAttribute('rel', 'noopener noreferrer');
    expect(link).toHaveAttribute('referrerpolicy', 'no-referrer');
    expect(within(region).queryAllByRole('button')).toHaveLength(0);
  });

  it('shows a placeholder for an empty prompt instead of an empty preview', async () => {
    setup();
    const region = await openPreview();
    expect(region).toHaveTextContent('Nessun contenuto da mostrare in anteprima.');
  });

  it('confines long code lines with horizontal scrolling inside the bounded preview', async () => {
    const longCode = '```\nconst lunga = "' + 'x'.repeat(300) + '";\n```';
    setup({ initialValue: longCode });
    const region = await openPreview();
    expect(region).toHaveClass('min-w-0');
    expect(region).toHaveClass('overflow-y-auto');
    await waitFor(() => expect(region.querySelector('pre')).not.toBeNull());
    const typography = region.querySelector('div');
    expect(typography).toHaveClass('[&_pre]:overflow-x-auto');
    expect(typography).toHaveClass('[&_table]:overflow-x-auto');
  });

  it('wraps the toolbar and keeps 44px targets in the write mode header', () => {
    setup();
    const toolbar = screen.getByRole('group', { name: 'Strumenti Markdown' });
    expect(toolbar).toHaveClass('flex-wrap');
    expect(toolbar).toHaveClass('min-w-0');
    const modeSwitch = screen.getByRole('group', { name: "Modalità dell'editor" });
    expect(modeSwitch).toHaveClass('shrink-0');
    expect(screen.getByRole('button', { name: 'Titolo di sezione' })).toHaveClass('size-11');
  });
});

describe('preview hardening', () => {
  const malicious = [
    '# Titolo',
    '[Fonte valida](https://example.com/fonte)',
    '[eseguibile](javascript:alert%281%29)',
    '[dati](data:text/html,ciao)',
    '[relativo](/segreto)',
    '[protocollo](//example.com)',
    '[archivo](file:///etc/passwd)',
    '![traccia](https://example.com/pixel.png)',
    '<script>window.exfiltrated = true</script>',
    '<iframe src="https://example.com/frame"></iframe>',
    '<svg onload="alert(1)"></svg>',
    '<img src="https://example.com/pixel" onerror="alert(1)">',
    '<style>body { background: red }</style>',
    '<p id="clobber">Sostituzione</p>',
  ].join('\n\n');

  function stubNetworkAndStorage() {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    const storageSpies = [
      vi.spyOn(Storage.prototype, 'setItem'),
      vi.spyOn(Storage.prototype, 'getItem'),
      vi.spyOn(Storage.prototype, 'removeItem'),
    ];
    return { fetchMock, storageSpies };
  }

  it('renders only allowlisted elements with safe absolute links and no raw html', async () => {
    const { fetchMock } = stubNetworkAndStorage();
    const { container } = setup({ initialValue: malicious });
    const region = await openPreview();
    await waitFor(() =>
      expect(within(region).getByRole('heading', { name: 'Titolo' })).toBeInTheDocument(),
    );
    const link = within(region).getByRole('link', { name: 'Fonte valida' });
    expect(link).toHaveAttribute('href', 'https://example.com/fonte');
    expect(within(region).getAllByRole('link')).toHaveLength(1);
    expect(
      region.querySelector('script, iframe, svg, img, style, video, audio, object, embed'),
    ).toBeNull();
    expect(container.querySelector('#clobber')).toBeNull();
    const toolbar = screen.getByRole('group', { name: 'Strumenti Markdown' });
    const toolbarIcons = toolbar.querySelectorAll('svg');
    expect(toolbarIcons).toHaveLength(toolbarLabels.length);
    expect(container.querySelectorAll('svg')).toHaveLength(toolbarIcons.length);
    for (const icon of toolbarIcons) {
      expect(icon).toHaveAttribute('aria-hidden', 'true');
      expect(icon.closest('button')?.getAttribute('aria-label')).not.toBeNull();
    }
    expect(container.querySelectorAll('script, iframe, img, style')).toHaveLength(0);
    await waitFor(() => expect(fetchMock).not.toHaveBeenCalled());
  });

  it('never fetches remote media or touches browser storage while previewing', async () => {
    const { fetchMock, storageSpies } = stubNetworkAndStorage();
    setup({ initialValue: malicious });
    const region = await openPreview();
    await waitFor(() =>
      expect(within(region).getByRole('heading', { name: 'Titolo' })).toBeInTheDocument(),
    );
    await userEvent.click(toolbarButton('Scrivi'));
    await userEvent.click(toolbarButton('Anteprima'));
    await userEvent.click(toolbarButton('Scrivi'));
    expect(fetchMock).not.toHaveBeenCalled();
    for (const spy of storageSpies) {
      expect(spy).not.toHaveBeenCalled();
    }
  });
});

describe('disabled prop', () => {
  it('disables the textarea, every toolbar button, and the mode switch', async () => {
    const { onChange } = setup({ disabled: true });
    const textarea = promptTextarea();
    expect(textarea).toBeDisabled();
    for (const name of toolbarLabels) {
      expect(toolbarButton(name)).toBeDisabled();
    }
    expect(toolbarButton('Scrivi')).toBeDisabled();
    expect(toolbarButton('Anteprima')).toBeDisabled();

    await userEvent.click(toolbarButton('Grassetto'));
    await userEvent.type(textarea, 'x');
    expect(onChange).not.toHaveBeenCalled();
    expect(textarea).toHaveValue('');

    await userEvent.click(toolbarButton('Anteprima'));
    expect(screen.getByRole('textbox', { name: label })).toBeInTheDocument();
    expect(screen.queryByRole('region', { name: 'Anteprima del prompt' })).not.toBeInTheDocument();
  });
});

describe('parent fieldset disabled', () => {
  it('keeps native disabled semantics without fighting the fieldset', async () => {
    const { onChange } = setup({ inDisabledFieldset: true });
    const textarea = promptTextarea();
    expect(textarea.matches(':disabled')).toBe(true);
    for (const name of toolbarLabels) {
      expect(toolbarButton(name).matches(':disabled')).toBe(true);
    }

    await userEvent.click(toolbarButton('Grassetto'));
    await userEvent.type(textarea, 'x');
    expect(onChange).not.toHaveBeenCalled();
    expect(textarea).toHaveValue('');

    await userEvent.click(toolbarButton('Anteprima'));
    expect(screen.getByRole('textbox', { name: label })).toBeInTheDocument();
  });

  it('keeps every control enabled outside a disabled fieldset', () => {
    setup();
    expect(promptTextarea().matches(':disabled')).toBe(false);
    expect(toolbarButton('Grassetto').matches(':disabled')).toBe(false);
    expect(toolbarButton('Anteprima').matches(':disabled')).toBe(false);
  });
});

describe('parent-rejected edits after toolbar actions', () => {
  it('does not move the caret or crash when the parent ignores the change', async () => {
    const { onChange } = setup({ applyChanges: false });
    await userEvent.click(toolbarButton('Grassetto'));
    expect(onChange).toHaveBeenCalledWith('****');
    expect(promptTextarea()).toHaveValue('');

    const region = await openPreview();
    expect(region).toHaveTextContent('Nessun contenuto da mostrare in anteprima.');

    await userEvent.click(toolbarButton('Scrivi'));
    expect(promptTextarea()).toHaveValue('');
    expect(promptTextarea().selectionStart).toBe(0);
  });

  it('restores focus and selection only when the parent applies the change', async () => {
    const { onChange } = setup({ applyChanges: true, initialValue: 'contesto' });
    selectText(0, 8);
    await userEvent.click(toolbarButton('Grassetto'));
    expect(onChange).toHaveBeenCalledWith('**contesto**');
    const textarea = promptTextarea();
    expect(document.activeElement).toBe(textarea);
    expect(textarea.selectionStart).toBe(2);
    expect(textarea.selectionEnd).toBe(10);
  });

  it('never restores the caret when the parent applies a different value', async () => {
    const { onChange } = setup({
      transformValue: (next) => (next === '****' ? 'altro testo' : next),
    });
    await userEvent.click(toolbarButton('Grassetto'));
    expect(onChange).toHaveBeenCalledWith('****');
    const textarea = promptTextarea();
    expect(textarea).toHaveValue('altro testo');
    expect(document.activeElement).not.toBe(textarea);
    expect([textarea.selectionStart, textarea.selectionEnd]).not.toEqual([2, 2]);
  });
});
