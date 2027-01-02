import { fireEvent, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ActivityEvents } from '@/components/activity/activity-events';
import { ActivityEventsTable } from '@/components/activity/activity-events-table';
import { getActivityEventTypes } from '@/lib/activity/events-catalog';
import { getActivityLogs } from '@/lib/activity/service';
import { listApiKeys } from '@/lib/apikeys/service';
import { listWorkspaces } from '@/lib/workspaces/service';
import type { ProjectLogEntry } from '@/lib/overview/schemas';
import { renderWithProviders, testCompany, testProject } from './helpers';
import { logEntry } from './overview-fixtures';

vi.mock('@/lib/activity/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/activity/service')>()),
  getActivityLogs: vi.fn(),
}));
vi.mock('@/lib/activity/events-catalog', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/activity/events-catalog')>()),
  getActivityEventTypes: vi.fn(),
}));
vi.mock('@/lib/workspaces/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/workspaces/service')>()),
  listWorkspaces: vi.fn(),
}));
vi.mock('@/lib/apikeys/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/apikeys/service')>()),
  listApiKeys: vi.fn(),
}));

const logsMock = vi.mocked(getActivityLogs);
const typesMock = vi.mocked(getActivityEventTypes);
const workspacesMock = vi.mocked(listWorkspaces);
const keysMock = vi.mocked(listApiKeys);
const entries = [
  logEntry({
    id: 'event-1',
    type: 'turn.completed',
    data: {
      model: 'model/first',
      status: 'completed',
      reasoning_effort: 'max',
      usage: { input_tokens: 10, output_tokens: 0 },
    },
  }),
  logEntry({
    id: 'event-2',
    type: 'tool.completed',
    data: { tool_name: 'lookup', duration_ms: 25 },
  }),
  logEntry({ id: 'event-3', type: 'agent.done', data: { requested_reasoning_effort: 'none' } }),
];
const reportProps = {
  scope: { companyId: testCompany.id, projectId: testProject.id },
  window: { from: '2026-10-01', to: '2026-10-07' },
  filters: { types: [], workspaceIds: [], apiKeyIds: [], chatId: '' },
  page: 1,
  onChange: vi.fn(),
  onRefresh: vi.fn(),
};

function eventRow(id = 'event-1') {
  return within(screen.getByRole('table', { name: 'Eventi del progetto' })).getByRole('row', {
    name: new RegExp(`${id}$`),
  });
}

function eventSheet() {
  return screen.getByRole('dialog', { name: 'Dettagli evento' });
}

async function openEntry(entry: ProjectLogEntry) {
  const result = renderWithProviders(<ActivityEventsTable entries={[entry]} />);
  await userEvent.click(
    within(screen.getByRole('table')).getByRole('row', { name: /^Apri dettagli/ }),
  );
  return result;
}

beforeEach(() => {
  vi.clearAllMocks();
  logsMock.mockResolvedValue({
    data: entries,
    meta: { current_page: 1, last_page: 2, per_page: 20, total: 21 },
  });
  typesMock.mockResolvedValue(['turn.completed', 'agent.done']);
  workspacesMock.mockResolvedValue([]);
  keysMock.mockResolvedValue([]);
});

afterEach(() => {
  vi.restoreAllMocks();
  expect(document.body.style.overflow).toBe('');
});

describe('event table and right-side sheet', () => {
  it('shows real metadata columns and opens row details without raw payloads or invented costs', async () => {
    renderWithProviders(<ActivityEventsTable entries={entries} />);
    const table = screen.getByRole('table', { name: 'Eventi del progetto' });
    for (const name of [
      'Data e ora UTC',
      'Evento',
      'Modello / ruolo',
      'Token input',
      'Token output',
      'Durata (ms)',
      'Chiave di origine',
    ]) {
      expect(within(table).getByRole('columnheader', { name })).toBeInTheDocument();
    }
    expect(within(eventRow()).getByText('10')).toBeInTheDocument();
    expect(within(eventRow()).getByText('0')).toBeInTheDocument();
    expect(within(eventRow()).getByText('Reasoning effort richiesto: max')).toBeVisible();
    expect(within(eventRow('event-3')).getByText('Reasoning effort richiesto: none')).toBeVisible();
    expect(within(eventRow('event-2')).queryByText(/Reasoning effort/)).toBeNull();
    expect(within(table).queryByText(/costo|spesa|fattur/i)).toBeNull();
    await userEvent.click(eventRow());
    const sheet = eventSheet();
    expect(sheet).toHaveAttribute('aria-modal', 'true');
    expect(sheet).toHaveAttribute('open');
    expect(sheet).toHaveAttribute('aria-describedby');
    expect(within(sheet).getByText('event-1')).toBeVisible();
    expect(within(sheet).getByText('model/first')).toBeVisible();
    expect(within(sheet).getByText('Reasoning effort richiesto', { exact: true })).toBeVisible();
    expect(within(sheet).getByText('max', { exact: true })).toBeVisible();
    expect(within(sheet).getByRole('region', { name: 'Panoramica' })).toBeInTheDocument();
    expect(
      within(sheet).getByRole('region', { name: 'Contesto e identificativi' }),
    ).toBeInTheDocument();
    expect(within(sheet).getByRole('button', { name: 'Chiudi dettagli evento' })).toHaveFocus();
    expect(document.body.style.overflow).toBe('hidden');
    await userEvent.click(within(sheet).getByRole('button', { name: 'Chiudi dettagli evento' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(eventRow()).toHaveFocus();
  });

  it('supports Enter and Space, repeated row selection, Escape and the native cancel event', async () => {
    renderWithProviders(<ActivityEventsTable entries={entries} />);
    const row = eventRow();
    row.focus();
    await userEvent.keyboard('{Enter}');
    expect(eventSheet()).toBeVisible();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(row).toHaveFocus();
    await userEvent.keyboard(' ');
    expect(eventSheet()).toBeVisible();
    fireEvent(eventSheet(), new Event('cancel', { bubbles: false, cancelable: true }));
    expect(screen.queryByRole('dialog')).toBeNull();
    await userEvent.click(row);
    expect(within(eventSheet()).getByText('event-1')).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Chiudi dettagli evento' }));
    row.focus();
    await userEvent.keyboard('{ArrowDown}');
    expect(screen.queryByRole('dialog')).toBeNull();
    await userEvent.click(eventRow('event-2'));
    expect(within(eventSheet()).getByText('event-2')).toBeVisible();
    await userEvent.keyboard('{Escape}');
    expect(eventRow('event-2')).toHaveFocus();
  });

  it('keeps Tab and Shift+Tab inside the sheet and traverses only the loaded page', async () => {
    renderWithProviders(<ActivityEventsTable entries={entries} />);
    await userEvent.click(eventRow());
    const close = screen.getByRole('button', { name: 'Chiudi dettagli evento' });
    const previous = screen.getByRole('button', { name: 'Evento precedente' });
    const next = screen.getByRole('button', { name: 'Evento successivo' });
    expect(previous).toBeDisabled();
    await userEvent.tab({ shift: true });
    expect(next).toHaveFocus();
    await userEvent.tab();
    expect(close).toHaveFocus();
    await userEvent.tab();
    expect(next).toHaveFocus();
    await userEvent.click(next);
    expect(within(eventSheet()).getByText('event-2')).toBeVisible();
    expect(previous).toBeEnabled();
    expect(screen.getByText('Evento 2 di 3 caricati')).toBeVisible();
    await userEvent.click(next);
    expect(within(eventSheet()).getByText('event-3')).toBeVisible();
    expect(next).toBeDisabled();
    await userEvent.click(previous);
    expect(within(eventSheet()).getByText('event-2')).toBeVisible();
    await userEvent.click(close);
    expect(eventRow()).toHaveFocus();
  });

  it('dismisses only clicks outside the sheet bounds and does not dismiss content clicks', async () => {
    renderWithProviders(<ActivityEventsTable entries={entries} />);
    await userEvent.click(eventRow());
    const sheet = eventSheet();
    vi.spyOn(sheet, 'getBoundingClientRect').mockReturnValue({
      left: 400,
      right: 1000,
      top: 0,
      bottom: 800,
      width: 600,
      height: 800,
      x: 400,
      y: 0,
      toJSON: () => ({}),
    });
    await userEvent.click(within(sheet).getByRole('heading', { name: 'Panoramica' }));
    expect(sheet).toBeInTheDocument();
    fireEvent.click(sheet, { clientX: 600, clientY: 100 });
    expect(sheet).toBeInTheDocument();
    fireEvent.click(sheet, { clientX: 100, clientY: 100 });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(eventRow()).toHaveFocus();
  });

  it('uses native modal APIs when available and closes on unmount without a stale focus target', async () => {
    const showModal = vi.fn(function (this: HTMLDialogElement) {
      this.open = true;
    });
    const close = vi.fn(function (this: HTMLDialogElement) {
      this.open = false;
    });
    Object.defineProperty(HTMLDialogElement.prototype, 'showModal', {
      configurable: true,
      value: showModal,
    });
    Object.defineProperty(HTMLDialogElement.prototype, 'close', {
      configurable: true,
      value: close,
    });
    const { unmount } = renderWithProviders(<ActivityEventsTable entries={entries} />);
    await userEvent.click(eventRow());
    expect(showModal).toHaveBeenCalledTimes(1);
    unmount();
    expect(close).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('dialog')).toBeNull();
    Reflect.deleteProperty(HTMLDialogElement.prototype, 'showModal');
    Reflect.deleteProperty(HTMLDialogElement.prototype, 'close');
  });

  it('unmounts details when refreshed results no longer contain the selected event', async () => {
    const { rerender } = renderWithProviders(<ActivityEventsTable entries={entries} />);
    await userEvent.click(eventRow());
    rerender(<ActivityEventsTable entries={entries.slice(1)} />);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.body.style.overflow).toBe('');
    rerender(<ActivityEventsTable entries={entries} />);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it.each(['page', 'period', 'filter', 'project', 'company'] as const)(
    'clears the open sheet and drafts on %s changes',
    async (change) => {
      const { rerender } = renderWithProviders(<ActivityEvents {...reportProps} />);
      await screen.findByRole('table');
      await userEvent.click(screen.getByLabelText('Tipo', { selector: 'button' }));
      const panel = screen.getByRole('dialog', { name: 'Tipo' });
      await userEvent.click(within(panel).getByRole('checkbox', { name: /Turno completato/ }));
      await userEvent.keyboard('{Escape}');
      await userEvent.click(eventRow());
      const nextProps = {
        ...reportProps,
        ...(change === 'page' ? { page: 2 } : {}),
        ...(change === 'period' ? { window: { from: '2026-10-02', to: '2026-10-07' } } : {}),
        ...(change === 'filter'
          ? { filters: { ...reportProps.filters, types: ['agent.done'] } }
          : {}),
        ...(change === 'project'
          ? { scope: { ...reportProps.scope, projectId: 'project-b' } }
          : {}),
        ...(change === 'company'
          ? { scope: { ...reportProps.scope, companyId: 'company-b' } }
          : {}),
      };
      rerender(<ActivityEvents {...nextProps} />);
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(screen.getByLabelText('Tipo', { selector: 'button' })).not.toHaveTextContent(
        'Turno completato',
      );
      await screen.findByRole('table');
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(logsMock).toHaveBeenCalledTimes(2);
      await userEvent.click(eventRow());
      expect(eventSheet()).toBeVisible();
      await userEvent.keyboard('{Escape}');
    },
  );

  it('keeps the sheet bound to the latest data for its selected event after refresh', async () => {
    const { rerender } = renderWithProviders(<ActivityEventsTable entries={entries} />);
    await userEvent.click(eventRow());
    rerender(
      <ActivityEventsTable
        entries={[
          logEntry({ id: 'event-1', type: 'turn.completed', data: { model: 'model/updated' } }),
        ]}
      />,
    );
    expect(within(eventSheet()).getByText('model/updated')).toBeVisible();
    expect(within(eventSheet()).queryByText('model/first')).toBeNull();
    await userEvent.keyboard('{Escape}');
  });
});

describe('event detail metadata allowlist', () => {
  it('only displays supported typed metadata, never raw prompt content or mixed event totals', async () => {
    await openEntry(
      logEntry({
        api_key_id: null,
        turn_id: null,
        data: {
          model: 'model/demo',
          status: 'completed',
          finish_reason: 'stop',
          tool_name: 'lookup',
          duration_ms: 50,
          usage: { input_tokens: 10, output_tokens: 0, tool_calls: 1 },
          prompt: 'DO NOT DISPLAY',
          content: 'HIDDEN CONTENT',
          output: 'PRIVATE TOOL OUTPUT',
          api_token: 'PRIVATE TOKEN',
          chat_usage: { input_tokens: 9999 },
          cost: '999.99',
        },
      }),
    );
    const sheet = eventSheet();
    for (const value of ['model/demo', 'stop', 'lookup', '50', '10', '0'])
      expect(within(sheet).getByText(value)).toBeVisible();
    expect(within(sheet).getByText('Chiamate strumenti')).toBeVisible();
    expect(screen.queryByText('DO NOT DISPLAY')).toBeNull();
    expect(screen.queryByText('HIDDEN CONTENT')).toBeNull();
    expect(screen.queryByText(/PRIVATE/)).toBeNull();
    expect(screen.queryByText('9999')).toBeNull();
    expect(screen.queryByText('999.99')).toBeNull();
    expect(within(sheet).queryByText('Chiave di origine')).toBeNull();
    expect(within(sheet).queryByText('ID turno')).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'Chiudi dettagli evento' }));
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('omits missing or invalid units and accepts only finite nonnegative integer measurements', async () => {
    const { rerender } = await openEntry(
      logEntry({
        id: 'invalid-units',
        data: {
          model: 2,
          status: '',
          finish_reason: ' ',
          tool_name: false,
          duration: 999,
          duration_ms: -1,
          usage: {
            duration_ms: 123,
            input_tokens: '12',
            output_tokens: -2,
            tool_calls: Number.NaN,
          },
        },
      }),
    );
    let sheet = eventSheet();
    expect(within(sheet).getByText('123')).toBeVisible();
    expect(within(sheet).queryByText('Token input')).toBeNull();
    expect(within(sheet).queryByText('Token output')).toBeNull();
    expect(within(sheet).queryByText('999')).toBeNull();
    expect(within(sheet).queryByText('Modello')).toBeNull();
    expect(within(sheet).queryByText('Fine generazione')).toBeNull();
    rerender(
      <ActivityEventsTable entries={[logEntry({ id: 'invalid-units', data: { usage: [] } })]} />,
    );
    sheet = eventSheet();
    expect(within(sheet).queryByText('Durata (ms)')).toBeNull();
    expect(within(sheet).queryByText('Token input')).toBeNull();
    await userEvent.keyboard('{Escape}');
  });

  it.each([
    null,
    5,
    'invalid',
    { input_tokens: Infinity, output_tokens: 1.5, tool_calls: Number.MAX_SAFE_INTEGER + 1 },
  ])('rejects malformed usage %j without inventing zeros', async (usage) => {
    await openEntry(logEntry({ data: { usage } }));
    const sheet = eventSheet();
    for (const label of ['Durata (ms)', 'Token input', 'Token output', 'Chiamate strumenti'])
      expect(within(sheet).queryByText(label)).toBeNull();
    await userEvent.keyboard('{Escape}');
  });

  it('uses only the explicitly recorded duration, preserves zero and handles invalid dates or missing role', async () => {
    await openEntry(
      logEntry({
        ts: 'not-a-date',
        agent: {},
        data: { duration_ms: 0, usage: { duration_ms: 100 } },
      }),
    );
    expect(within(eventSheet()).getByText('0')).toBeVisible();
    expect(within(eventSheet()).queryByText('100')).toBeNull();
    expect(within(eventSheet()).queryByText('Data e ora UTC')).toBeNull();
    expect(within(eventSheet()).queryByText('Ruolo')).toBeNull();
    await userEvent.keyboard('{Escape}');
  });
});
