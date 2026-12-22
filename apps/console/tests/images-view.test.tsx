import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ImagesView } from '@/components/images/images-view';
import { apiClient } from '@/lib/api/client';
import { ApiError } from '@/lib/api/errors';
import { emptyImageHistoryFilters } from '@/lib/images/filters';
import type {
  ImageGenerationStatusRecord,
  ImageHistoryPage,
  ImageHistoryRow,
} from '@/lib/images/schemas';
import {
  ArtifactFetchError,
  fetchArtifactBlob,
  getImageGenerationStatus,
  getImageHistoryRecord,
  imageHistoryDetailQueryKey,
  imagesListQueryKey,
  imageStatusDetailQueryKey,
  listImageGenerations,
  listImageModels,
} from '@/lib/images/service';
import {
  renderWithProviders,
  secondaryCompany,
  secondaryProject,
  testCompany,
  testProject,
} from './helpers';

const navigation = vi.hoisted(() => ({
  push: vi.fn(),
  params: new URLSearchParams(),
}));

const context = vi.hoisted(() => ({
  status: 'ready',
  scope: { companyId: 'cmp_1', projectId: 'prj_1' },
  project: { id: 'prj_1', name: 'Progetto Alpha' },
  hrefFor: vi.fn((path: string, extra?: Record<string, string>) => {
    const search = new URLSearchParams({
      company: 'cmp_1',
      project: 'prj_1',
      ...(extra ?? {}),
    });
    return `${path}?${search.toString()}`;
  }),
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: navigation.push }),
  useSearchParams: () => navigation.params,
}));

vi.mock('@/lib/tenancy/project-context', () => ({
  useProjectContext: () => context,
}));

vi.mock('@/lib/images/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/images/service')>()),
  listImageGenerations: vi.fn(),
  getImageHistoryRecord: vi.fn(),
  getImageGenerationStatus: vi.fn(),
  listImageModels: vi.fn(),
  fetchArtifactBlob: vi.fn(),
}));

const listMock = vi.mocked(listImageGenerations);
const historyMock = vi.mocked(getImageHistoryRecord);
const statusMock = vi.mocked(getImageGenerationStatus);
const modelsMock = vi.mocked(listImageModels);
const blobMock = vi.mocked(fetchArtifactBlob);

const liveExpiry = new Date(Date.now() + 60 * 60 * 1000).toISOString();
const pastExpiry = new Date(Date.now() - 60 * 60 * 1000).toISOString();

const liveRow: ImageHistoryRow = {
  id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
  project_id: 'prj_1',
  model: 'google/nano-banana-2',
  provider: 'replicate',
  status: 'succeeded',
  created_at: '2026-11-23T10:00:00+00:00',
  submitted_at: '2026-11-23T10:00:02+00:00',
  completed_at: '2026-11-23T10:00:10+00:00',
  expires_at: liveExpiry,
  queue_ms: 2000,
  run_ms: 8000,
  total_ms: 10000,
  cost: { amount: '0.067000', currency: 'EUR' },
};

const expiredInProgressRow: ImageHistoryRow = {
  id: 'igr_01j5abcdefghjkmnpqrstvwxya',
  project_id: 'prj_1',
  model: 'flux/flux-2-max',
  provider: null,
  status: 'processing',
  created_at: '2026-11-23T08:00:00+00:00',
  submitted_at: '2026-11-23T08:00:01+00:00',
  completed_at: null,
  expires_at: pastExpiry,
  queue_ms: 1000,
  run_ms: null,
  total_ms: null,
  cost: { amount: '0.050000', currency: 'USD' },
};

const liveStatusRecord: ImageGenerationStatusRecord = {
  id: liveRow.id,
  status: 'succeeded',
  provider: 'replicate',
  initial_provider: 'replicate',
  routed: false,
  model: liveRow.model,
  created_at: liveRow.created_at,
  submitted_at: liveRow.submitted_at,
  completed_at: liveRow.completed_at,
  expires_at: liveExpiry,
  result: {
    prompt: 'Mountain sunrise',
    images: [
      {
        mime_type: 'image/png',
        source_url: 'https://cdn.example.com/hidden.png',
      },
    ],
  },
  files: [
    {
      artifact_id: 'art_01j5abcdefghjkmnpqrstvwxyz',
      mime_type: 'image/png',
      size: 2048,
      download_url: '/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1',
    },
  ],
};

describe('ImagesView', () => {
  const originalCreateObjectURL = URL.createObjectURL;
  const originalRevokeObjectURL = URL.revokeObjectURL;

  beforeEach(() => {
    vi.clearAllMocks();
    listMock.mockReset();
    historyMock.mockReset();
    statusMock.mockReset();
    modelsMock.mockReset();
    blobMock.mockReset();
    navigation.params = new URLSearchParams();
    context.scope = { companyId: testCompany.id, projectId: testProject.id };
    context.project = { id: testProject.id, name: testProject.name };
    URL.createObjectURL = vi.fn(() => 'blob:mock-artifact-1');
    URL.revokeObjectURL = vi.fn();
    modelsMock.mockResolvedValue([
      {
        model: 'google/nano-banana-2',
        providers: ['replicate'],
        price_classes: [],
        model_settings: [],
      },
    ]);
    listMock.mockResolvedValue({
      data: [liveRow, expiredInProgressRow],
      meta: { next_cursor: 'cur_next' },
    });
    historyMock.mockResolvedValue(liveRow);
    statusMock.mockResolvedValue(liveStatusRecord);
    blobMock.mockResolvedValue({
      blob: new Blob(['img'], { type: 'image/png' }),
      mimeType: 'image/png',
    });
  });

  afterEach(() => {
    URL.createObjectURL = originalCreateObjectURL;
    URL.revokeObjectURL = originalRevokeObjectURL;
    vi.useRealTimers();
  });

  it('renders rows, displays expired_without_result separately, hides expired cost, and opens preview/JSON', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ImagesView />);

    await screen.findByText(liveRow.id);
    expect(screen.getByText('Riuscita')).toBeInTheDocument();
    expect(screen.getByText('Scaduta senza esito')).toBeInTheDocument();
    expect(screen.getAllByText('Non registrata').length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText('0.07 EUR')).toBeInTheDocument();
    expect(screen.queryByText('0.05 EUR')).not.toBeInTheDocument();
    expect(screen.queryByText('0.067000 USD')).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));

    await screen.findByAltText(`Immagine generata 1 per ${liveRow.id}`);
    expect(blobMock).toHaveBeenCalledWith(
      '/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1',
      expect.any(AbortSignal),
    );

    await user.click(screen.getByRole('tab', { name: 'JSON' }));
    const pre = document.querySelector('pre');
    expect(pre?.textContent).toContain('Mountain sunrise');
    expect(pre?.textContent).not.toContain('download_url');
    expect(pre?.textContent).not.toContain('source_url');

    await user.click(screen.getByRole('button', { name: 'Chiudi dettaglio' }));
    await waitFor(() => {
      expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:mock-artifact-1');
    });
  });

  it('maintains selection and rinses blobs, JSON, and cost when media expires while panel is open', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const shortExpiry = new Date(Date.now() + 500).toISOString();
    const expiringRow: ImageHistoryRow = { ...liveRow, expires_at: shortExpiry };
    listMock.mockResolvedValue({
      data: [expiringRow],
      meta: { next_cursor: null },
    });
    historyMock.mockResolvedValue(expiringRow);
    statusMock.mockResolvedValue({ ...liveStatusRecord, expires_at: shortExpiry });

    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderWithProviders(<ImagesView />);

    await screen.findByText(expiringRow.id);
    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${expiringRow.id}` }));
    await screen.findByAltText(`Immagine generata 1 per ${expiringRow.id}`);

    await act(async () => {
      vi.advanceTimersByTime(600);
    });

    await screen.findByText('Immagine non più disponibile');
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:mock-artifact-1');
    const summaryTab = screen.getByRole('tab', { name: 'JSON di riepilogo' });
    await user.click(summaryTab);
    const pre = document.querySelector('pre');
    expect(pre?.textContent).not.toContain('Mountain sunrise');
    expect(pre?.textContent).not.toContain('0.067000');
  });

  it('shows unavailable preview without claiming deletion on 404 before expiry', async () => {
    const user = userEvent.setup();
    statusMock.mockRejectedValue(new ApiError('notFound', 404));
    renderWithProviders(<ImagesView />);

    await screen.findByText(liveRow.id);
    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    await screen.findByText('Anteprima non disponibile');
  });

  it('never renders cost on first paint when the list page arrives after media expiry', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: false });
    vi.setSystemTime(new Date('2026-11-23T10:00:00.000Z'));
    const lateRow: ImageHistoryRow = {
      ...liveRow,
      expires_at: '2026-11-23T10:00:00.500Z',
    };
    let resolveList: ((value: ImageHistoryPage) => void) | null = null;
    listMock.mockImplementationOnce(
      () =>
        new Promise<ImageHistoryPage>((resolve) => {
          resolveList = resolve;
        }),
    );

    const { queryClient } = renderWithProviders(<ImagesView />);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(resolveList).not.toBeNull();

    vi.setSystemTime(new Date('2026-11-23T10:00:01.000Z'));
    await act(async () => {
      resolveList?.({ data: [lateRow], meta: { next_cursor: null } });
    });

    const listKey = imagesListQueryKey(
      { companyId: testCompany.id, projectId: testProject.id },
      emptyImageHistoryFilters(),
      null,
    );
    expect(queryClient.getQueryData<ImageHistoryPage>(listKey)?.data[0]?.cost).toBeNull();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(screen.getByText(lateRow.id)).toBeInTheDocument();
    expect(screen.queryByText('0.07 EUR')).not.toBeInTheDocument();
  });

  it('applies status filter and pagination', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ImagesView />);

    await screen.findByText(liveRow.id);
    await user.selectOptions(screen.getByLabelText('Stato'), 'failed');
    expect(navigation.push).toHaveBeenCalledWith(expect.stringContaining('status=failed'));

    await user.click(screen.getByRole('button', { name: 'Successiva' }));
    await waitFor(() => {
      expect(listMock).toHaveBeenCalledWith(
        expect.objectContaining({ projectId: testProject.id }),
        expect.anything(),
        'cur_next',
        expect.any(AbortSignal),
      );
    });
  });

  it('shows invalid URL filter error state', async () => {
    navigation.params = new URLSearchParams({
      after: '2026-11-10',
      before: '2026-11-01',
    });
    renderWithProviders(<ImagesView />);
    expect(await screen.findByText("I filtri nell'URL non sono validi")).toBeInTheDocument();
  });

  it('supports datepickers, reset filters, refresh, previous/next in detail dialog, and artifact error retry', async () => {
    const user = userEvent.setup();
    blobMock.mockRejectedValueOnce(new ArtifactFetchError('network', 500)).mockResolvedValueOnce({
      blob: new Blob(['img'], { type: 'image/png' }),
      mimeType: 'image/png',
    });

    renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);

    await user.type(screen.getByLabelText('Creato dopo'), '2026-11-01');
    expect(navigation.push).toHaveBeenCalledWith(expect.stringContaining('after=2026-11-01'));

    await user.click(screen.getByRole('button', { name: 'Aggiorna' }));
    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    await screen.findByText("Impossibile caricare l'anteprima immagine.");
    await user.click(screen.getByRole('button', { name: 'Riprova anteprima' }));
    await screen.findByAltText(`Immagine generata 1 per ${liveRow.id}`);

    const nextBtn = within(screen.getByRole('dialog')).getByRole('button', {
      name: 'Successiva',
    });
    await user.click(nextBtn);
    await screen.findByText('Scaduta senza esito');

    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Precedente' }),
    );
    await screen.findByAltText(`Immagine generata 1 per ${liveRow.id}`);

    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('renders error and empty states for list query', async () => {
    listMock.mockRejectedValueOnce(new ApiError('server', 500));
    renderWithProviders(<ImagesView />);
    expect(await screen.findByRole('alert')).toBeInTheDocument();

    listMock.mockResolvedValueOnce({ data: [], meta: { next_cursor: null } });
    await userEvent.setup().click(screen.getByRole('button', { name: 'Riprova' }));
    expect(await screen.findByText('Nessuna generazione trovata')).toBeInTheDocument();
  });

  it('schedules nearest in-page expiry, updates table status/cost at exact expiry without click, and sanitizes cached list without spurious reads', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: false });
    vi.setSystemTime(new Date('2026-11-23T10:00:00.000Z'));

    const exactExpiry = '2026-11-23T10:00:00.500Z';
    const expiringProcessingRow: ImageHistoryRow = {
      ...expiredInProgressRow,
      id: 'igr_expiring_in_page',
      status: 'processing',
      expires_at: exactExpiry,
      cost: { amount: '0.050000', currency: 'EUR' },
    };

    listMock.mockResolvedValue({
      data: [expiringProcessingRow],
      meta: { next_cursor: null },
    });

    const { queryClient } = renderWithProviders(<ImagesView />);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(screen.getByText(expiringProcessingRow.id)).toBeInTheDocument();
    expect(screen.getByText('In elaborazione')).toBeInTheDocument();
    expect(screen.getByText('0.05 EUR')).toBeInTheDocument();
    expect(listMock).toHaveBeenCalledTimes(1);

    await act(async () => {
      vi.advanceTimersByTime(500);
    });

    expect(screen.getByText('Scaduta senza esito')).toBeInTheDocument();
    expect(screen.queryByText('0.05 EUR')).not.toBeInTheDocument();
    expect(listMock).toHaveBeenCalledTimes(1);
    expect(statusMock).not.toHaveBeenCalled();

    const listKey = imagesListQueryKey(
      { companyId: testCompany.id, projectId: testProject.id },
      emptyImageHistoryFilters(),
      null,
    );
    const cachedPage = queryClient.getQueryData<ImageHistoryPage>(listKey);
    expect(cachedPage?.data[0]?.cost).toBeNull();
  });

  it('sanitizes cached summary detail cost on expiry and updates on focus/visibility', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: false });
    vi.setSystemTime(new Date('2026-11-23T10:00:00.000Z'));

    const exactExpiry = '2026-11-23T10:00:01.000Z';
    const expiringRow: ImageHistoryRow = {
      ...liveRow,
      expires_at: exactExpiry,
    };

    listMock.mockResolvedValue({
      data: [expiringRow],
      meta: { next_cursor: null },
    });
    historyMock.mockResolvedValue(expiringRow);
    statusMock.mockResolvedValue({ ...liveStatusRecord, expires_at: exactExpiry });

    const { queryClient } = renderWithProviders(<ImagesView />);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    queryClient.setQueryData(imageHistoryDetailQueryKey(scope, expiringRow.id), expiringRow);
    queryClient.setQueryData(imageStatusDetailQueryKey(scope, expiringRow.id), {
      ...liveStatusRecord,
      expires_at: exactExpiry,
    });

    vi.setSystemTime(new Date('2026-11-23T10:00:01.000Z'));
    await act(async () => {
      window.dispatchEvent(new Event('focus'));
    });

    expect(screen.queryByText('0.07 EUR')).not.toBeInTheDocument();
    const cachedDetail = queryClient.getQueryData<ImageHistoryRow>(
      imageHistoryDetailQueryKey(scope, expiringRow.id),
    );
    expect(cachedDetail?.cost).toBeNull();
    expect(
      queryClient.getQueryData(imageStatusDetailQueryKey(scope, expiringRow.id)),
    ).toBeUndefined();
  });

  it.each([
    ['unauthenticated', 401],
    ['forbidden', 403],
    ['notFound', 404],
  ] as const)(
    'hides inappropriate cached summary when historical detail fails with %s (%i)',
    async (kind, status) => {
      const user = userEvent.setup();
      historyMock.mockRejectedValue(new ApiError(kind, status));

      const { queryClient } = renderWithProviders(<ImagesView />);
      await screen.findByText(liveRow.id);

      const scope = { companyId: testCompany.id, projectId: testProject.id };
      queryClient.setQueryData(imageHistoryDetailQueryKey(scope, liveRow.id), liveRow);

      await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));

      const dialog = await screen.findByRole('dialog');
      await within(dialog).findByRole('alert');
      expect(within(dialog).queryByText('0.07 EUR')).not.toBeInTheDocument();
      expect(within(dialog).queryByText('Riepilogo')).not.toBeInTheDocument();
      expect(within(dialog).queryByText('google/nano-banana-2')).not.toBeInTheDocument();
      expect(statusMock).not.toHaveBeenCalled();
    },
  );

  it('shows unavailable preview, preserves valid historical metadata, and uses summary tab title on status-only 404', async () => {
    const user = userEvent.setup();
    statusMock.mockRejectedValue(new ApiError('notFound', 404));
    renderWithProviders(<ImagesView />);

    await screen.findByText(liveRow.id);
    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));

    const dialog = await screen.findByRole('dialog');
    await within(dialog).findByText('Anteprima non disponibile');
    expect(within(dialog).getByText('Riepilogo')).toBeInTheDocument();
    expect(within(dialog).queryByText('0.07 EUR')).not.toBeInTheDocument();
    expect(within(dialog).getAllByText('google/nano-banana-2').length).toBeGreaterThanOrEqual(1);

    const summaryTab = within(dialog).getByRole('tab', { name: 'JSON di riepilogo' });
    await user.click(summaryTab);
    expect(
      within(dialog).getByText(
        'Rappresentazione di sola lettura dei metadati persistenti (senza contenuti, link o costi).',
      ),
    ).toBeInTheDocument();
    const pre = dialog.querySelector('pre');
    expect(pre?.textContent).toContain(liveRow.id);
    expect(pre?.textContent).not.toContain('0.067000');
  });

  it.each([
    ['unauthenticated', 401],
    ['forbidden', 403],
    ['notFound', 404],
  ] as const)(
    'clears prior live output and preview blobs on status refresh %s (%i) while keeping authorized historical metadata and ignoring late replies',
    async (kind, status) => {
      const user = userEvent.setup();
      let resolveLateReply: ((value: ImageGenerationStatusRecord) => void) | null = null;
      statusMock
        .mockResolvedValueOnce(liveStatusRecord)
        .mockImplementationOnce(
          () =>
            new Promise<ImageGenerationStatusRecord>((resolve) => {
              resolveLateReply = resolve;
            }),
        )
        .mockRejectedValueOnce(new ApiError(kind, status));

      const { queryClient } = renderWithProviders(<ImagesView />);
      await screen.findByText(liveRow.id);
      await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));

      const dialog = await screen.findByRole('dialog');
      await within(dialog).findByAltText(`Immagine generata 1 per ${liveRow.id}`);

      await user.click(within(dialog).getByRole('tab', { name: 'JSON' }));
      expect(dialog.querySelector('pre')?.textContent).toContain('Mountain sunrise');

      const scope = { companyId: testCompany.id, projectId: testProject.id };
      await act(async () => {
        void queryClient.invalidateQueries({
          queryKey: imageStatusDetailQueryKey(scope, liveRow.id),
        });
      });

      await waitFor(() => {
        expect(resolveLateReply).not.toBeNull();
      });

      await act(async () => {
        void queryClient.invalidateQueries({
          queryKey: imageStatusDetailQueryKey(scope, liveRow.id),
        });
      });

      await within(dialog).findByRole('tab', { name: 'JSON di riepilogo' });
      expect(dialog.querySelector('pre')?.textContent).not.toContain('Mountain sunrise');
      expect(dialog.querySelector('pre')?.textContent).toContain(liveRow.id);
      expect(within(dialog).getByText('Riepilogo')).toBeInTheDocument();

      await within(dialog).findByText('JSON di riepilogo');
      await user.click(within(dialog).getByRole('tab', { name: 'Anteprima' }));
      expect(
        within(dialog).queryByAltText(`Immagine generata 1 per ${liveRow.id}`),
      ).not.toBeInTheDocument();
      expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:mock-artifact-1');

      await act(async () => {
        resolveLateReply?.(liveStatusRecord);
      });

      expect(
        within(dialog).queryByAltText(`Immagine generata 1 per ${liveRow.id}`),
      ).not.toBeInTheDocument();
      await user.click(within(dialog).getByRole('tab', { name: 'JSON di riepilogo' }));
      expect(dialog.querySelector('pre')?.textContent).not.toContain('Mountain sunrise');
    },
  );

  it('clears prior output and hides summary when historical detail refresh fails with 403', async () => {
    const user = userEvent.setup();
    historyMock
      .mockResolvedValueOnce(liveRow)
      .mockRejectedValueOnce(new ApiError('forbidden', 403));

    const { queryClient } = renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);
    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));

    const dialog = await screen.findByRole('dialog');
    await within(dialog).findByAltText(`Immagine generata 1 per ${liveRow.id}`);

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    await act(async () => {
      void queryClient.invalidateQueries({
        queryKey: imageHistoryDetailQueryKey(scope, liveRow.id),
      });
    });

    await within(dialog).findByRole('alert');
    expect(within(dialog).queryByText('Riepilogo')).not.toBeInTheDocument();
    expect(within(dialog).queryByText('0.07 EUR')).not.toBeInTheDocument();
    expect(
      within(dialog).queryByAltText(`Immagine generata 1 per ${liveRow.id}`),
    ).not.toBeInTheDocument();
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:mock-artifact-1');
    expect(queryClient.getQueryData(imageHistoryDetailQueryKey(scope, liveRow.id))).toBeUndefined();
    expect(queryClient.getQueryData(imageStatusDetailQueryKey(scope, liveRow.id))).toBeUndefined();
  });

  it.each([
    ['unauthenticated', 401],
    ['forbidden', 403],
    ['notFound', 404],
  ] as const)(
    'unmounts selected detail panel, clears detail caches, revokes blobs, and blocks stale list success on list %s (%i)',
    async (kind, status) => {
      const user = userEvent.setup();
      let resolveStaleList: ((value: ImageHistoryPage) => void) | null = null;
      listMock
        .mockResolvedValueOnce({
          data: [liveRow],
          meta: { next_cursor: null },
        })
        .mockImplementationOnce(
          () =>
            new Promise<ImageHistoryPage>((resolve) => {
              resolveStaleList = resolve;
            }),
        )
        .mockRejectedValueOnce(new ApiError(kind, status))
        .mockResolvedValueOnce({
          data: [liveRow],
          meta: { next_cursor: null },
        });

      const { queryClient } = renderWithProviders(<ImagesView />);
      await screen.findByText(liveRow.id);
      await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));

      const dialog = await screen.findByRole('dialog');
      await within(dialog).findByAltText(`Immagine generata 1 per ${liveRow.id}`);

      const scope = { companyId: testCompany.id, projectId: testProject.id };
      const listKey = imagesListQueryKey(scope, emptyImageHistoryFilters(), null);

      await act(async () => {
        void queryClient.invalidateQueries({ queryKey: listKey, exact: true });
      });

      await waitFor(() => {
        expect(resolveStaleList).not.toBeNull();
      });

      await act(async () => {
        void queryClient.invalidateQueries({ queryKey: listKey, exact: true });
      });

      await waitFor(() => {
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
      });
      expect(await screen.findByRole('alert')).toBeInTheDocument();
      expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:mock-artifact-1');
      expect(
        queryClient.getQueryData(imageHistoryDetailQueryKey(scope, liveRow.id)),
      ).toBeUndefined();
      expect(
        queryClient.getQueryData(imageStatusDetailQueryKey(scope, liveRow.id)),
      ).toBeUndefined();

      await act(async () => {
        resolveStaleList?.({ data: [liveRow], meta: { next_cursor: null } });
      });

      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
      expect(screen.getByRole('alert')).toBeInTheDocument();

      await user.click(screen.getByRole('button', { name: 'Riprova' }));
      await screen.findByText(liveRow.id);
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    },
  );

  it('suppresses stale activeRow cost after fresh status 404, scrubs cached cost, and restores only on subsequent trusted history response', async () => {
    const user = userEvent.setup();
    statusMock
      .mockResolvedValueOnce(liveStatusRecord)
      .mockRejectedValueOnce(new ApiError('notFound', 404));
    historyMock.mockResolvedValueOnce(liveRow).mockResolvedValueOnce(liveRow);

    const { queryClient } = renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);
    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));

    const dialog = await screen.findByRole('dialog');
    await within(dialog).findByAltText(`Immagine generata 1 per ${liveRow.id}`);
    expect(within(dialog).getAllByText('0.07 EUR').length).toBe(2);

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    const statusKey = imageStatusDetailQueryKey(scope, liveRow.id);
    const historyKey = imageHistoryDetailQueryKey(scope, liveRow.id);
    const listKey = imagesListQueryKey(scope, emptyImageHistoryFilters(), null);

    await act(async () => {
      void queryClient.invalidateQueries({ queryKey: statusKey, exact: true });
    });

    await within(dialog).findByText('Anteprima non disponibile');
    expect(within(dialog).queryByText('0.07 EUR')).not.toBeInTheDocument();
    expect(queryClient.getQueryData<ImageHistoryRow>(historyKey)?.cost).toBeNull();
    expect(queryClient.getQueryData<ImageHistoryPage>(listKey)?.data[0]?.cost).toBeNull();

    await act(async () => {
      void queryClient.invalidateQueries({ queryKey: historyKey, exact: true });
    });

    await waitFor(() => {
      expect(within(dialog).getAllByText('0.07 EUR').length).toBe(2);
    });
  });

  it('scopes definitive list denial across filters and cursors, clears all scoped caches without touching unrelated projects, and hides warm cache until fresh list succeeds', async () => {
    const user = userEvent.setup();
    let resolvePendingRetry: ((value: ImageHistoryPage) => void) | null = null;
    listMock
      .mockResolvedValueOnce({
        data: [liveRow],
        meta: { next_cursor: 'cur_page_2' },
      })
      .mockRejectedValueOnce(new ApiError('forbidden', 403))
      .mockImplementationOnce(
        () =>
          new Promise<ImageHistoryPage>((resolve) => {
            resolvePendingRetry = resolve;
          }),
      );

    const { queryClient, rerender } = renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    const otherScope = { companyId: secondaryCompany.id, projectId: secondaryProject.id };
    const filteredListKey = imagesListQueryKey(
      scope,
      { ...emptyImageHistoryFilters(), status: 'failed' },
      null,
    );
    const secondPageKey = imagesListQueryKey(scope, emptyImageHistoryFilters(), 'cur_page_2');
    const otherHistoryKey = imageHistoryDetailQueryKey(scope, expiredInProgressRow.id);
    const otherStatusKey = imageStatusDetailQueryKey(scope, expiredInProgressRow.id);
    const unrelatedListKey = imagesListQueryKey(otherScope, emptyImageHistoryFilters(), null);

    queryClient.setQueryData(filteredListKey, {
      data: [expiredInProgressRow],
      meta: { next_cursor: null },
    });
    queryClient.setQueryData(secondPageKey, {
      data: [expiredInProgressRow],
      meta: { next_cursor: null },
    });
    queryClient.setQueryData(otherHistoryKey, expiredInProgressRow);
    queryClient.setQueryData(otherStatusKey, { ...liveStatusRecord, id: expiredInProgressRow.id });
    queryClient.setQueryData(unrelatedListKey, {
      data: [liveRow],
      meta: { next_cursor: null },
    });

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    await within(await screen.findByRole('dialog')).findByAltText(
      `Immagine generata 1 per ${liveRow.id}`,
    );

    const listCallsBeforeDenial = listMock.mock.calls.length;
    await act(async () => {
      void queryClient.invalidateQueries({
        queryKey: imagesListQueryKey(scope, emptyImageHistoryFilters(), null),
        exact: true,
      });
    });

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.queryByText(liveRow.id)).not.toBeInTheDocument();
    expect(queryClient.getQueryData(filteredListKey)).toBeUndefined();
    expect(queryClient.getQueryData(secondPageKey)).toBeUndefined();
    expect(queryClient.getQueryData(otherHistoryKey)).toBeUndefined();
    expect(queryClient.getQueryData(otherStatusKey)).toBeUndefined();
    expect(queryClient.getQueryData<ImageHistoryPage>(unrelatedListKey)?.data[0]?.id).toBe(
      liveRow.id,
    );

    navigation.params = new URLSearchParams({ status: 'failed' });
    rerender(<ImagesView />);
    expect(screen.getByRole('alert')).toBeInTheDocument();
    expect(screen.queryByText(expiredInProgressRow.id)).not.toBeInTheDocument();
    expect(listMock).toHaveBeenCalledTimes(listCallsBeforeDenial + 1);

    await user.click(screen.getByRole('button', { name: 'Riprova' }));
    await waitFor(() => {
      expect(resolvePendingRetry).not.toBeNull();
    });
    expect(screen.queryByText(expiredInProgressRow.id)).not.toBeInTheDocument();
    expect(screen.queryByText(liveRow.id)).not.toBeInTheDocument();

    await act(async () => {
      resolvePendingRetry?.({
        data: [expiredInProgressRow],
        meta: { next_cursor: null },
      });
    });
    await screen.findByText(expiredInProgressRow.id);
  });

  it('prevents filter or pagination from restoring suppressed cost after status denial while keeping unrelated project unaffected and allowing fresh recovery', async () => {
    const user = userEvent.setup();
    statusMock.mockRejectedValueOnce(new ApiError('notFound', 404));
    listMock
      .mockResolvedValueOnce({
        data: [liveRow],
        meta: { next_cursor: 'cur_2' },
      })
      .mockResolvedValueOnce({
        data: [{ ...liveRow, cost: null }],
        meta: { next_cursor: null },
      })
      .mockResolvedValueOnce({
        data: [liveRow],
        meta: { next_cursor: null },
      });

    const { queryClient, rerender } = renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);
    expect(screen.getByText('0.07 EUR')).toBeInTheDocument();

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    const page2Key = imagesListQueryKey(scope, emptyImageHistoryFilters(), 'cur_2');
    queryClient.setQueryData(page2Key, {
      data: [liveRow],
      meta: { next_cursor: null },
    });

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const dialog = await screen.findByRole('dialog');
    await within(dialog).findByText('Anteprima non disponibile');
    expect(within(dialog).queryByText('0.07 EUR')).not.toBeInTheDocument();

    await user.click(within(dialog).getByRole('button', { name: 'Chiudi dettaglio' }));
    expect(screen.queryByText('0.07 EUR')).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Successiva' }));
    await screen.findByText(liveRow.id);
    expect(screen.queryByText('0.07 EUR')).not.toBeInTheDocument();

    context.scope = { companyId: secondaryCompany.id, projectId: secondaryProject.id };
    context.project = { id: secondaryProject.id, name: secondaryProject.name };
    rerender(<ImagesView />);
    await waitFor(() => {
      expect(screen.getByText('0.07 EUR')).toBeInTheDocument();
    });

    context.scope = { companyId: testCompany.id, projectId: testProject.id };
    context.project = { id: testProject.id, name: testProject.name };
    rerender(<ImagesView />);
    await waitFor(() => {
      expect(screen.queryByText('0.07 EUR')).not.toBeInTheDocument();
    });

    listMock.mockResolvedValueOnce({
      data: [liveRow],
      meta: { next_cursor: null },
    });
    await user.click(screen.getByRole('button', { name: 'Aggiorna' }));
    await waitFor(() => {
      expect(screen.getByText('0.07 EUR')).toBeInTheDocument();
    });
  });

  it('prevents a delayed list response begun before status denial from restoring cost and allows trusted fresh recovery', async () => {
    const user = userEvent.setup();
    let resolveDelayedList: ((value: ImageHistoryPage) => void) | null = null;
    statusMock.mockRejectedValueOnce(new ApiError('forbidden', 403));
    listMock
      .mockResolvedValueOnce({
        data: [liveRow],
        meta: { next_cursor: null },
      })
      .mockImplementationOnce(
        () =>
          new Promise<ImageHistoryPage>((resolve) => {
            resolveDelayedList = resolve;
          }),
      )
      .mockResolvedValueOnce({
        data: [liveRow],
        meta: { next_cursor: null },
      });

    const { queryClient } = renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);
    expect(screen.getByText('0.07 EUR')).toBeInTheDocument();

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    const listKey = imagesListQueryKey(scope, emptyImageHistoryFilters(), null);

    await act(async () => {
      void queryClient.invalidateQueries({ queryKey: listKey, exact: true });
    });
    await waitFor(() => {
      expect(resolveDelayedList).not.toBeNull();
    });

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const dialog = await screen.findByRole('dialog');
    await within(dialog).findByRole('alert');
    expect(within(dialog).queryByText('0.07 EUR')).not.toBeInTheDocument();
    expect(screen.queryByText('0.07 EUR')).not.toBeInTheDocument();

    await act(async () => {
      resolveDelayedList?.({
        data: [liveRow],
        meta: { next_cursor: null },
      });
    });

    expect(screen.queryByText('0.07 EUR')).not.toBeInTheDocument();
    expect(queryClient.getQueryData<ImageHistoryPage>(listKey)?.data[0]?.cost).toBeNull();

    await user.click(within(dialog).getByRole('button', { name: 'Chiudi dettaglio' }));
    await user.click(screen.getByRole('button', { name: 'Aggiorna' }));
    await waitFor(() => {
      expect(screen.getByText('0.07 EUR')).toBeInTheDocument();
    });
  });

  it('treats fresh null cost from filter B as authoritative redaction across filter A warm cache and delayed priced requests', async () => {
    let resolveDelayedFilterA: ((value: ImageHistoryPage) => void) | null = null;
    let resolveFilterARefetch: ((value: ImageHistoryPage) => void) | null = null;
    listMock
      .mockResolvedValueOnce({
        data: [liveRow],
        meta: { next_cursor: null },
      })
      .mockImplementationOnce(
        () =>
          new Promise<ImageHistoryPage>((resolve) => {
            resolveDelayedFilterA = resolve;
          }),
      )
      .mockResolvedValueOnce({
        data: [{ ...liveRow, cost: null }],
        meta: { next_cursor: null },
      })
      .mockImplementationOnce(
        () =>
          new Promise<ImageHistoryPage>((resolve) => {
            resolveFilterARefetch = resolve;
          }),
      );

    const { queryClient, rerender } = renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);
    expect(screen.getByText('0.07 EUR')).toBeInTheDocument();

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    const otherScope = { companyId: secondaryCompany.id, projectId: secondaryProject.id };
    const filterAKey = imagesListQueryKey(scope, emptyImageHistoryFilters(), null);
    const historyKey = imageHistoryDetailQueryKey(scope, liveRow.id);
    const unrelatedListKey = imagesListQueryKey(otherScope, emptyImageHistoryFilters(), null);

    queryClient.setQueryData(historyKey, liveRow);
    queryClient.setQueryData(unrelatedListKey, {
      data: [liveRow],
      meta: { next_cursor: null },
    });

    await act(async () => {
      void queryClient.invalidateQueries({ queryKey: filterAKey, exact: true });
    });
    await waitFor(() => {
      expect(resolveDelayedFilterA).not.toBeNull();
    });

    navigation.params = new URLSearchParams({ status: 'succeeded' });
    rerender(<ImagesView />);
    await waitFor(() => {
      expect(queryClient.getQueryData<ImageHistoryPage>(filterAKey)?.data[0]?.cost).toBeNull();
    });
    expect(queryClient.getQueryData<ImageHistoryRow>(historyKey)?.cost).toBeNull();
    expect(queryClient.getQueryData<ImageHistoryPage>(unrelatedListKey)?.data[0]?.cost).toEqual(
      liveRow.cost,
    );

    await act(async () => {
      resolveDelayedFilterA?.({
        data: [liveRow],
        meta: { next_cursor: null },
      });
    });

    expect(queryClient.getQueryData<ImageHistoryPage>(filterAKey)?.data[0]?.cost).toBeNull();

    navigation.params = new URLSearchParams();
    rerender(<ImagesView />);
    await waitFor(() => {
      expect(resolveFilterARefetch).not.toBeNull();
    });
    expect(screen.getByText(liveRow.id)).toBeInTheDocument();
    expect(screen.queryByText('0.07 EUR')).not.toBeInTheDocument();
  });

  it('treats fresh null cost from history as authoritative redaction, recovers on newer priced request, and ignores earlier null response after recovery', async () => {
    const user = userEvent.setup();
    let resolveDelayedNullFilterB: ((value: ImageHistoryPage) => void) | null = null;
    listMock
      .mockResolvedValueOnce({
        data: [liveRow],
        meta: { next_cursor: null },
      })
      .mockImplementationOnce(
        () =>
          new Promise<ImageHistoryPage>((resolve) => {
            resolveDelayedNullFilterB = resolve;
          }),
      )
      .mockResolvedValueOnce({
        data: [liveRow],
        meta: { next_cursor: null },
      });
    historyMock.mockResolvedValueOnce({ ...liveRow, cost: null });

    const { queryClient, rerender } = renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);
    expect(screen.getByText('0.07 EUR')).toBeInTheDocument();

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    const filterAKey = imagesListQueryKey(scope, emptyImageHistoryFilters(), null);

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const dialog = await screen.findByRole('dialog');
    await waitFor(() => {
      expect(within(dialog).queryByText('0.07 EUR')).not.toBeInTheDocument();
    });
    expect(queryClient.getQueryData<ImageHistoryPage>(filterAKey)?.data[0]?.cost).toBeNull();

    await user.click(within(dialog).getByRole('button', { name: 'Chiudi dettaglio' }));
    expect(screen.queryByText('0.07 EUR')).not.toBeInTheDocument();

    navigation.params = new URLSearchParams({ status: 'succeeded' });
    rerender(<ImagesView />);
    await waitFor(() => {
      expect(resolveDelayedNullFilterB).not.toBeNull();
    });

    navigation.params = new URLSearchParams();
    rerender(<ImagesView />);
    await waitFor(() => {
      expect(screen.getByText('0.07 EUR')).toBeInTheDocument();
    });

    await act(async () => {
      resolveDelayedNullFilterB?.({
        data: [{ ...liveRow, cost: null }],
        meta: { next_cursor: null },
      });
    });

    expect(screen.getByText('0.07 EUR')).toBeInTheDocument();
    expect(queryClient.getQueryData<ImageHistoryPage>(filterAKey)?.data[0]?.cost).toEqual(
      liveRow.cost,
    );
  });

  it('never renders list placeholder or warm history cache before fresh history authorization on every drawer open', async () => {
    const user = userEvent.setup();
    let resolveFirstHistory: ((value: ImageHistoryRow) => void) | null = null;
    let resolveSecondHistory: ((value: ImageHistoryRow) => void) | null = null;

    historyMock
      .mockImplementationOnce(
        () =>
          new Promise<ImageHistoryRow>((resolve) => {
            resolveFirstHistory = resolve;
          }),
      )
      .mockImplementationOnce(
        () =>
          new Promise<ImageHistoryRow>((resolve) => {
            resolveSecondHistory = resolve;
          }),
      );

    const { queryClient } = renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const firstDialog = await screen.findByRole('dialog');

    expect(
      within(firstDialog).getByText('Caricamento dettaglio generazione in corso…'),
    ).toBeInTheDocument();
    expect(within(firstDialog).queryByText('Riepilogo')).not.toBeInTheDocument();
    expect(within(firstDialog).queryByText('0.07 EUR')).not.toBeInTheDocument();
    expect(within(firstDialog).queryByText(liveRow.model)).not.toBeInTheDocument();

    await act(async () => {
      resolveFirstHistory?.(liveRow);
    });

    await within(firstDialog).findByText('Riepilogo');
    expect(within(firstDialog).getAllByText('0.07 EUR').length).toBe(2);

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    expect(queryClient.getQueryData(imageHistoryDetailQueryKey(scope, liveRow.id))).toEqual(
      liveRow,
    );

    await user.click(within(firstDialog).getByRole('button', { name: 'Chiudi dettaglio' }));

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const secondDialog = await screen.findByRole('dialog');

    expect(
      within(secondDialog).getByText('Caricamento dettaglio generazione in corso…'),
    ).toBeInTheDocument();
    expect(within(secondDialog).queryByText('Riepilogo')).not.toBeInTheDocument();
    expect(within(secondDialog).queryByText('0.07 EUR')).not.toBeInTheDocument();

    await act(async () => {
      resolveSecondHistory?.({ ...liveRow, cost: null });
    });

    await within(secondDialog).findByText('Riepilogo');
    expect(within(secondDialog).queryByText('0.07 EUR')).not.toBeInTheDocument();
  });

  it('excludes live price, cost_usd, and billing fields from JSON tab even on delayed status after fresh cost:null history', async () => {
    const user = userEvent.setup();
    let resolveDelayedStatus: ((value: ImageGenerationStatusRecord) => void) | null = null;
    const pricedStatus: ImageGenerationStatusRecord = {
      ...liveStatusRecord,
      result: {
        prompt: 'Mountain sunrise',
        billing: { total: '0.067000', currency: 'USD' },
      },
      price: { amount: '0.067000', currency: 'USD', source: 'calculated' },
      cost_usd: 0.067,
    };

    listMock
      .mockResolvedValueOnce({ data: [liveRow], meta: { next_cursor: null } })
      .mockResolvedValueOnce({
        data: [{ ...liveRow, cost: null }],
        meta: { next_cursor: null },
      });
    historyMock.mockResolvedValueOnce(liveRow).mockResolvedValueOnce({ ...liveRow, cost: null });
    statusMock.mockResolvedValueOnce(pricedStatus).mockImplementationOnce(
      () =>
        new Promise<ImageGenerationStatusRecord>((resolve) => {
          resolveDelayedStatus = resolve;
        }),
    );

    renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const firstDialog = await screen.findByRole('dialog');
    await within(firstDialog).findByAltText(`Immagine generata 1 per ${liveRow.id}`);

    await user.click(within(firstDialog).getByRole('tab', { name: 'JSON' }));
    const firstPre = firstDialog.querySelector('pre')?.textContent ?? '';
    expect(firstPre).toContain('Mountain sunrise');
    expect(firstPre).not.toContain('"price"');
    expect(firstPre).not.toContain('"cost_usd"');
    expect(firstPre).not.toContain('"billing"');

    await user.click(within(firstDialog).getByRole('button', { name: 'Chiudi dettaglio' }));

    await user.click(screen.getByRole('button', { name: 'Aggiorna' }));
    await waitFor(() => {
      expect(screen.queryByText('0.07 EUR')).not.toBeInTheDocument();
    });

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const secondDialog = await screen.findByRole('dialog');
    await within(secondDialog).findByText('Riepilogo');
    expect(within(secondDialog).queryByText('0.07 EUR')).not.toBeInTheDocument();

    await user.click(within(secondDialog).getByRole('tab', { name: /JSON/ }));
    expect(secondDialog.querySelector('pre')?.textContent ?? '').not.toContain('"price"');
    expect(secondDialog.querySelector('pre')?.textContent ?? '').not.toContain('"cost_usd"');

    await act(async () => {
      resolveDelayedStatus?.(pricedStatus);
    });

    await waitFor(() => {
      expect(secondDialog.querySelector('pre')?.textContent).toContain('Mountain sunrise');
    });
    const delayedPre = secondDialog.querySelector('pre')?.textContent ?? '';
    expect(delayedPre).not.toContain('"price"');
    expect(delayedPre).not.toContain('"cost_usd"');
    expect(delayedPre).not.toContain('"billing"');
    expect(within(secondDialog).queryByText('0.07 EUR')).not.toBeInTheDocument();
  });

  it('clears scoped warm caches on history 403, blocks stale list redisplay until fresh list authorization, and leaves unrelated project unaffected', async () => {
    const user = userEvent.setup();
    const otherScope = { companyId: secondaryCompany.id, projectId: secondaryProject.id };
    const otherRow: ImageHistoryRow = {
      ...liveRow,
      id: 'igr_01j5unrelatedprojectrow000',
      project_id: secondaryProject.id,
    };

    let resolvePreDenialList: ((value: ImageHistoryPage) => void) | null = null;

    listMock
      .mockResolvedValueOnce({ data: [liveRow], meta: { next_cursor: null } })
      .mockImplementationOnce(
        () =>
          new Promise<ImageHistoryPage>((resolve) => {
            resolvePreDenialList = resolve;
          }),
      )
      .mockResolvedValueOnce({ data: [otherRow], meta: { next_cursor: null } })
      .mockResolvedValueOnce({ data: [liveRow], meta: { next_cursor: null } });

    historyMock
      .mockResolvedValueOnce(liveRow)
      .mockRejectedValueOnce(new ApiError('forbidden', 403))
      .mockResolvedValueOnce(liveRow);

    const { queryClient, rerender } = renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const firstDialog = await screen.findByRole('dialog');
    await within(firstDialog).findByAltText(`Immagine generata 1 per ${liveRow.id}`);
    await user.click(within(firstDialog).getByRole('button', { name: 'Chiudi dettaglio' }));

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    const listKey = imagesListQueryKey(scope, emptyImageHistoryFilters(), null);

    await act(async () => {
      void queryClient.invalidateQueries({ queryKey: listKey, exact: true });
    });
    await waitFor(() => {
      expect(resolvePreDenialList).not.toBeNull();
    });

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const deniedDialog = await screen.findByRole('dialog');
    await within(deniedDialog).findByRole('alert');
    expect(within(deniedDialog).queryByText('Riepilogo')).not.toBeInTheDocument();
    expect(queryClient.getQueryData(listKey)).toBeUndefined();
    expect(queryClient.getQueryData(imageHistoryDetailQueryKey(scope, liveRow.id))).toBeUndefined();
    expect(queryClient.getQueryData(imageStatusDetailQueryKey(scope, liveRow.id))).toBeUndefined();

    await user.click(within(deniedDialog).getByRole('button', { name: 'Chiudi dettaglio' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(screen.queryByText(liveRow.id)).not.toBeInTheDocument();
    expect(await screen.findByRole('alert')).toBeInTheDocument();

    await act(async () => {
      resolvePreDenialList?.({ data: [liveRow], meta: { next_cursor: null } });
    });
    expect(screen.queryByText(liveRow.id)).not.toBeInTheDocument();

    context.scope = otherScope;
    context.project = { id: secondaryProject.id, name: 'Progetto Beta' };
    rerender(<ImagesView />);
    await screen.findByText(otherRow.id);
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();

    context.scope = scope;
    context.project = { id: testProject.id, name: 'Progetto Alpha' };
    rerender(<ImagesView />);
    await screen.findByText(liveRow.id);

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const recoveredDialog = await screen.findByRole('dialog');
    await within(recoveredDialog).findByText('Riepilogo');
  });

  it('suppresses missing 404 row across warm cache and pre-denial list replies, then allows recovery on fresh post-denial list authorization', async () => {
    const user = userEvent.setup();
    const secondRow: ImageHistoryRow = {
      ...liveRow,
      id: 'igr_01j5secondrowexistingprj00',
    };
    let resolvePreDenialList: ((value: ImageHistoryPage) => void) | null = null;

    listMock
      .mockResolvedValueOnce({ data: [liveRow, secondRow], meta: { next_cursor: null } })
      .mockImplementationOnce(
        () =>
          new Promise<ImageHistoryPage>((resolve) => {
            resolvePreDenialList = resolve;
          }),
      )
      .mockResolvedValueOnce({ data: [secondRow], meta: { next_cursor: null } })
      .mockResolvedValueOnce({ data: [liveRow, secondRow], meta: { next_cursor: null } });

    historyMock
      .mockResolvedValueOnce(liveRow)
      .mockRejectedValueOnce(new ApiError('notFound', 404))
      .mockResolvedValueOnce(liveRow);

    const { queryClient } = renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);
    await screen.findByText(secondRow.id);

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const firstDialog = await screen.findByRole('dialog');
    await within(firstDialog).findByText('Riepilogo');
    await user.click(within(firstDialog).getByRole('button', { name: 'Chiudi dettaglio' }));

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    const listKey = imagesListQueryKey(scope, emptyImageHistoryFilters(), null);
    await act(async () => {
      void queryClient.invalidateQueries({ queryKey: listKey, exact: true });
    });
    await waitFor(() => {
      expect(resolvePreDenialList).not.toBeNull();
    });

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const deniedDialog = await screen.findByRole('dialog');
    await within(deniedDialog).findByRole('alert');
    expect(queryClient.getQueryData(imageHistoryDetailQueryKey(scope, liveRow.id))).toBeUndefined();
    expect(queryClient.getQueryData(imageStatusDetailQueryKey(scope, liveRow.id))).toBeUndefined();

    await user.click(within(deniedDialog).getByRole('button', { name: 'Chiudi dettaglio' }));
    expect(screen.queryByText(liveRow.id)).not.toBeInTheDocument();
    expect(screen.getByText(secondRow.id)).toBeInTheDocument();

    await act(async () => {
      resolvePreDenialList?.({ data: [liveRow, secondRow], meta: { next_cursor: null } });
    });
    expect(screen.queryByText(liveRow.id)).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Aggiorna' }));
    await screen.findByText(liveRow.id);
    expect(screen.getByText(secondRow.id)).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const recoveredDialog = await screen.findByRole('dialog');
    await within(recoveredDialog).findByText('Riepilogo');
  });

  it('keeps warm history and status cache hidden after manual cache update while history network is pending, until history network confirms', async () => {
    const user = userEvent.setup();
    let resolveHistory: ((value: ImageHistoryRow) => void) | null = null;
    historyMock.mockImplementationOnce(
      () =>
        new Promise<ImageHistoryRow>((resolve) => {
          resolveHistory = resolve;
        }),
    );

    const { queryClient } = renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    queryClient.setQueryData(imageHistoryDetailQueryKey(scope, liveRow.id), liveRow);
    queryClient.setQueryData(imageStatusDetailQueryKey(scope, liveRow.id), liveStatusRecord);

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const dialog = await screen.findByRole('dialog');

    expect(
      within(dialog).getByText('Caricamento dettaglio generazione in corso…'),
    ).toBeInTheDocument();
    expect(within(dialog).queryByText('Riepilogo')).not.toBeInTheDocument();
    expect(within(dialog).queryByText('Riuscita')).not.toBeInTheDocument();
    expect(within(dialog).queryByText('0.07 EUR')).not.toBeInTheDocument();
    expect(within(dialog).queryByText(liveRow.model)).not.toBeInTheDocument();
    expect(
      within(dialog).queryByAltText(`Immagine generata 1 per ${liveRow.id}`),
    ).not.toBeInTheDocument();
    expect(statusMock).not.toHaveBeenCalled();

    await act(async () => {
      queryClient.setQueryData(imageHistoryDetailQueryKey(scope, liveRow.id), liveRow);
      queryClient.setQueryData(imageStatusDetailQueryKey(scope, liveRow.id), liveStatusRecord);
    });

    expect(
      within(dialog).getByText('Caricamento dettaglio generazione in corso…'),
    ).toBeInTheDocument();
    expect(within(dialog).queryByText('Riepilogo')).not.toBeInTheDocument();
    expect(within(dialog).queryByText('Riuscita')).not.toBeInTheDocument();
    expect(within(dialog).queryByText('0.07 EUR')).not.toBeInTheDocument();
    expect(within(dialog).queryByText(liveRow.model)).not.toBeInTheDocument();
    expect(
      within(dialog).queryByAltText(`Immagine generata 1 per ${liveRow.id}`),
    ).not.toBeInTheDocument();
    expect(statusMock).not.toHaveBeenCalled();

    await act(async () => {
      resolveHistory?.(liveRow);
    });

    await within(dialog).findByText('Riepilogo');
    expect(within(dialog).getByText('Riuscita')).toBeInTheDocument();
    expect(within(dialog).getAllByText('0.07 EUR').length).toBe(2);
    await within(dialog).findByAltText(`Immagine generata 1 per ${liveRow.id}`);
    expect(statusMock).toHaveBeenCalled();
  });

  it('does not let a late history reply from a closed drawer authorize a reopened drawer before its own history network confirms', async () => {
    const user = userEvent.setup();
    let resolveFirstHistory: ((value: ImageHistoryRow) => void) | null = null;
    let resolveSecondHistory: ((value: ImageHistoryRow) => void) | null = null;
    historyMock
      .mockImplementationOnce(
        () =>
          new Promise<ImageHistoryRow>((resolve) => {
            resolveFirstHistory = resolve;
          }),
      )
      .mockImplementationOnce(
        () =>
          new Promise<ImageHistoryRow>((resolve) => {
            resolveSecondHistory = resolve;
          }),
      );

    const { queryClient } = renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const firstDialog = await screen.findByRole('dialog');
    expect(
      within(firstDialog).getByText('Caricamento dettaglio generazione in corso…'),
    ).toBeInTheDocument();
    expect(within(firstDialog).queryByText('Riepilogo')).not.toBeInTheDocument();

    await user.click(within(firstDialog).getByRole('button', { name: 'Chiudi dettaglio' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();

    await act(async () => {
      resolveFirstHistory?.(liveRow);
    });

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const secondDialog = await screen.findByRole('dialog');
    expect(
      within(secondDialog).getByText('Caricamento dettaglio generazione in corso…'),
    ).toBeInTheDocument();
    expect(within(secondDialog).queryByText('Riepilogo')).not.toBeInTheDocument();
    expect(within(secondDialog).queryByText('0.07 EUR')).not.toBeInTheDocument();
    expect(statusMock).not.toHaveBeenCalled();

    await act(async () => {
      queryClient.setQueryData(imageHistoryDetailQueryKey(scope, liveRow.id), liveRow);
    });
    expect(within(secondDialog).queryByText('Riepilogo')).not.toBeInTheDocument();
    expect(statusMock).not.toHaveBeenCalled();

    await act(async () => {
      resolveSecondHistory?.(liveRow);
    });

    await within(secondDialog).findByText('Riepilogo');
    await within(secondDialog).findByAltText(`Immagine generata 1 per ${liveRow.id}`);
  });

  it('keeps drawer hidden after definitive history denial even after manual cache update', async () => {
    const user = userEvent.setup();
    historyMock.mockRejectedValueOnce(new ApiError('forbidden', 403));

    const { queryClient } = renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    queryClient.setQueryData(imageHistoryDetailQueryKey(scope, liveRow.id), liveRow);
    queryClient.setQueryData(imageStatusDetailQueryKey(scope, liveRow.id), liveStatusRecord);

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const dialog = await screen.findByRole('dialog');
    await within(dialog).findByRole('alert');
    expect(within(dialog).queryByText('Riepilogo')).not.toBeInTheDocument();
    expect(statusMock).not.toHaveBeenCalled();

    await act(async () => {
      queryClient.setQueryData(imageHistoryDetailQueryKey(scope, liveRow.id), liveRow);
      queryClient.setQueryData(imageStatusDetailQueryKey(scope, liveRow.id), liveStatusRecord);
    });

    expect(within(dialog).getByRole('alert')).toBeInTheDocument();
    expect(within(dialog).queryByText('Riepilogo')).not.toBeInTheDocument();
    expect(within(dialog).queryByText('Riuscita')).not.toBeInTheDocument();
    expect(within(dialog).queryByText('0.07 EUR')).not.toBeInTheDocument();
    expect(
      within(dialog).queryByAltText(`Immagine generata 1 per ${liveRow.id}`),
    ).not.toBeInTheDocument();
    expect(statusMock).not.toHaveBeenCalled();
  });

  it('keeps warm status cache hidden after fresh history confirms while delayed strict status is pending on the same mount', async () => {
    const user = userEvent.setup();
    let resolveHistory: ((value: ImageHistoryRow) => void) | null = null;
    let resolveStatus: ((value: ImageGenerationStatusRecord) => void) | null = null;
    historyMock.mockImplementationOnce(
      () =>
        new Promise<ImageHistoryRow>((resolve) => {
          resolveHistory = resolve;
        }),
    );
    statusMock.mockImplementationOnce(
      () =>
        new Promise<ImageGenerationStatusRecord>((resolve) => {
          resolveStatus = resolve;
        }),
    );

    const { queryClient } = renderWithProviders(<ImagesView />);
    await screen.findByText(liveRow.id);

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    queryClient.setQueryData(imageHistoryDetailQueryKey(scope, liveRow.id), liveRow);
    queryClient.setQueryData(imageStatusDetailQueryKey(scope, liveRow.id), liveStatusRecord);

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${liveRow.id}` }));
    const dialog = await screen.findByRole('dialog');
    expect(
      within(dialog).getByText('Caricamento dettaglio generazione in corso…'),
    ).toBeInTheDocument();
    expect(
      within(dialog).queryByAltText(`Immagine generata 1 per ${liveRow.id}`),
    ).not.toBeInTheDocument();
    expect(statusMock).not.toHaveBeenCalled();

    await act(async () => {
      resolveHistory?.(liveRow);
    });

    await within(dialog).findByText('Riepilogo');
    await waitFor(() => {
      expect(statusMock).toHaveBeenCalled();
    });
    expect(
      within(dialog).queryByAltText(`Immagine generata 1 per ${liveRow.id}`),
    ).not.toBeInTheDocument();
    expect(within(dialog).queryByText('Riuscita')).toBeInTheDocument();

    await act(async () => {
      queryClient.setQueryData(imageStatusDetailQueryKey(scope, liveRow.id), {
        ...liveStatusRecord,
        result: { prompt: 'Cache injected prompt' },
      });
    });

    expect(
      within(dialog).queryByAltText(`Immagine generata 1 per ${liveRow.id}`),
    ).not.toBeInTheDocument();
    await user.click(within(dialog).getByRole('tab', { name: /JSON/ }));
    const pendingPre = dialog.querySelector('pre')?.textContent ?? '';
    expect(pendingPre).toContain(liveRow.id);
    expect(pendingPre).not.toContain('Mountain sunrise');
    expect(pendingPre).not.toContain('Cache injected prompt');

    await act(async () => {
      resolveStatus?.(liveStatusRecord);
    });

    await waitFor(() => {
      expect(dialog.querySelector('pre')?.textContent ?? '').toContain('Mountain sunrise');
    });
    expect(dialog.querySelector('pre')?.textContent ?? '').not.toContain('Cache injected prompt');
    await user.click(within(dialog).getByRole('tab', { name: 'Anteprima' }));
    await within(dialog).findByAltText(`Immagine generata 1 per ${liveRow.id}`);
  });

  it('shows expired summary without live fields or cost when history replies after media expiry', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const shortExpiry = new Date(Date.now() + 500).toISOString();
    const expiringRow: ImageHistoryRow = { ...liveRow, expires_at: shortExpiry };
    let resolveHistory: ((value: ImageHistoryRow) => void) | null = null;

    listMock.mockResolvedValue({
      data: [expiringRow],
      meta: { next_cursor: null },
    });
    historyMock.mockImplementationOnce(
      () =>
        new Promise<ImageHistoryRow>((resolve) => {
          resolveHistory = resolve;
        }),
    );
    statusMock.mockResolvedValue({ ...liveStatusRecord, expires_at: shortExpiry });

    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const { queryClient } = renderWithProviders(<ImagesView />);
    await screen.findByText(expiringRow.id);

    const scope = { companyId: testCompany.id, projectId: testProject.id };
    queryClient.setQueryData(imageHistoryDetailQueryKey(scope, expiringRow.id), expiringRow);
    queryClient.setQueryData(imageStatusDetailQueryKey(scope, expiringRow.id), {
      ...liveStatusRecord,
      expires_at: shortExpiry,
    });

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${expiringRow.id}` }));
    const dialog = await screen.findByRole('dialog');
    expect(
      within(dialog).getByText('Caricamento dettaglio generazione in corso…'),
    ).toBeInTheDocument();
    expect(
      within(dialog).queryByAltText(`Immagine generata 1 per ${expiringRow.id}`),
    ).not.toBeInTheDocument();

    await act(async () => {
      vi.advanceTimersByTime(600);
    });

    await act(async () => {
      resolveHistory?.(expiringRow);
    });

    await within(dialog).findByText('Riepilogo');
    await within(dialog).findByText('Immagine non più disponibile');
    expect(
      within(dialog).queryByAltText(`Immagine generata 1 per ${expiringRow.id}`),
    ).not.toBeInTheDocument();
    expect(within(dialog).queryByText('0.07 EUR')).not.toBeInTheDocument();
    expect(statusMock).not.toHaveBeenCalled();

    await user.click(within(dialog).getByRole('tab', { name: 'JSON di riepilogo' }));
    const pre = dialog.querySelector('pre')?.textContent ?? '';
    expect(pre).toContain(expiringRow.id);
    expect(pre).not.toContain('Mountain sunrise');
    expect(pre).not.toContain('0.067000');
  });

  it('renders keyboard-accessible model links in table and detail chip without opening drawer or propagating filters', async () => {
    const user = userEvent.setup();
    navigation.params = new URLSearchParams(
      'company=cmp_1&project=prj_1&status=succeeded&after=2026-11-01&model=other%2Ffilter',
    );
    listMock.mockResolvedValue({
      data: [liveRow],
      meta: { next_cursor: null },
    });
    historyMock.mockResolvedValue(liveRow);
    statusMock.mockResolvedValue(liveStatusRecord);

    renderWithProviders(<ImagesView />);

    const table = await screen.findByRole('table');
    const modelLink = within(table).getByRole('link', {
      name: /google\/nano-banana-2/,
    });
    expect(modelLink).toHaveAttribute(
      'href',
      '/images/generate?company=cmp_1&project=prj_1&model=google%2Fnano-banana-2',
    );
    expect(modelLink.getAttribute('href')).not.toContain('status=');
    expect(modelLink.getAttribute('href')).not.toContain('after=');
    expect(modelLink.getAttribute('href')).not.toContain(liveRow.id);

    await user.click(modelLink);
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();

    const openDetailsBtn = within(table).getByRole('button', {
      name: `Apri dettagli di ${liveRow.id}`,
    });
    await user.click(openDetailsBtn);
    const dialog = await screen.findByRole('dialog');
    await within(dialog).findByText('Riepilogo');

    const detailModelLinks = within(dialog).getAllByRole('link', {
      name: /google\/nano-banana-2/,
    });
    expect(detailModelLinks).toHaveLength(1);
    expect(detailModelLinks[0]).toHaveAttribute(
      'href',
      '/images/generate?company=cmp_1&project=prj_1&model=google%2Fnano-banana-2',
    );
    expect(detailModelLinks[0]?.getAttribute('href')).not.toContain(liveRow.id);
  });

  it('respects navigation guard on model links when leaving is cancelled', async () => {
    const { registerNavigationGuard } = await import('@/lib/tenancy/navigation-guard');
    const confirmLeave = vi.fn(() => false);
    const unregister = registerNavigationGuard({ pending: true, confirmLeave });

    listMock.mockResolvedValue({
      data: [liveRow],
      meta: { next_cursor: null },
    });

    const user = userEvent.setup();
    renderWithProviders(<ImagesView />);

    const table = await screen.findByRole('table');
    const modelLink = within(table).getByRole('link', {
      name: /google\/nano-banana-2/,
    });

    let prevented = false;
    const onDocClick = (event: MouseEvent) => {
      prevented = event.defaultPrevented;
    };
    document.addEventListener('click', onDocClick);
    await user.click(modelLink);
    document.removeEventListener('click', onDocClick);
    expect(confirmLeave).toHaveBeenCalledTimes(1);
    expect(prevented).toBe(true);
    unregister();
  });

  it('shows only observed EUR costs across the table and both drawer surfaces', async () => {
    const user = userEvent.setup();
    const eurSubCentRow: ImageHistoryRow = {
      ...liveRow,
      id: 'igr_01j5eursubcent00000000000',
      cost: { amount: '0.000125', currency: 'EUR' },
    };
    const usdRow: ImageHistoryRow = {
      ...liveRow,
      id: 'igr_01j5usd00000000000000000',
      cost: { amount: '0.084000', currency: 'USD' },
    };
    const gbpRow: ImageHistoryRow = {
      ...liveRow,
      id: 'igr_01j5gbpunsupported00000000',
      cost: { amount: '0.050000', currency: 'GBP' },
    };
    const rows = [liveRow, eurSubCentRow, usdRow, gbpRow];

    listMock.mockResolvedValue({
      data: rows,
      meta: { next_cursor: null },
    });
    historyMock.mockImplementation(
      async (_scope, id) => rows.find((row) => row.id === id) ?? liveRow,
    );

    renderWithProviders(<ImagesView />);

    const table = await screen.findByRole('table');
    expect(within(table).getByRole('columnheader', { name: 'Costo rilevato' })).toBeInTheDocument();
    expect(within(table).getByText('0.07 EUR')).toBeInTheDocument();
    expect(within(table).getByText('< 0.01 EUR')).toBeInTheDocument();
    expect(within(table).queryByText(/0\.084|0\.08 EUR|0\.050|0\.05 EUR/)).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: `Apri dettagli di ${eurSubCentRow.id}` }));
    const eurDialog = await screen.findByRole('dialog');
    await within(eurDialog).findByText('Riepilogo');
    expect(within(eurDialog).getAllByText('Costo rilevato')).toHaveLength(2);
    expect(within(eurDialog).getAllByText('< 0.01 EUR')).toHaveLength(2);
    await user.click(within(eurDialog).getByRole('button', { name: 'Chiudi dettaglio' }));

    for (const row of [usdRow, gbpRow]) {
      await user.click(screen.getByRole('button', { name: `Apri dettagli di ${row.id}` }));
      const dialog = await screen.findByRole('dialog');
      await within(dialog).findByText('Riepilogo');
      expect(within(dialog).queryByText(/\b(?:USD|EUR|GBP)\b/)).not.toBeInTheDocument();
      await user.click(within(dialog).getByRole('button', { name: 'Chiudi dettaglio' }));
    }
  });

  it('parses 200 priced status with decimal string cost_usd, fetches same-origin artifact, and renders WebP preview', async () => {
    const user = userEvent.setup();
    const actualService =
      await vi.importActual<typeof import('@/lib/images/service')>('@/lib/images/service');
    const originalFetch = globalThis.fetch;
    const artifactUrl =
      '/api/v1/artifacts/download?generation=igr_01j5webpdecimal0000000000&artifact=art_01j5webpdecimal0000000000&signature=sig_invented_webp_1';
    const webpRow: ImageHistoryRow = {
      ...liveRow,
      id: 'igr_01j5webpdecimal0000000000',
      model: 'recraft-ai/recraft-v4-svg',
      cost: { amount: '0.04000000', currency: 'USD' },
    };

    listMock.mockResolvedValueOnce({
      data: [webpRow],
      meta: { next_cursor: null },
    });
    historyMock.mockResolvedValueOnce(webpRow);
    statusMock.mockImplementation((scope, recordId, signal) =>
      actualService.getImageGenerationStatus(scope, recordId, signal),
    );
    blobMock.mockImplementation((downloadUrl, signal) =>
      actualService.fetchArtifactBlob(downloadUrl, signal),
    );

    const getSpy = vi.spyOn(apiClient, 'get').mockResolvedValueOnce({
      data: {
        data: {
          id: webpRow.id,
          status: 'succeeded',
          provider: 'replicate',
          initial_provider: 'replicate',
          routed: false,
          model: webpRow.model,
          created_at: webpRow.created_at,
          submitted_at: webpRow.submitted_at,
          completed_at: webpRow.completed_at,
          expires_at: liveExpiry,
          result: {
            prompt: 'Invented geometric emblem',
          },
          files: [
            {
              artifact_id: 'art_01j5webpdecimal0000000000',
              mime_type: 'image/webp',
              size: 128,
              download_url: artifactUrl,
            },
          ],
          price: {
            amount: '0.04000000',
            currency: 'USD',
            source: 'provider',
          },
          usage: {
            schema_version: 1,
            attempts_total: 1,
            attempts_priced: 1,
          },
          cost_usd: '0.04000000',
          duration_ms: 4200,
        },
      },
    });

    const fetchMock = vi.fn().mockResolvedValueOnce(
      new Response(new Blob(['RIFFwebp-stub'], { type: 'image/webp' }), {
        status: 200,
        headers: { 'Content-Type': 'image/webp' },
      }),
    );
    globalThis.fetch = fetchMock;

    try {
      renderWithProviders(<ImagesView />);

      await screen.findByText(webpRow.id);
      await user.click(screen.getByRole('button', { name: `Apri dettagli di ${webpRow.id}` }));

      const dialog = await screen.findByRole('dialog');
      const previewImg = await within(dialog).findByAltText(
        `Immagine generata 1 per ${webpRow.id}`,
      );
      expect(previewImg).toHaveAttribute('src', 'blob:mock-artifact-1');
      expect(within(dialog).getByText('image/webp')).toBeInTheDocument();

      expect(getSpy).toHaveBeenCalledWith(
        `/images/generations/${webpRow.id}`,
        expect.objectContaining({
          params: { require_encryption: '1' },
          headers: { 'X-Envai-Project-Id': testProject.id },
        }),
      );
      expect(fetchMock).toHaveBeenCalledWith(
        artifactUrl,
        expect.objectContaining({
          method: 'GET',
          cache: 'no-store',
          redirect: 'error',
          credentials: 'same-origin',
        }),
      );

      await user.click(within(dialog).getByRole('tab', { name: 'JSON' }));
      const preText = dialog.querySelector('pre')?.textContent ?? '';
      expect(preText).toContain('Invented geometric emblem');
      expect(preText).not.toContain('"cost_usd"');
      expect(preText).not.toContain('"price"');
    } finally {
      getSpy.mockRestore();
      globalThis.fetch = originalFetch;
    }
  });
});
