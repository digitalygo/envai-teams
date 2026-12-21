import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ImageGenerateView } from '@/components/images/image-generate-view';
import { ApiError } from '@/lib/api/errors';
import {
  ImageGeneratorError,
  submitImageGeneration,
  uploadInputImage,
} from '@/lib/images/generator';
import {
  fetchArtifactBlob,
  getImageGenerationStatus,
  getImageHistoryRecord,
  listImageModels,
} from '@/lib/images/service';
import { resolvePlatformWebhook } from '@/lib/images/webhook';
import { renderWithProviders, testCompany, testProject } from './helpers';

const navigation = vi.hoisted(() => ({
  params: new URLSearchParams(),
}));

vi.mock('next/navigation', () => ({
  useSearchParams: () => navigation.params,
}));

const context = vi.hoisted(() => ({
  status: 'ready',
  scope: { companyId: 'cmp_1', projectId: 'prj_1' },
  project: { id: 'prj_1', name: 'Progetto Alpha' },
  hrefFor: vi.fn((path: string) => `${path}?company=cmp_1&project=prj_1`),
}));

vi.mock('@/lib/tenancy/project-context', () => ({
  useProjectContext: () => context,
}));

vi.mock('@/lib/images/webhook', () => ({
  resolvePlatformWebhook: vi.fn(),
}));

vi.mock('@/lib/images/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/images/service')>()),
  listImageModels: vi.fn(),
  getImageGenerationStatus: vi.fn(),
  getImageHistoryRecord: vi.fn(),
  fetchArtifactBlob: vi.fn(),
}));

vi.mock('@/lib/images/generator', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/images/generator')>()),
  uploadInputImage: vi.fn(),
  submitImageGeneration: vi.fn(),
}));

const webhookMock = vi.mocked(resolvePlatformWebhook);
const modelsMock = vi.mocked(listImageModels);
const statusMock = vi.mocked(getImageGenerationStatus);
const historyMock = vi.mocked(getImageHistoryRecord);
const blobMock = vi.mocked(fetchArtifactBlob);
const uploadMock = vi.mocked(uploadInputImage);
const submitMock = vi.mocked(submitImageGeneration);

describe('ImageGenerateView', () => {
  const originalCreateObjectURL = URL.createObjectURL;
  const originalRevokeObjectURL = URL.revokeObjectURL;

  beforeEach(() => {
    vi.clearAllMocks();
    navigation.params = new URLSearchParams('company=cmp_1&project=prj_1');
    context.scope = { companyId: testCompany.id, projectId: testProject.id };
    context.project = { id: testProject.id, name: testProject.name };
    URL.createObjectURL = vi.fn(() => 'blob:gen-1');
    URL.revokeObjectURL = vi.fn();
    webhookMock.mockReturnValue({
      enabled: true,
      url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
    });
    modelsMock.mockResolvedValue([
      {
        model: 'google/nano-banana-2',
        providers: ['replicate', 'fal'],
        price_classes: [
          {
            key: 'resolution_1k',
            label: '1K',
            providers_count: 2,
            average_price: { amount: '0.064833', currency: 'USD' },
          },
        ],
        model_settings: [
          {
            key: 'seed',
            type: 'integer',
            providers: ['replicate'],
            range: [0, 1000],
          },
        ],
      },
      {
        model: 'openai/gpt-image-1.5',
        providers: ['openai'],
        price_classes: [],
        model_settings: [],
      },
    ]);
    blobMock.mockResolvedValue({
      blob: new Blob(['png'], { type: 'image/png' }),
      mimeType: 'image/png',
    });
  });

  afterEach(() => {
    URL.createObjectURL = originalCreateObjectURL;
    URL.revokeObjectURL = originalRevokeObjectURL;
    vi.useRealTimers();
  });

  it('fails closed when platform webhook is disabled or HTTP', async () => {
    webhookMock.mockReturnValue({ enabled: false, reason: 'http' });
    renderWithProviders(<ImageGenerateView />);

    expect(
      await screen.findByText('Invio reale disabilitato in questo ambiente'),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Genera immagine' })).toBeDisabled();
    expect(submitMock).not.toHaveBeenCalled();
  });

  it('synchronizes form and JSON, blocks invalid JSON, uploads file, and polls 202 result', async () => {
    const user = userEvent.setup();
    const futureExpiry = new Date(Date.now() + 3600_000).toISOString();

    uploadMock.mockResolvedValue({
      id: 'upl_01j5abcdefghjkmnpqrstvwxyz',
      mime_type: 'image/png',
      size: 512,
      original_filename: 'ref.png',
      expires_at: futureExpiry,
      created_at: new Date().toISOString(),
    });

    submitMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'accepted',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'google/nano-banana-2',
      webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
      status_url: '/api/v1/images/generations/igr_01j5abcdefghjkmnpqrstvwxyz',
      created_at: new Date().toISOString(),
      expires_at: futureExpiry,
    });

    statusMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'succeeded',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'google/nano-banana-2',
      created_at: new Date().toISOString(),
      submitted_at: new Date().toISOString(),
      completed_at: new Date().toISOString(),
      expires_at: futureExpiry,
      result: { prompt: 'Sunset cat' },
      files: [
        {
          artifact_id: 'art_01j5abcdefghjkmnpqrstvwxyz',
          mime_type: 'image/png',
          size: 1024,
          download_url:
            '/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1',
        },
      ],
    });

    renderWithProviders(<ImageGenerateView />);

    await screen.findByDisplayValue('google/nano-banana-2');
    await user.type(screen.getByLabelText('Chiave API del progetto'), 'envai_sk_test_123');
    await user.type(screen.getByLabelText('Prompt'), 'Sunset cat');

    await user.click(screen.getByRole('tab', { name: 'JSON' }));
    const jsonBox = screen.getByLabelText('Richiesta JSON canonica') as HTMLTextAreaElement;
    expect(jsonBox.value).toContain('Sunset cat');

    await user.clear(jsonBox);
    await user.type(jsonBox, '{{bad');
    expect(screen.getByRole('button', { name: 'Genera immagine' })).toBeDisabled();

    await user.clear(jsonBox);
    await user.click(screen.getByRole('tab', { name: 'Modulo' }));

    await user.selectOptions(screen.getByLabelText('Immagini di input'), 'single');
    await user.selectOptions(screen.getAllByLabelText('Tipo sorgente')[0]!, 'upload_id');
    const fileInput = document.querySelector('#input-single-file') as HTMLInputElement;
    await user.upload(fileInput, new File(['png'], 'ref.png', { type: 'image/png' }));
    await user.click(screen.getByRole('button', { name: 'Carica file' }));
    await screen.findByText(/upl_01j5abcdefghjkmnpqrstvwxyz/);

    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));

    await waitFor(() => {
      expect(submitMock).toHaveBeenCalledTimes(1);
    });
    expect(submitMock).toHaveBeenCalledWith(
      expect.objectContaining({
        apiKey: 'envai_sk_test_123',
        projectId: testProject.id,
        payload: expect.objectContaining({
          model: 'google/nano-banana-2',
          prompt: 'Sunset cat',
          input_image: {
            type: 'upload_id',
            payload: 'upl_01j5abcdefghjkmnpqrstvwxyz',
          },
        }),
      }),
    );

    await screen.findByAltText('Immagine generata 1 per igr_01j5abcdefghjkmnpqrstvwxyz');
    expect(screen.queryByText(/upl_01j5abcdefghjkmnpqrstvwxyz/)).not.toBeInTheDocument();
  });

  it('reuses the same Idempotency-Key on explicit retry after 429 and does not blindly retry network errors', async () => {
    const user = userEvent.setup();
    submitMock
      .mockRejectedValueOnce(new ImageGeneratorError('rateLimit', 429, false))
      .mockRejectedValueOnce(new ImageGeneratorError('network', null, true));

    renderWithProviders(<ImageGenerateView />);

    await screen.findByDisplayValue('google/nano-banana-2');
    await user.type(screen.getByLabelText('Chiave API del progetto'), 'envai_sk_test_123');
    await user.type(screen.getByLabelText('Prompt'), 'Test retry');

    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    await screen.findByText('Limite di richieste superato. Puoi riprovare tra qualche istante.');
    const firstKey = submitMock.mock.calls[0]?.[0].idempotencyKey;
    expect(typeof firstKey).toBe('string');

    await user.click(screen.getByRole('button', { name: 'Riprova lo stesso invio' }));
    await screen.findByText(
      "Esito dell'invio incerto per errore di rete o timeout. Controlla lo storico prima di inviare una nuova richiesta per evitare duplicati.",
    );
    expect(submitMock.mock.calls[1]?.[0].idempotencyKey).toBe(firstKey);
    expect(
      screen.queryByRole('button', { name: 'Riprova lo stesso invio' }),
    ).not.toBeInTheDocument();
  });

  it('supports form options, model_settings, input_images list, model switch confirmation, and stop polling', async () => {
    const user = userEvent.setup();
    const futureExpiry = new Date(Date.now() + 3600_000).toISOString();
    modelsMock.mockResolvedValue([
      {
        model: 'google/nano-banana-2',
        providers: ['replicate', 'fal'],
        price_classes: [],
        model_settings: [
          { key: 'seed', type: 'integer', providers: ['replicate'], range: [0, 1000] },
          { key: 'style', type: 'string', providers: ['replicate'], enum: ['vivid', 'natural'] },
          { key: 'enhance', type: 'boolean', providers: ['fal'] },
          { key: 'note', type: 'string', providers: ['fal'] },
        ],
      },
      {
        model: 'openai/gpt-image-1.5',
        providers: ['openai'],
        price_classes: [],
        model_settings: [],
      },
    ]);

    submitMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'accepted',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'google/nano-banana-2',
      webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
      status_url: '/api/v1/images/generations/igr_01j5abcdefghjkmnpqrstvwxyz',
      created_at: new Date().toISOString(),
      expires_at: futureExpiry,
    });

    statusMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'processing',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'google/nano-banana-2',
      created_at: new Date().toISOString(),
      submitted_at: new Date().toISOString(),
      completed_at: null,
      expires_at: futureExpiry,
    });

    renderWithProviders(<ImageGenerateView />);
    await screen.findByDisplayValue('google/nano-banana-2');

    await user.type(screen.getByLabelText('Chiave API del progetto'), 'envai_sk_test_123');
    await user.type(screen.getByLabelText('Prompt'), 'Cityscape');
    await user.click(screen.getByLabelText('replicate'));
    await user.selectOptions(screen.getByLabelText('Proporzioni'), '16:9');
    await user.selectOptions(screen.getByLabelText('Risoluzione'), '1k');
    await user.selectOptions(screen.getByLabelText('Formato'), 'png');
    await user.type(screen.getByLabelText('Qualità (1–100)'), '90');
    await user.type(screen.getByLabelText('Larghezza (px)'), '1024');
    await user.type(screen.getByLabelText('Altezza (px)'), '576');

    await user.type(screen.getByLabelText('seed'), '42');
    await user.selectOptions(screen.getByLabelText('style'), 'vivid');
    await user.click(screen.getByLabelText('enhance'));
    await user.type(screen.getByLabelText('note'), 'sharp');

    await user.selectOptions(screen.getByLabelText('Immagini di input'), 'list');
    await user.click(screen.getByRole('button', { name: 'Aggiungi immagine di input' }));
    await user.type(screen.getByLabelText('URL pubblico'), 'https://example.com/a.png');
    await user.type(screen.getByLabelText('Etichetta riferimento (opzionale)'), 'ref_a');

    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    await screen.findByRole('button', { name: 'Interrompi attesa' });
    await user.click(screen.getByRole('button', { name: 'Interrompi attesa' }));
    await screen.findByText(/Attesa interrotta in console/);

    const modelInput = screen.getByRole('combobox', { name: 'Modello' });
    await user.click(modelInput);
    await user.click(screen.getByRole('option', { name: 'openai/gpt-image-1.5' }));
    await screen.findByText('Cambiare modello?');
    await user.click(screen.getByRole('button', { name: 'Cambia e reimposta' }));
    await user.keyboard('{Escape}');
    expect((screen.getByRole('combobox', { name: 'Modello' }) as HTMLInputElement).value).toBe(
      'openai/gpt-image-1.5',
    );
  });

  it('gates paid upload on the platform webhook and the raw key only in the uncontrolled field', async () => {
    webhookMock.mockReturnValue({ enabled: false, reason: 'disabled' });
    const user = userEvent.setup();
    renderWithProviders(<ImageGenerateView />);

    await screen.findByDisplayValue('google/nano-banana-2');
    await user.type(screen.getByLabelText('Chiave API del progetto'), 'envai_sk_secret_gate');
    await user.type(screen.getByLabelText('Prompt'), 'Gated prompt');
    await user.selectOptions(screen.getByLabelText('Immagini di input'), 'single');
    await user.selectOptions(screen.getAllByLabelText('Tipo sorgente')[0]!, 'upload_id');
    const fileInput = document.querySelector('#input-single-file') as HTMLInputElement;
    await user.upload(fileInput, new File(['png'], 'ref.png', { type: 'image/png' }));

    expect(fileInput).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Carica file' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Genera immagine' })).toBeDisabled();
    expect(uploadMock).not.toHaveBeenCalled();
    expect(submitMock).not.toHaveBeenCalled();
    expect(screen.queryByText('envai_sk_secret_gate')).not.toBeInTheDocument();
    expect(window.location.search).not.toContain('envai_sk_secret_gate');
  });

  it('keeps the raw key out of rendered output and scrubs it on scope change and unmount', async () => {
    const user = userEvent.setup();
    const rendered = renderWithProviders(<ImageGenerateView />);

    await screen.findByDisplayValue('google/nano-banana-2');
    const keyInput = screen.getByLabelText('Chiave API del progetto') as HTMLInputElement;
    await user.type(keyInput, 'envai_sk_do_not_render_987');
    expect(keyInput.value).toBe('envai_sk_do_not_render_987');
    expect(document.body.textContent ?? '').not.toContain('envai_sk_do_not_render_987');

    context.scope = { companyId: 'cmp_2', projectId: 'prj_2' };
    context.project = { id: 'prj_2', name: 'Progetto Beta' };
    rendered.rerender(<ImageGenerateView />);
    const nextInput = (await screen.findByLabelText('Chiave API del progetto')) as HTMLInputElement;
    expect(nextInput.value).toBe('');
    expect(document.body.textContent ?? '').not.toContain('envai_sk_do_not_render_987');

    await user.type(nextInput, 'envai_sk_unmount_check');
    expect(nextInput.value).toBe('envai_sk_unmount_check');
    rendered.unmount();
    expect(nextInput.value).toBe('');
  });

  it('ignores repeated submit clicks while a request is in flight', async () => {
    const user = userEvent.setup();
    submitMock.mockImplementation(() => new Promise(() => {}));
    renderWithProviders(<ImageGenerateView />);

    await screen.findByDisplayValue('google/nano-banana-2');
    await user.type(screen.getByLabelText('Chiave API del progetto'), 'envai_sk_test_123');
    await user.type(screen.getByLabelText('Prompt'), 'Single flight');
    const submitButton = screen.getByRole('button', { name: 'Genera immagine' });
    await user.click(submitButton);
    await screen.findByText('Invio richiesta…');
    expect(submitMock).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('button', { name: 'Invio richiesta…' })).toBeDisabled();
  });

  it('treats 503 as uncertain, blocks repeats, and requires an explicit new request with a fresh key', async () => {
    const user = userEvent.setup();
    const futureExpiry = new Date(Date.now() + 3600_000).toISOString();
    submitMock
      .mockRejectedValueOnce(new ImageGeneratorError('unavailable', 503, true))
      .mockResolvedValueOnce({
        id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
        status: 'accepted',
        provider: 'replicate',
        initial_provider: 'replicate',
        routed: false,
        model: 'google/nano-banana-2',
        webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
        status_url: '/api/v1/images/generations/igr_01j5abcdefghjkmnpqrstvwxyz',
        created_at: new Date().toISOString(),
        expires_at: futureExpiry,
      });
    statusMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'processing',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'google/nano-banana-2',
      created_at: new Date().toISOString(),
      submitted_at: new Date().toISOString(),
      completed_at: null,
      expires_at: futureExpiry,
    });

    renderWithProviders(<ImageGenerateView />);
    await screen.findByDisplayValue('google/nano-banana-2');
    await user.type(screen.getByLabelText('Chiave API del progetto'), 'envai_sk_test_123');
    await user.type(screen.getByLabelText('Prompt'), 'Uncertain submit');

    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    await screen.findByText(
      "Esito dell'invio incerto per errore di rete o timeout. Controlla lo storico prima di inviare una nuova richiesta per evitare duplicati.",
    );
    const firstKey = submitMock.mock.calls[0]?.[0].idempotencyKey;
    expect(typeof firstKey).toBe('string');
    expect(
      screen.queryByRole('button', { name: 'Riprova lo stesso invio' }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Genera immagine' })).toBeDisabled();

    await user.click(screen.getByRole('button', { name: 'Nuova richiesta esplicita' }));
    expect(screen.getByRole('button', { name: 'Genera immagine' })).toBeEnabled();
    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    await screen.findByRole('button', { name: 'Interrompi attesa' });
    expect(submitMock).toHaveBeenCalledTimes(2);
    const secondKey = submitMock.mock.calls[1]?.[0].idempotencyKey;
    expect(secondKey).not.toBe(firstKey);
  });

  it('serializes polling so ticks do not overlap while a poll is in flight', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const futureExpiry = new Date(Date.now() + 3600_000).toISOString();
    submitMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'accepted',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'google/nano-banana-2',
      webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
      status_url: '/api/v1/images/generations/igr_01j5abcdefghjkmnpqrstvwxyz',
      created_at: new Date().toISOString(),
      expires_at: futureExpiry,
    });
    let resolveFirst: ((value: unknown) => void) | null = null;
    statusMock.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveFirst = resolve as (value: unknown) => void;
        }),
    );
    statusMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'processing',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'google/nano-banana-2',
      created_at: new Date().toISOString(),
      submitted_at: new Date().toISOString(),
      completed_at: null,
      expires_at: futureExpiry,
    });

    renderWithProviders(<ImageGenerateView />);
    await screen.findByDisplayValue('google/nano-banana-2');
    await user.type(screen.getByLabelText('Chiave API del progetto'), 'envai_sk_test_123');
    await user.type(screen.getByLabelText('Prompt'), 'Serialized poll');
    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    await waitFor(() => {
      expect(statusMock).toHaveBeenCalledTimes(1);
    });

    await act(async () => {
      vi.advanceTimersByTime(2000);
    });
    expect(statusMock).toHaveBeenCalledTimes(1);

    await act(async () => {
      resolveFirst?.({
        id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
        status: 'processing',
        provider: 'replicate',
        initial_provider: 'replicate',
        routed: false,
        model: 'google/nano-banana-2',
        created_at: new Date().toISOString(),
        submitted_at: new Date().toISOString(),
        completed_at: null,
        expires_at: futureExpiry,
      });
    });

    await act(async () => {
      vi.advanceTimersByTime(2000);
    });
    expect(statusMock).toHaveBeenCalledTimes(2);
  });

  it('clears raw polled status, result JSON, and blob when the media window expires', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const shortExpiry = new Date(Date.now() + 5000).toISOString();
    submitMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'accepted',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'google/nano-banana-2',
      webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
      status_url: '/api/v1/images/generations/igr_01j5abcdefghjkmnpqrstvwxyz',
      created_at: new Date().toISOString(),
      expires_at: shortExpiry,
    });
    statusMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'succeeded',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'google/nano-banana-2',
      created_at: new Date().toISOString(),
      submitted_at: new Date().toISOString(),
      completed_at: new Date().toISOString(),
      expires_at: shortExpiry,
      result: { prompt: 'Live secret prompt' },
      files: [
        {
          artifact_id: 'art_01j5abcdefghjkmnpqrstvwxyz',
          mime_type: 'image/png',
          size: 1024,
          download_url:
            '/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1',
        },
      ],
    });

    renderWithProviders(<ImageGenerateView />);
    await screen.findByDisplayValue('google/nano-banana-2');
    await user.type(screen.getByLabelText('Chiave API del progetto'), 'envai_sk_test_123');
    await user.type(screen.getByLabelText('Prompt'), 'Live secret prompt');
    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    await screen.findByAltText('Immagine generata 1 per igr_01j5abcdefghjkmnpqrstvwxyz');

    await user.click(screen.getByRole('tab', { name: 'JSON risultato' }));
    expect(document.querySelector('pre')?.textContent).toContain('Live secret prompt');

    await act(async () => {
      vi.advanceTimersByTime(6000);
    });

    await user.click(screen.getByRole('tab', { name: 'Anteprima risultato' }));
    await screen.findByText('Immagine non più disponibile');
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:gen-1');
    const summaryTab = screen.getByRole('tab', { name: 'JSON di riepilogo' });
    await user.click(summaryTab);
    const summary = document.querySelector('pre')?.textContent ?? '';
    expect(summary).not.toContain('Live secret prompt');
    expect(summary).not.toContain('download_url');
    expect(summary).not.toContain('0.067000');
    expect(summary).toContain('igr_01j5abcdefghjkmnpqrstvwxyz');
    expect(summary).toContain('google/nano-banana-2');
  });

  it('shows accessible separate Preview and JSON result tabs', async () => {
    const user = userEvent.setup();
    const futureExpiry = new Date(Date.now() + 3600_000).toISOString();
    submitMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'accepted',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'google/nano-banana-2',
      webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
      status_url: '/api/v1/images/generations/igr_01j5abcdefghjkmnpqrstvwxyz',
      created_at: new Date().toISOString(),
      expires_at: futureExpiry,
    });
    statusMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'succeeded',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'google/nano-banana-2',
      created_at: new Date().toISOString(),
      submitted_at: new Date().toISOString(),
      completed_at: new Date().toISOString(),
      expires_at: futureExpiry,
      result: { prompt: 'Tabbed result' },
      files: [
        {
          artifact_id: 'art_01j5abcdefghjkmnpqrstvwxyz',
          mime_type: 'image/png',
          size: 1024,
          download_url:
            '/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1',
        },
      ],
    });

    renderWithProviders(<ImageGenerateView />);
    await screen.findByDisplayValue('google/nano-banana-2');
    await user.type(screen.getByLabelText('Chiave API del progetto'), 'envai_sk_test_123');
    await user.type(screen.getByLabelText('Prompt'), 'Tabbed result');
    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    await screen.findByAltText('Immagine generata 1 per igr_01j5abcdefghjkmnpqrstvwxyz');

    const previewTab = screen.getByRole('tab', { name: 'Anteprima risultato' });
    const jsonTab = screen.getByRole('tab', { name: 'JSON risultato' });
    expect(previewTab).toHaveAttribute('aria-selected', 'true');
    expect(jsonTab).toHaveAttribute('aria-selected', 'false');
    expect(screen.getByRole('tabpanel', { name: 'Anteprima risultato' })).not.toHaveAttribute(
      'hidden',
    );

    previewTab.focus();
    await user.keyboard('{ArrowRight}');
    expect(screen.getByRole('tab', { name: 'JSON risultato' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    expect(document.activeElement).toBe(screen.getByRole('tab', { name: 'JSON risultato' }));
    const jsonPanel = within(screen.getByRole('tabpanel', { name: 'JSON risultato' }));
    expect(jsonPanel.getByText(/Tabbed result/)).toBeInTheDocument();
    expect(document.querySelector('pre')?.textContent).not.toContain('download_url');

    await user.click(screen.getByRole('tab', { name: 'Anteprima risultato' }));
    expect(
      screen.getByAltText('Immagine generata 1 per igr_01j5abcdefghjkmnpqrstvwxyz', {
        exact: false,
      }),
    ).toBeInTheDocument();
  });

  it('shows catalog loading and error states with retry', async () => {
    modelsMock.mockRejectedValueOnce(new Error('catalog down')).mockResolvedValue([
      {
        model: 'google/nano-banana-2',
        providers: ['replicate'],
        price_classes: [],
        model_settings: [],
      },
    ]);
    const user = userEvent.setup();
    renderWithProviders(<ImageGenerateView />);

    await screen.findByText('Catalogo modelli non disponibile');
    await user.click(screen.getByRole('button', { name: 'Riprova' }));
    await screen.findByDisplayValue('google/nano-banana-2');
  });

  it('uses summary tab title when no live payload and projects queue_ms/run_ms/total_ms without mapping duration_ms as total_ms on expiry', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.setSystemTime(new Date('2026-11-23T10:00:10.000Z'));

    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const shortExpiry = '2026-11-23T10:00:15.000Z';

    submitMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'accepted',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'google/nano-banana-2',
      webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
      status_url: '/api/v1/images/generations/igr_01j5abcdefghjkmnpqrstvwxyz',
      created_at: '2026-11-23T10:00:00.000Z',
      expires_at: shortExpiry,
    });

    statusMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'succeeded',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'google/nano-banana-2',
      created_at: '2026-11-23T10:00:00.000Z',
      submitted_at: '2026-11-23T10:00:02.000Z',
      completed_at: '2026-11-23T10:00:10.000Z',
      expires_at: shortExpiry,
      duration_ms: 8000,
      result: { prompt: 'Duration check' },
      files: [
        {
          artifact_id: 'art_01j5abcdefghjkmnpqrstvwxyz',
          mime_type: 'image/png',
          size: 1024,
          download_url:
            '/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1',
        },
      ],
    });

    renderWithProviders(<ImageGenerateView />);
    await screen.findByDisplayValue('google/nano-banana-2');
    await user.type(screen.getByLabelText('Chiave API del progetto'), 'envai_sk_test_123');
    await user.type(screen.getByLabelText('Prompt'), 'Duration check');
    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));

    await screen.findByAltText('Immagine generata 1 per igr_01j5abcdefghjkmnpqrstvwxyz');
    expect(screen.getByRole('tab', { name: 'JSON risultato' })).toBeInTheDocument();

    await act(async () => {
      vi.advanceTimersByTime(5000);
    });

    const summaryTab = await screen.findByRole('tab', { name: 'JSON di riepilogo' });
    await user.click(summaryTab);
    const parsed = JSON.parse(document.querySelector('pre')?.textContent ?? '{}') as Record<
      string,
      unknown
    >;
    expect(parsed.queue_ms).toBe(2000);
    expect(parsed.run_ms).toBe(8000);
    expect(parsed.total_ms).toBe(10000);
    expect(parsed).not.toHaveProperty('cost');
    expect(parsed).not.toHaveProperty('result');
    expect(parsed).not.toHaveProperty('files');
  });

  it.each([
    ['unauthenticated', 401],
    ['forbidden', 403],
    ['notFound', 404],
  ] as const)(
    'clears prior live poll output and preview blobs on %s (%i) and uses session summary when authorized',
    async (kind, status) => {
      vi.useFakeTimers({ shouldAdvanceTime: true });
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      const futureExpiry = new Date(Date.now() + 3600_000).toISOString();

      submitMock.mockResolvedValue({
        id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
        status: 'accepted',
        provider: 'replicate',
        initial_provider: 'replicate',
        routed: false,
        model: 'google/nano-banana-2',
        webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
        status_url: '/api/v1/images/generations/igr_01j5abcdefghjkmnpqrstvwxyz',
        created_at: '2026-11-23T10:00:00.000Z',
        expires_at: futureExpiry,
      });

      statusMock
        .mockResolvedValueOnce({
          id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
          status: 'processing',
          provider: 'replicate',
          initial_provider: 'replicate',
          routed: false,
          model: 'google/nano-banana-2',
          created_at: '2026-11-23T10:00:00.000Z',
          submitted_at: '2026-11-23T10:00:02.000Z',
          completed_at: null,
          expires_at: futureExpiry,
          result: { prompt: 'Sensitive live output' },
          files: [
            {
              artifact_id: 'art_live_1',
              mime_type: 'image/png',
              size: 1024,
              download_url:
                '/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1',
            },
          ],
        })
        .mockRejectedValueOnce(new ApiError(kind, status));

      historyMock.mockResolvedValue({
        id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
        project_id: testProject.id,
        model: 'google/nano-banana-2',
        provider: 'replicate',
        status: 'succeeded',
        created_at: '2026-11-23T10:00:00.000Z',
        submitted_at: '2026-11-23T10:00:02.000Z',
        completed_at: '2026-11-23T10:00:10.000Z',
        expires_at: futureExpiry,
        queue_ms: 2000,
        run_ms: 8000,
        total_ms: 10000,
        cost: null,
      });

      renderWithProviders(<ImageGenerateView />);
      await screen.findByDisplayValue('google/nano-banana-2');
      await user.type(screen.getByLabelText('Chiave API del progetto'), 'envai_sk_test_123');
      await user.type(screen.getByLabelText('Prompt'), 'Test prompt');
      await user.click(screen.getByRole('button', { name: 'Genera immagine' }));

      await waitFor(() => {
        expect(URL.createObjectURL).toHaveBeenCalledTimes(1);
      });
      await user.click(screen.getByRole('tab', { name: 'JSON risultato' }));
      expect(document.querySelector('pre')?.textContent).toContain('Sensitive live output');

      await act(async () => {
        await vi.advanceTimersByTimeAsync(2100);
      });

      await waitFor(() => {
        expect(historyMock).toHaveBeenCalledWith(
          { companyId: testCompany.id, projectId: testProject.id },
          'igr_01j5abcdefghjkmnpqrstvwxyz',
          expect.any(AbortSignal),
        );
      });

      expect(
        screen.queryByAltText('Immagine generata 1 per igr_01j5abcdefghjkmnpqrstvwxyz'),
      ).not.toBeInTheDocument();
      expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:gen-1');

      await user.click(screen.getByRole('tab', { name: 'JSON di riepilogo' }));
      const pre = document.querySelector('pre');
      expect(pre?.textContent).toContain('igr_01j5abcdefghjkmnpqrstvwxyz');
      expect(pre?.textContent).not.toContain('Sensitive live output');
      expect(pre?.textContent).not.toContain('art_live_1');

      await act(async () => {
        await vi.advanceTimersByTimeAsync(4000);
      });
      expect(statusMock).toHaveBeenCalledTimes(2);
    },
  );

  it('hides summary when session summary verification fails after poll denial', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const futureExpiry = new Date(Date.now() + 3600_000).toISOString();

    submitMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'accepted',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'google/nano-banana-2',
      webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
      status_url: '/api/v1/images/generations/igr_01j5abcdefghjkmnpqrstvwxyz',
      created_at: '2026-11-23T10:00:00.000Z',
      expires_at: futureExpiry,
    });

    statusMock
      .mockResolvedValueOnce({
        id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
        status: 'processing',
        provider: 'replicate',
        initial_provider: 'replicate',
        routed: false,
        model: 'google/nano-banana-2',
        created_at: '2026-11-23T10:00:00.000Z',
        submitted_at: '2026-11-23T10:00:02.000Z',
        completed_at: null,
        expires_at: futureExpiry,
        result: { prompt: 'Sensitive live output' },
      })
      .mockRejectedValueOnce(new ApiError('forbidden', 403));

    historyMock.mockRejectedValue(new ApiError('forbidden', 403));

    renderWithProviders(<ImageGenerateView />);
    await screen.findByDisplayValue('google/nano-banana-2');
    await user.type(screen.getByLabelText('Chiave API del progetto'), 'envai_sk_test_123');
    await user.type(screen.getByLabelText('Prompt'), 'Test prompt');
    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));

    await waitFor(() => {
      expect(statusMock).toHaveBeenCalledTimes(1);
    });

    await act(async () => {
      await vi.advanceTimersByTimeAsync(2100);
    });

    await waitFor(() => {
      expect(historyMock).toHaveBeenCalledTimes(1);
    });

    await user.click(screen.getByRole('tab', { name: 'JSON di riepilogo' }));
    expect(document.querySelector('pre')).toBeNull();
    expect(screen.getAllByRole('alert').length).toBeGreaterThanOrEqual(1);
  });

  it('preselects exact matching model from query param after catalog resolves and syncs form and JSON without paid effects', async () => {
    navigation.params = new URLSearchParams(
      'company=cmp_1&project=prj_1&model=openai%2Fgpt-image-1.5',
    );
    let resolveModels: ((value: Awaited<ReturnType<typeof listImageModels>>) => void) | null = null;
    modelsMock.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveModels = resolve;
        }),
    );

    const user = userEvent.setup();
    renderWithProviders(<ImageGenerateView />);

    const modelInput = screen.getByLabelText('Modello') as HTMLInputElement;
    expect(modelInput.value).toBe('');
    expect(screen.getByRole('button', { name: 'Genera immagine' })).toBeDisabled();

    await act(async () => {
      resolveModels?.([
        {
          model: 'google/nano-banana-2',
          providers: ['replicate'],
          price_classes: [],
          model_settings: [],
        },
        {
          model: 'openai/gpt-image-1.5',
          providers: ['openai'],
          price_classes: [],
          model_settings: [],
        },
      ]);
    });

    await waitFor(() => {
      expect((screen.getByLabelText('Modello') as HTMLInputElement).value).toBe(
        'openai/gpt-image-1.5',
      );
    });

    await user.click(screen.getByRole('tab', { name: 'JSON' }));
    const jsonTextarea = screen.getByLabelText('Richiesta JSON canonica') as HTMLTextAreaElement;
    expect(JSON.parse(jsonTextarea.value).model).toBe('openai/gpt-image-1.5');
    expect(submitMock).not.toHaveBeenCalled();
    expect(uploadMock).not.toHaveBeenCalled();
  });

  it('rejects unknown model without silent fallback to first and allows explicit picker recovery', async () => {
    navigation.params = new URLSearchParams(
      'company=cmp_1&project=prj_1&model=unknown%2Fmissing-model',
    );
    const user = userEvent.setup();
    renderWithProviders(<ImageGenerateView />);

    expect(
      await screen.findByText(/Il modello «unknown\/missing-model» non è disponibile/),
    ).toBeInTheDocument();
    const modelInput = screen.getByLabelText('Modello') as HTMLInputElement;
    expect(modelInput.value).toBe('');
    expect(screen.getByRole('button', { name: 'Genera immagine' })).toBeDisabled();

    await user.click(modelInput);
    await user.click(screen.getByRole('option', { name: 'openai/gpt-image-1.5' }));

    expect((screen.getByLabelText('Modello') as HTMLInputElement).value).toBe(
      'openai/gpt-image-1.5',
    );
    expect(
      screen.queryByText(/Il modello «unknown\/missing-model» non è disponibile/),
    ).not.toBeInTheDocument();

    await user.click(screen.getByRole('tab', { name: 'JSON' }));
    const jsonTextarea = screen.getByLabelText('Richiesta JSON canonica') as HTMLTextAreaElement;
    expect(JSON.parse(jsonTextarea.value).model).toBe('openai/gpt-image-1.5');
    expect(submitMock).not.toHaveBeenCalled();
  });

  it('rejects invalid, empty, or repeated model query param without fallback and allows manual recovery', async () => {
    navigation.params = new URLSearchParams(
      'company=cmp_1&project=prj_1&model=google/nano-banana-2&model=openai/gpt-image-1.5',
    );
    const user = userEvent.setup();
    renderWithProviders(<ImageGenerateView />);

    expect(
      await screen.findByText(/Il parametro modello nell'URL non è valido/),
    ).toBeInTheDocument();
    const modelInput = screen.getByLabelText('Modello') as HTMLInputElement;
    expect(modelInput.value).toBe('');
    expect(screen.getByRole('button', { name: 'Genera immagine' })).toBeDisabled();

    await user.click(modelInput);
    await user.click(screen.getByRole('option', { name: 'google/nano-banana-2' }));
    expect((screen.getByLabelText('Modello') as HTMLInputElement).value).toBe(
      'google/nano-banana-2',
    );
    expect(submitMock).not.toHaveBeenCalled();
  });

  it('preserves manual model override and updates on same-route query param changes', async () => {
    navigation.params = new URLSearchParams(
      'company=cmp_1&project=prj_1&model=google%2Fnano-banana-2',
    );
    const user = userEvent.setup();
    const { rerender } = renderWithProviders(<ImageGenerateView />);

    await waitFor(() => {
      expect((screen.getByLabelText('Modello') as HTMLInputElement).value).toBe(
        'google/nano-banana-2',
      );
    });

    await user.click(screen.getByLabelText('Modello'));
    await user.click(screen.getByRole('option', { name: 'openai/gpt-image-1.5' }));
    expect((screen.getByLabelText('Modello') as HTMLInputElement).value).toBe(
      'openai/gpt-image-1.5',
    );

    rerender(<ImageGenerateView />);
    expect((screen.getByLabelText('Modello') as HTMLInputElement).value).toBe(
      'openai/gpt-image-1.5',
    );

    navigation.params = new URLSearchParams(
      'company=cmp_1&project=prj_1&model=openai%2Fgpt-image-1.5',
    );
    rerender(<ImageGenerateView />);
    await waitFor(() => {
      expect((screen.getByLabelText('Modello') as HTMLInputElement).value).toBe(
        'openai/gpt-image-1.5',
      );
    });

    await user.click(screen.getByRole('tab', { name: 'JSON' }));
    navigation.params = new URLSearchParams(
      'company=cmp_1&project=prj_1&model=google%2Fnano-banana-2',
    );
    rerender(<ImageGenerateView />);
    await waitFor(() => {
      const jsonTextarea = screen.getByLabelText('Richiesta JSON canonica') as HTMLTextAreaElement;
      expect(JSON.parse(jsonTextarea.value).model).toBe('google/nano-banana-2');
    });
    expect(submitMock).not.toHaveBeenCalled();
  });

  it('shows model price class labels without exposing provider or mixed-currency average amounts', async () => {
    modelsMock.mockResolvedValueOnce([
      {
        model: 'google/nano-banana-2',
        providers: ['replicate', 'fal'],
        price_classes: [
          {
            key: 'resolution_1k',
            label: '1K',
            providers_count: 2,
            average_price: { amount: '0.064833', currency: 'USD' },
          },
          {
            key: 'resolution_2k',
            label: '2K',
            providers_count: 2,
            average_price: { amount: '0.120000', currency: 'EUR' },
          },
          {
            key: 'resolution_4k',
            label: '4K',
            providers_count: 1,
            average_price: { amount: '0.250000', currency: 'GBP' },
          },
          {
            key: 'resolution_null_currency',
            label: 'Null currency',
            providers_count: 1,
            average_price: { amount: '0.010000', currency: null },
          },
          {
            key: 'resolution_null_amount',
            label: 'Null amount',
            providers_count: 1,
            average_price: { amount: null, currency: 'USD' },
          },
        ],
        model_settings: [],
      },
    ]);

    renderWithProviders(<ImageGenerateView />);

    expect(await screen.findByText('Classi di prezzo')).toBeInTheDocument();
    expect(screen.getByText('1K')).toBeInTheDocument();
    expect(screen.getByText('2K')).toBeInTheDocument();
    expect(screen.getByText('4K')).toBeInTheDocument();
    expect(screen.getByText('Null currency')).toBeInTheDocument();
    expect(screen.getByText('Null amount')).toBeInTheDocument();
    expect(screen.queryByText(/0\.064833|0\.120000|0\.250000|0\.010000/)).not.toBeInTheDocument();
    expect(screen.queryByText(/\b(?:USD|EUR|GBP)\b/i)).not.toBeInTheDocument();
  });

  it('handles Laravel int model_settings (OpenAI and Recraft number_of_images) as safe integers and blocks invalid or out-of-range edits without fallback', async () => {
    const user = userEvent.setup();
    const futureExpiry = new Date(Date.now() + 3600_000).toISOString();
    modelsMock.mockResolvedValue([
      {
        model: 'openai/gpt-image-1.5',
        providers: ['openai'],
        price_classes: [],
        model_settings: [
          {
            key: 'number_of_images',
            type: 'int',
            providers: ['openai'],
            default: 1,
            range: [1, 4],
          },
        ],
      },
      {
        model: 'recraft-ai/recraft-v4-svg',
        providers: ['recraft'],
        price_classes: [],
        model_settings: [
          {
            key: 'number_of_images',
            type: 'int',
            providers: ['recraft'],
            default: 1,
            range: [1, 6],
          },
        ],
      },
    ]);

    submitMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'accepted',
      provider: 'openai',
      initial_provider: 'openai',
      routed: false,
      model: 'openai/gpt-image-1.5',
      webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
      status_url: '/api/v1/images/generations/igr_01j5abcdefghjkmnpqrstvwxyz',
      created_at: new Date().toISOString(),
      expires_at: futureExpiry,
    });

    statusMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'succeeded',
      provider: 'openai',
      initial_provider: 'openai',
      routed: false,
      model: 'openai/gpt-image-1.5',
      created_at: new Date().toISOString(),
      submitted_at: new Date().toISOString(),
      completed_at: new Date().toISOString(),
      expires_at: futureExpiry,
    });

    renderWithProviders(<ImageGenerateView />);
    await screen.findByDisplayValue('openai/gpt-image-1.5');

    await user.type(screen.getByLabelText('Chiave API del progetto'), 'envai_sk_test_123');
    await user.type(screen.getByLabelText('Prompt'), 'Geometric badge');

    const countInput = screen.getByLabelText('number_of_images') as HTMLInputElement;
    expect(countInput.type).toBe('text');
    expect(countInput.inputMode).toBe('numeric');

    await user.type(countInput, '2');
    expect(countInput.value).toBe('2');

    await user.click(screen.getByRole('tab', { name: 'JSON' }));
    const jsonTextarea = screen.getByLabelText('Richiesta JSON canonica') as HTMLTextAreaElement;
    expect(JSON.parse(jsonTextarea.value).model_settings).toEqual({ number_of_images: 2 });

    await user.click(screen.getByRole('tab', { name: 'Modulo' }));
    const reloadedInput = screen.getByLabelText('number_of_images') as HTMLInputElement;
    expect(reloadedInput.value).toBe('2');

    await user.clear(reloadedInput);
    await user.type(reloadedInput, '2.5');
    expect(reloadedInput.value).toBe('2.5');
    expect(
      screen.getByText('number_of_images deve essere un numero intero tra 1 e 4.'),
    ).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    expect(submitMock).not.toHaveBeenCalled();

    await user.clear(reloadedInput);
    await user.type(reloadedInput, '5');
    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    expect(submitMock).not.toHaveBeenCalled();

    await user.clear(reloadedInput);
    await user.type(reloadedInput, '3');
    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    await waitFor(() => expect(submitMock).toHaveBeenCalledTimes(1));
    expect(submitMock.mock.calls[0]?.[0]?.payload.model_settings).toEqual({ number_of_images: 3 });
    expect(
      Number.isSafeInteger(submitMock.mock.calls[0]?.[0]?.payload.model_settings?.number_of_images),
    ).toBe(true);

    await user.click(screen.getByRole('tab', { name: 'JSON' }));
    const recraftJson = JSON.stringify({
      model: 'recraft-ai/recraft-v4-svg',
      prompt: 'Vector icon',
      webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
      model_settings: { number_of_images: '4' },
    });
    const jsonBox = screen.getByLabelText('Richiesta JSON canonica') as HTMLTextAreaElement;
    await user.clear(jsonBox);
    fireEvent.change(jsonBox, { target: { value: recraftJson } });

    await user.click(screen.getByRole('tab', { name: 'Modulo' }));
    expect(
      screen.getByText('number_of_images deve essere un numero intero tra 1 e 6.'),
    ).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    expect(submitMock).toHaveBeenCalledTimes(1);

    await user.click(screen.getByRole('tab', { name: 'JSON' }));
    const validRecraftJson = JSON.stringify({
      model: 'recraft-ai/recraft-v4-svg',
      prompt: 'Vector icon',
      webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
      model_settings: { number_of_images: 6 },
    });
    fireEvent.change(screen.getByLabelText('Richiesta JSON canonica'), {
      target: { value: validRecraftJson },
    });
    await user.click(screen.getByRole('tab', { name: 'Modulo' }));
    expect((screen.getByLabelText('number_of_images') as HTMLInputElement).value).toBe('6');
  });

  it('retains invalid integer edits across JSON tab and compatible model switches until fixed or explicitly removed', async () => {
    const user = userEvent.setup();
    const futureExpiry = new Date(Date.now() + 3600_000).toISOString();
    modelsMock.mockResolvedValue([
      {
        model: 'openai/gpt-image-1.5',
        providers: ['openai'],
        price_classes: [],
        model_settings: [
          {
            key: 'number_of_images',
            type: 'int',
            providers: ['openai'],
            default: 1,
            range: [1, 4],
          },
        ],
      },
      {
        model: 'recraft-ai/recraft-v4-svg',
        providers: ['recraft'],
        price_classes: [],
        model_settings: [
          {
            key: 'number_of_images',
            type: 'int',
            providers: ['recraft'],
            default: 1,
            range: [1, 6],
          },
        ],
      },
    ]);

    submitMock.mockResolvedValue({
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      status: 'accepted',
      provider: 'openai',
      initial_provider: 'openai',
      routed: false,
      model: 'openai/gpt-image-1.5',
      webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
      status_url: '/api/v1/images/generations/igr_01j5abcdefghjkmnpqrstvwxyz',
      created_at: new Date().toISOString(),
      expires_at: futureExpiry,
    });

    renderWithProviders(<ImageGenerateView />);
    await screen.findByDisplayValue('openai/gpt-image-1.5');

    await user.type(screen.getByLabelText('Chiave API del progetto'), 'envai_sk_test_123');
    await user.type(screen.getByLabelText('Prompt'), 'Tab switch regression');

    const countInput = screen.getByLabelText('number_of_images') as HTMLInputElement;
    await user.type(countInput, '2');
    expect(countInput.value).toBe('2');

    await user.clear(countInput);
    await user.type(countInput, '2.5');
    expect(countInput.value).toBe('2.5');
    expect(countInput).toHaveAttribute('aria-invalid', 'true');
    expect(
      screen.getByText('number_of_images deve essere un numero intero tra 1 e 4.'),
    ).toBeInTheDocument();

    await user.click(screen.getByRole('tab', { name: 'JSON' }));
    const jsonBox = screen.getByLabelText('Richiesta JSON canonica') as HTMLTextAreaElement;
    expect(JSON.parse(jsonBox.value).model_settings).toEqual({ number_of_images: '2.5' });

    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    expect(submitMock).not.toHaveBeenCalled();

    await user.click(screen.getByRole('tab', { name: 'Modulo' }));
    const modelInput = screen.getByRole('combobox', { name: 'Modello' });
    await user.click(modelInput);
    await user.click(screen.getByRole('option', { name: 'recraft-ai/recraft-v4-svg' }));
    expect((screen.getByLabelText('number_of_images') as HTMLInputElement).value).toBe('2.5');
    expect(
      screen.getByText('number_of_images deve essere un numero intero tra 1 e 6.'),
    ).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    expect(submitMock).not.toHaveBeenCalled();

    await user.click(screen.getByRole('tab', { name: 'JSON' }));
    fireEvent.change(screen.getByLabelText('Richiesta JSON canonica'), {
      target: {
        value: JSON.stringify({
          model: 'openai/gpt-image-1.5',
          prompt: 'Tab switch regression',
          webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
          model_settings: { number_of_images: 4 },
        }),
      },
    });

    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    await waitFor(() => expect(submitMock).toHaveBeenCalledTimes(1));
    expect(submitMock.mock.calls[0]?.[0]?.payload.model_settings).toEqual({ number_of_images: 4 });
    expect(
      Number.isSafeInteger(submitMock.mock.calls[0]?.[0]?.payload.model_settings?.number_of_images),
    ).toBe(true);

    await user.click(screen.getByRole('tab', { name: 'Modulo' }));
    const nextCountInput = screen.getByLabelText('number_of_images') as HTMLInputElement;
    await user.clear(nextCountInput);
    await user.type(nextCountInput, 'bad');
    await user.click(screen.getByRole('tab', { name: 'JSON' }));
    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    expect(submitMock).toHaveBeenCalledTimes(1);

    fireEvent.change(screen.getByLabelText('Richiesta JSON canonica'), {
      target: {
        value: JSON.stringify({
          model: 'openai/gpt-image-1.5',
          prompt: 'Tab switch regression',
          webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
        }),
      },
    });
    await user.click(screen.getByRole('button', { name: 'Genera immagine' }));
    await waitFor(() => expect(submitMock).toHaveBeenCalledTimes(2));
    expect(submitMock.mock.calls[1]?.[0]?.payload.model_settings).toBeUndefined();
  });
});
