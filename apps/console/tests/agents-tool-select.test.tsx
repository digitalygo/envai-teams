import { act, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { useState } from 'react';
import { MultiSelect } from '@/components/multi-select';
import {
  agentFormStateFromAgent,
  isAgentFormDirty,
  type AgentFormState,
} from '@/lib/agents/agent-form-state';
import {
  builtinToolNames,
  reconcileToolEntries,
  selectedToolNames,
  toolSelectOptions,
} from '@/lib/agents/tool-catalog';
import type { AgentToolEntry, ProjectTool } from '@/lib/agents/schemas';
import { renderWithProviders } from './helpers';
import { testAgentDuplicateTools, testAgentPrimary } from './agents-fixtures';

const projectTools: ProjectTool[] = [
  { id: 'tool_01', name: 'send_email', kind: 'client', description: null },
  { id: 'tool_02', name: 'internal_tool', kind: 'server', description: null },
];

function trigger() {
  return screen.getByLabelText('Strumenti integrati', { selector: 'button' });
}

function panel() {
  return screen.getByRole('dialog', { name: 'Strumenti integrati' });
}

function ToolsHarness({
  agent,
  onEntries,
}: {
  agent: typeof testAgentPrimary;
  onEntries?: (entries: AgentToolEntry[]) => void;
}) {
  const [initial] = useState<AgentFormState>(() => agentFormStateFromAgent(agent));
  const [state, setState] = useState<AgentFormState>(initial);
  return (
    <>
      <MultiSelect
        id="agent-tools"
        label="Strumenti integrati"
        emptySelectionLabel="Nessuno strumento abilitato."
        options={toolSelectOptions({ projectTools, storedEntries: initial.toolsEnabled })}
        selected={selectedToolNames(state.toolsEnabled)}
        onChange={(names) => {
          setState((current) => ({
            ...current,
            toolsEnabled: reconcileToolEntries(initial.toolsEnabled, names),
          }));
          onEntries?.(reconcileToolEntries(initial.toolsEnabled, names));
        }}
      />
      <p data-testid="dirty-state">{isAgentFormDirty(state, initial) ? 'dirty' : 'clean'}</p>
    </>
  );
}

describe('toolSelectOptions', () => {
  it('lists every builtin tool name from the runtime catalog', () => {
    const options = toolSelectOptions({ projectTools: [], storedEntries: [] });
    expect(options.map((option) => option.value)).toEqual([...builtinToolNames]);
    expect(options.map((option) => option.value)).toEqual(
      expect.arrayContaining([
        'read',
        'execute',
        'delete_file',
        'skill_read',
        'exa_search',
        'cron',
      ]),
    );
  });

  it('matches the independently expected builtin tool catalog exactly', () => {
    const expectedBuiltinTools = [
      'read',
      'list',
      'stat',
      'write',
      'delete_file',
      'execute',
      'skill_read',
      'exa_search',
      'exa_contents',
      'calculator',
      'convert_units',
      'cron',
      'generate_image',
      'register_artifact',
      'delegate_task',
      'set_chat_title',
    ];
    const options = toolSelectOptions({ projectTools: [], storedEntries: [] });
    expect(options).toEqual(expectedBuiltinTools.map((value) => ({ value, label: value })));
  });

  it('does not reoffer retired tools from stored preferences', () => {
    const storedEntries = [
      { name: 'wiki_read' },
      { name: 'wiki_ls' },
      { name: 'wiki_write' },
      { name: 'skill_list' },
      { name: 'skill_write' },
      { name: 'delete_artifact' },
      { name: 'read' },
    ];
    expect(
      toolSelectOptions({ projectTools: [], storedEntries }).map((option) => option.value),
    ).toEqual([...builtinToolNames]);
    expect(selectedToolNames(storedEntries)).toEqual(['read']);
    expect(reconcileToolEntries(storedEntries, ['wiki_read', 'read'])).toEqual([{ name: 'read' }]);
  });

  it('keeps stored unknown names and server project tools and drops client project tools', () => {
    const options = toolSelectOptions({
      projectTools,
      storedEntries: [{ name: 'wiki_search', source: 'kept' }],
    });
    const values = options.map((option) => option.value);
    expect(values).toContain('wiki_search');
    expect(values).toContain('internal_tool');
    expect(values).not.toContain('send_email');
    expect(new Set(values).size).toBe(values.length);
  });
});

describe('reconcileToolEntries', () => {
  const baseline: AgentToolEntry[] = [
    { name: 'read' },
    { name: 'wiki_search', source: 'kept' },
    { name: 'read', extra: 1 },
    { name: 'legacy_tool', source: 'legacy' },
  ];

  it('preserves every still selected original object, order and duplicate', () => {
    const reconciled = reconcileToolEntries(baseline, ['read', 'wiki_search', 'legacy_tool']);
    expect(reconciled).toEqual([
      { name: 'read' },
      { name: 'wiki_search', source: 'kept' },
      { name: 'read', extra: 1 },
      { name: 'legacy_tool', source: 'legacy' },
    ]);
  });

  it('appends newly selected names as plain entries', () => {
    const reconciled = reconcileToolEntries(baseline, ['read', 'cron']);
    expect(reconciled).toEqual([{ name: 'read' }, { name: 'read', extra: 1 }, { name: 'cron' }]);
  });

  it('restores the original metadata and order after deselect and reselect', () => {
    const deselected = reconcileToolEntries(baseline, ['wiki_search', 'legacy_tool']);
    expect(deselected).not.toEqual(baseline);
    const restored = reconcileToolEntries(baseline, ['wiki_search', 'legacy_tool', 'read']);
    expect(restored).toEqual(baseline);
  });

  it('removes every duplicate of a deselected name', () => {
    const reconciled = reconcileToolEntries(baseline, ['wiki_search', 'legacy_tool']);
    expect(reconciled).toEqual([
      { name: 'wiki_search', source: 'kept' },
      { name: 'legacy_tool', source: 'legacy' },
    ]);
  });
});

describe('builtin tools dropdown', () => {
  it('shows the stored selection and keeps the panel open while toggling', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ToolsHarness agent={testAgentPrimary} />);
    expect(trigger()).toHaveTextContent('2 selezionati');

    await user.click(trigger());
    expect(within(panel()).getByRole('checkbox', { name: 'read' })).toBeChecked();
    expect(within(panel()).getByRole('checkbox', { name: 'wiki_search' })).toBeChecked();
    expect(within(panel()).getByRole('checkbox', { name: 'cron' })).not.toBeChecked();
    expect(within(panel()).queryByRole('checkbox', { name: 'send_email' })).not.toBeInTheDocument();

    await user.click(within(panel()).getByRole('checkbox', { name: 'cron' }));
    expect(panel()).toBeVisible();
    expect(within(panel()).getByRole('checkbox', { name: 'cron' })).toBeChecked();
  });

  it('closes on Escape with focus back on the trigger and on an outside press', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ToolsHarness agent={testAgentPrimary} />);
    trigger().focus();
    await user.keyboard('{Enter}');
    expect(panel()).toBeVisible();

    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog', { name: 'Strumenti integrati' })).toBeNull();
    expect(trigger()).toHaveFocus();

    await user.keyboard('{Enter}');
    await act(async () => {
      document.body.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true }));
    });
    expect(screen.queryByRole('dialog', { name: 'Strumenti integrati' })).toBeNull();
    expect(trigger()).not.toHaveFocus();
  });

  it('round-trips duplicated entries with their metadata after deselect and reselect', async () => {
    const user = userEvent.setup();
    const onEntries = vi.fn();
    renderWithProviders(<ToolsHarness agent={testAgentDuplicateTools} onEntries={onEntries} />);

    await user.click(trigger());
    await user.click(within(panel()).getByRole('checkbox', { name: 'read' }));
    await user.click(within(panel()).getByRole('checkbox', { name: 'read' }));

    expect(screen.getByTestId('dirty-state')).toHaveTextContent('clean');
    expect(onEntries).toHaveBeenLastCalledWith(testAgentDuplicateTools.tools_enabled);
  });

  it('removes every duplicate of a deselected name and restores both on reselect', async () => {
    const user = userEvent.setup();
    const onEntries = vi.fn();
    renderWithProviders(<ToolsHarness agent={testAgentDuplicateTools} onEntries={onEntries} />);

    await user.click(trigger());
    await user.click(within(panel()).getByRole('checkbox', { name: 'read' }));
    expect(onEntries).toHaveBeenLastCalledWith([
      { name: 'wiki_search', source: 'kept' },
      { name: 'legacy_tool', source: 'legacy' },
    ]);
    expect(screen.getByTestId('dirty-state')).toHaveTextContent('dirty');

    await user.click(within(panel()).getByRole('checkbox', { name: 'read' }));
    expect(screen.getByTestId('dirty-state')).toHaveTextContent('clean');
  });

  it('keeps unknown saved names as removable options after deselecting them', async () => {
    const user = userEvent.setup();
    const onEntries = vi.fn();
    renderWithProviders(<ToolsHarness agent={testAgentDuplicateTools} onEntries={onEntries} />);

    await user.click(trigger());
    await user.click(within(panel()).getByRole('checkbox', { name: 'legacy_tool' }));
    expect(onEntries).toHaveBeenLastCalledWith([
      { name: 'read' },
      { name: 'wiki_search', source: 'kept' },
      { name: 'read', extra: 1 },
    ]);

    await user.click(within(panel()).getByRole('checkbox', { name: 'legacy_tool' }));
    expect(within(panel()).getByRole('checkbox', { name: 'legacy_tool' })).toBeChecked();
    expect(onEntries).toHaveBeenLastCalledWith(testAgentDuplicateTools.tools_enabled);
    expect(screen.getByTestId('dirty-state')).toHaveTextContent('clean');
  });

  it('toggles a tool exactly once from a whole-row click and keeps the panel open', async () => {
    const user = userEvent.setup();
    const onEntries = vi.fn();
    renderWithProviders(<ToolsHarness agent={testAgentPrimary} onEntries={onEntries} />);

    await user.click(trigger());
    const cronRow = within(panel())
      .getByRole('checkbox', { name: 'cron' })
      .closest('label') as HTMLElement;
    await user.click(cronRow);
    expect(onEntries).toHaveBeenCalledTimes(1);
    expect(onEntries).toHaveBeenLastCalledWith([
      { name: 'read' },
      { name: 'wiki_search', source: 'kept' },
      { name: 'cron' },
    ]);
    expect(within(panel()).getByRole('checkbox', { name: 'cron' })).toBeChecked();
    expect(trigger()).toHaveTextContent('3 selezionati');
    expect(panel()).toBeVisible();

    await user.click(cronRow);
    expect(onEntries).toHaveBeenCalledTimes(2);
    expect(onEntries).toHaveBeenLastCalledWith(testAgentPrimary.tools_enabled);
    expect(within(panel()).getByRole('checkbox', { name: 'cron' })).not.toBeChecked();
    expect(panel()).toBeVisible();
  });

  it('preserves raw tool entry payloads after whole-row clicks', async () => {
    const user = userEvent.setup();
    const onEntries = vi.fn();
    renderWithProviders(<ToolsHarness agent={testAgentDuplicateTools} onEntries={onEntries} />);

    await user.click(trigger());
    const readRow = within(panel())
      .getByRole('checkbox', { name: 'read' })
      .closest('label') as HTMLElement;
    await user.click(readRow);
    expect(onEntries).toHaveBeenCalledTimes(1);
    expect(onEntries).toHaveBeenLastCalledWith([
      { name: 'wiki_search', source: 'kept' },
      { name: 'legacy_tool', source: 'legacy' },
    ]);

    await user.click(readRow);
    expect(onEntries).toHaveBeenCalledTimes(2);
    expect(onEntries).toHaveBeenLastCalledWith(testAgentDuplicateTools.tools_enabled);
    expect(screen.getByTestId('dirty-state')).toHaveTextContent('clean');
    expect(panel()).toBeVisible();
  });
});
