import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import { CallHistory } from '@/components/call-history';
import { apiClient } from '@/lib/api/client';
import { listApiKeys } from '@/lib/apikeys/service';
import { renderWithProviders, testCompany, testProject } from './helpers';
import { createMockApi } from './mock-api';
import { recentCall } from './overview-fixtures';

vi.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams('from=2026-10-01&to=2026-10-07'),
  useRouter: () => ({ push: vi.fn() }),
}));
vi.mock('@/lib/tenancy/project-context', () => ({
  useProjectContext: () => ({
    scope: { companyId: testCompany.id, projectId: testProject.id },
    hrefFor: vi.fn(),
  }),
}));
vi.mock('@/lib/apikeys/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/apikeys/service')>()),
  listApiKeys: vi.fn(),
}));

it('shows only recorded reasoning efforts in the history and in call details', async () => {
  vi.mocked(listApiKeys).mockResolvedValue([]);
  const rows = [
    { model: 'test/max', reasoning_effort: 'max' },
    { model: 'test/default', reasoning_effort: 'default' },
    { model: 'test/none', reasoning_effort: 'none' },
    { model: 'test/old' },
    { model: 'test/invalid', reasoning_effort: { secret: 'private' } },
  ].map((row, i) => ({
    ...recentCall({ id: `ainv_${i}`, model: row.model }),
    ...row,
    cached_input_tokens: null,
    status: 'completed',
    duration_ms: null,
    error_code: null,
    api_key_label: null,
  }));
  const path = `/projects/${testProject.id}/calls`;
  const mock = createMockApi([
    {
      method: 'get',
      url: path,
      params: { view: 'filters' },
      status: 200,
      data: { data: { models: [], providers: [] } },
    },
    { method: 'get', url: path, status: 200, data: { data: rows, next_cursor: null } },
  ]);
  apiClient.defaults.adapter = mock.adapter;
  renderWithProviders(<CallHistory />);
  const table = await screen.findByRole('table', { name: 'Storico delle chiamate del progetto' });
  for (const effort of ['max', 'default', 'none']) {
    expect(within(table).getByText(`Reasoning effort: ${effort}`, { exact: true })).toBeVisible();
  }
  expect(within(table).queryByText(/private|Reasoning effort: \[/)).toBeNull();
  for (const model of ['test/old', 'test/invalid']) {
    const modelRow = within(table)
      .getByRole('button', { name: new RegExp(model) })
      .closest('tr');
    expect(modelRow).not.toBeNull();
    expect(within(modelRow!).queryByText(/Reasoning effort:/)).toBeNull();
  }
  await userEvent.click(within(table).getByRole('button', { name: /test\/max/ }));
  const dialog = screen.getByRole('dialog', { name: 'test/max' });
  expect(within(dialog).getByText('Reasoning effort', { exact: true })).toBeVisible();
  expect(within(dialog).getByText('max', { exact: true })).toBeVisible();
  await userEvent.click(within(dialog).getByRole('button', { name: /^Chiudi$/ }));
  await userEvent.click(within(table).getByRole('button', { name: /test\/old/ }));
  const oldDialog = screen.getByRole('dialog', { name: 'test/old' });
  expect(
    within(oldDialog).getByText('Reasoning effort', { exact: true }).nextElementSibling,
  ).toHaveTextContent('–');
});
