import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  clearDraftUploadBindings,
  clearIncompatibleModelFields,
  createEmptyImageDraft,
  draftToRequestPayload,
  findIncompatibleModelFields,
  ImageGeneratorError,
  parseJsonToDraft,
  submitImageGeneration,
  uploadInputImage,
} from '@/lib/images/generator';
import { imageGenerationStatusRecordSchema, type ModelCatalogEntry } from '@/lib/images/schemas';
import {
  ArtifactFetchError,
  fetchArtifactBlob,
  getImageGenerationStatus,
  getImageHistoryRecord,
  listImageGenerations,
  listImageModels,
  validateArtifactDownloadUrl,
} from '@/lib/images/service';
import { apiClient } from '@/lib/api/client';

describe('images service and generator transport', () => {
  const originalFetch = globalThis.fetch;

  beforeEach(() => {
    vi.restoreAllMocks();
  });

  afterEach(() => {
    globalThis.fetch = originalFetch;
  });

  it('validates same-origin signed artifact download URLs strictly', () => {
    const origin = 'https://console.envai.test';
    expect(
      validateArtifactDownloadUrl(
        '/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1',
        origin,
      ),
    ).toBe('/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1');

    expect(
      validateArtifactDownloadUrl(
        'https://console.envai.test/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1',
        origin,
      ),
    ).toBe('/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1');

    expect(
      validateArtifactDownloadUrl(
        'https://evil.example/api/v1/artifacts/download?generation=1&artifact=2&signature=3',
        origin,
      ),
    ).toBeNull();
    expect(
      validateArtifactDownloadUrl('/api/v1/other?generation=1&artifact=2&signature=3', origin),
    ).toBeNull();
    expect(
      validateArtifactDownloadUrl('/api/v1/artifacts/download?generation=1', origin),
    ).toBeNull();
    expect(validateArtifactDownloadUrl(null, origin)).toBeNull();
  });

  it('fetches artifact blob with no-store, redirect error, and MIME validation', async () => {
    const blobData = new Blob(['png-bytes'], { type: 'image/png' });
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(blobData, {
        status: 200,
        headers: { 'Content-Type': 'image/png' },
      }),
    );
    globalThis.fetch = fetchMock;

    const result = await fetchArtifactBlob(
      '/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1',
      undefined,
      'https://console.envai.test',
    );
    expect(result.mimeType).toBe('image/png');
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1',
      expect.objectContaining({
        method: 'GET',
        cache: 'no-store',
        redirect: 'error',
        credentials: 'same-origin',
      }),
    );

    globalThis.fetch = vi.fn().mockResolvedValue(new Response('not found', { status: 404 }));
    await expect(
      fetchArtifactBlob(
        '/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1',
        undefined,
        'https://console.envai.test',
      ),
    ).rejects.toMatchObject({ reason: 'not_found', status: 404 });

    globalThis.fetch = vi.fn().mockResolvedValue(
      new Response('<html>bad</html>', {
        status: 200,
        headers: { 'Content-Type': 'text/html' },
      }),
    );
    await expect(
      fetchArtifactBlob(
        '/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1',
        undefined,
        'https://console.envai.test',
      ),
    ).rejects.toBeInstanceOf(ArtifactFetchError);
  });

  it('synchronizes draft and JSON with validation and model compatibility checks', () => {
    const draft = createEmptyImageDraft('google/nano-banana-2');
    draft.prompt = 'Sunset over Alps';
    draft.providers = ['replicate', 'fal'];
    draft.aspectRatio = '16:9';
    draft.quality = '90';
    draft.modelSettings = { seed: 42, safety_tolerance: 2 };
    draft.inputMode = 'single';
    draft.inputImage = {
      type: 'upload_id',
      payload: 'upl_01j5abcdefghjkmnpqrstvwxyz',
      reference: 'ref1',
    };

    const payload = draftToRequestPayload(
      draft,
      'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
    );
    const parsed = parseJsonToDraft(JSON.stringify(payload));
    expect(parsed.ok).toBe(true);
    if (parsed.ok) {
      expect(parsed.draft.model).toBe('google/nano-banana-2');
      expect(parsed.draft.prompt).toBe('Sunset over Alps');
      expect(parsed.draft.modelSettings).toEqual({ seed: 42, safety_tolerance: 2 });
      expect(parsed.draft.inputMode).toBe('single');
    }

    expect(parseJsonToDraft('{bad json').ok).toBe(false);
    expect(parseJsonToDraft(JSON.stringify({ ...payload, extra: true })).ok).toBe(false);

    const nextModel: ModelCatalogEntry = {
      model: 'openai/gpt-image-1.5',
      providers: ['openai'],
      price_classes: [],
      model_settings: [{ key: 'seed', type: 'integer', providers: ['openai'] }],
    };
    expect(findIncompatibleModelFields(draft, nextModel)).toEqual({
      incompatibleProviders: ['replicate', 'fal'],
      incompatibleSettingKeys: ['safety_tolerance'],
    });

    const cleaned = clearIncompatibleModelFields(draft, nextModel);
    expect(cleaned.providers).toEqual([]);
    expect(cleaned.modelSettings).toEqual({ seed: 42 });

    const unbound = clearDraftUploadBindings(draft);
    expect(unbound.inputImage.payload).toBe('');
  });

  it('sends upload and generation with Bearer auth, credentials omit, redirect error, and idempotency', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          data: {
            id: 'upl_01j5abcdefghjkmnpqrstvwxyz',
            mime_type: 'image/png',
            size: 100,
            original_filename: 'ref.png',
            expires_at: '2026-11-23T14:00:00+00:00',
            created_at: '2026-11-23T12:00:00+00:00',
          },
        }),
        { status: 201, headers: { 'Content-Type': 'application/json' } },
      ),
    );
    globalThis.fetch = fetchMock;

    const file = new File(['abc'], 'ref.png', { type: 'image/png' });
    const uploaded = await uploadInputImage({
      apiKey: 'envai_sk_secret',
      projectId: 'prj_1',
      file,
    });
    expect(uploaded.id).toBe('upl_01j5abcdefghjkmnpqrstvwxyz');
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/images/uploads',
      expect.objectContaining({
        method: 'POST',
        credentials: 'omit',
        redirect: 'error',
        cache: 'no-store',
        headers: expect.objectContaining({
          Authorization: 'Bearer envai_sk_secret',
          'X-Envai-Project-Id': 'prj_1',
        }),
      }),
    );

    globalThis.fetch = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ error: { message: 'Insufficient credit' } }), {
        status: 402,
        headers: { 'Content-Type': 'application/json' },
      }),
    );
    await expect(
      submitImageGeneration({
        apiKey: 'envai_sk_secret',
        projectId: 'prj_1',
        payload: {
          model: 'google/nano-banana-2',
          prompt: 'test',
          webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
        },
        idempotencyKey: 'idem-1',
      }),
    ).rejects.toMatchObject({
      kind: 'billing',
      status: 402,
      uncertainOutcome: false,
    });

    globalThis.fetch = vi.fn().mockRejectedValue(new TypeError('network down'));
    await expect(
      submitImageGeneration({
        apiKey: 'envai_sk_secret',
        projectId: 'prj_1',
        payload: {
          model: 'google/nano-banana-2',
          prompt: 'test',
          webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
        },
        idempotencyKey: 'idem-2',
      }),
    ).rejects.toBeInstanceOf(ImageGeneratorError);
  });

  it('calls session-authenticated history, status, and model catalog endpoints', async () => {
    const getSpy = vi.spyOn(apiClient, 'get').mockResolvedValueOnce({
      data: { data: [], meta: { next_cursor: null } },
    });
    const scope = { companyId: 'cmp_1', projectId: 'prj_1' };

    const list = await listImageGenerations(
      scope,
      { status: '', model: '', createdAfter: '', createdBefore: '' },
      null,
    );
    expect(list.data).toEqual([]);
    expect(getSpy).toHaveBeenCalledWith(
      '/images/generations',
      expect.objectContaining({ headers: { 'X-Envai-Project-Id': 'prj_1' } }),
    );

    getSpy.mockResolvedValueOnce({
      data: {
        data: {
          id: 'igr_1',
          project_id: 'prj_1',
          model: 'google/nano-banana-2',
          provider: 'replicate',
          status: 'succeeded',
          created_at: '2026-11-23T10:00:00Z',
          submitted_at: null,
          completed_at: null,
          expires_at: '2026-11-23T12:00:00Z',
          queue_ms: null,
          run_ms: null,
          total_ms: null,
          cost: null,
        },
      },
    });
    const history = await getImageHistoryRecord(scope, 'igr_1');
    expect(history.id).toBe('igr_1');

    getSpy.mockResolvedValueOnce({
      data: {
        data: {
          id: 'igr_1',
          status: 'succeeded',
          provider: 'replicate',
          initial_provider: 'replicate',
          routed: false,
          model: 'google/nano-banana-2',
          created_at: '2026-11-23T10:00:00Z',
          submitted_at: null,
          completed_at: null,
          expires_at: '2026-11-23T12:00:00Z',
        },
      },
    });
    const status = await getImageGenerationStatus(scope, 'igr_1');
    expect(status.status).toBe('succeeded');
    expect(getSpy).toHaveBeenLastCalledWith(
      '/images/generations/igr_1',
      expect.objectContaining({
        params: { require_encryption: '1' },
      }),
    );
    expect(getSpy).toHaveBeenLastCalledWith(
      '/images/generations/igr_1',
      expect.objectContaining({
        params: { require_encryption: '1' },
        headers: { 'X-Envai-Project-Id': 'prj_1' },
      }),
    );

    getSpy.mockResolvedValueOnce({ data: { data: [] } });
    const models = await listImageModels(scope);
    expect(models).toEqual([]);
  });

  it('parses 200 priced completed status with decimal string cost_usd, legacy numeric, or absent, and rejects malformed values', async () => {
    const baseStatus = {
      id: 'igr_01j5syntheticstatus0000000',
      status: 'succeeded' as const,
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: 'recraft-ai/recraft-v4-svg',
      created_at: '2026-11-25T10:00:00+00:00',
      submitted_at: '2026-11-25T10:00:01+00:00',
      completed_at: '2026-11-25T10:00:05+00:00',
      expires_at: '2026-11-25T12:00:00+00:00',
      result: {
        prompt: 'Invented geometric emblem',
      },
      files: [
        {
          artifact_id: 'art_01j5syntheticwebp000000000',
          mime_type: 'image/webp',
          size: 512,
          download_url:
            '/api/v1/artifacts/download?generation=igr_01j5syntheticstatus0000000&artifact=art_01j5syntheticwebp000000000&signature=sig_synthetic_1',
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
    };

    const getSpy = vi.spyOn(apiClient, 'get').mockResolvedValueOnce({
      data: {
        data: {
          ...baseStatus,
          cost_usd: '0.04000000',
        },
      },
    });
    const scope = { companyId: 'cmp_1', projectId: 'prj_1' };
    const stringParsed = await getImageGenerationStatus(scope, baseStatus.id);
    expect(stringParsed.cost_usd).toBe('0.04000000');
    expect(typeof stringParsed.cost_usd).toBe('string');
    expect(stringParsed.files?.[0]?.mime_type).toBe('image/webp');
    expect(getSpy).toHaveBeenCalledTimes(1);

    const integerStringParsed = imageGenerationStatusRecordSchema.parse({
      ...baseStatus,
      cost_usd: '0',
    });
    expect(integerStringParsed.cost_usd).toBe('0');

    const numericParsed = imageGenerationStatusRecordSchema.parse({
      ...baseStatus,
      cost_usd: 0.04,
    });
    expect(numericParsed.cost_usd).toBe(0.04);
    expect(typeof numericParsed.cost_usd).toBe('number');

    const zeroNumericParsed = imageGenerationStatusRecordSchema.parse({
      ...baseStatus,
      cost_usd: 0,
    });
    expect(zeroNumericParsed.cost_usd).toBe(0);

    const absentParsed = imageGenerationStatusRecordSchema.parse(baseStatus);
    expect(absentParsed.cost_usd).toBeUndefined();
    expect('cost_usd' in absentParsed).toBe(false);

    const malformedValues: unknown[] = [
      '',
      '  0.04 ',
      '.5',
      '1.',
      '1e-5',
      '0.04 USD',
      '0,04',
      '-0.04',
      '+0.04',
      'NaN',
      'Infinity',
      -0.04,
      Number.NaN,
      Number.POSITIVE_INFINITY,
      Number.NEGATIVE_INFINITY,
      null,
      true,
      {},
      [],
    ];
    for (const invalidCost of malformedValues) {
      expect(
        imageGenerationStatusRecordSchema.safeParse({
          ...baseStatus,
          cost_usd: invalidCost,
        }).success,
      ).toBe(false);
    }
  });

  it('normalizes Laravel empty error.meta array to {} while preserving object metadata and rejecting non-empty arrays or arbitrary types', async () => {
    const failedBase = {
      id: 'igr_01j5syntheticfailed00000000',
      status: 'failed' as const,
      provider: 'openai',
      initial_provider: 'openai',
      routed: false,
      model: 'openai/gpt-image-1.5',
      created_at: '2026-11-25T10:00:00+00:00',
      submitted_at: '2026-11-25T10:00:01+00:00',
      completed_at: '2026-11-25T10:00:04+00:00',
      expires_at: '2026-11-25T12:00:00+00:00',
      usage: {
        schema_version: 1,
        attempts_total: 1,
        attempts_priced: 0,
      },
    };

    const getSpy = vi.spyOn(apiClient, 'get').mockResolvedValueOnce({
      data: {
        data: {
          ...failedBase,
          error: {
            code: 'provider_rejected',
            message: 'Prompt rejected by upstream safety filter',
            meta: [],
          },
        },
      },
    });
    const scope = { companyId: 'cmp_1', projectId: 'prj_1' };
    const parsedFromApi = await getImageGenerationStatus(scope, failedBase.id);
    expect(getSpy).toHaveBeenCalledTimes(1);
    expect(parsedFromApi.status).toBe('failed');
    expect(parsedFromApi.error).toEqual({
      code: 'provider_rejected',
      message: 'Prompt rejected by upstream safety filter',
      meta: {},
    });

    const objectMeta = imageGenerationStatusRecordSchema.parse({
      ...failedBase,
      error: {
        code: 'partial_warning',
        message: 'Retried once',
        meta: { attempt: 2, provider_code: 'rate_limit' },
      },
    });
    expect(objectMeta.error).toEqual({
      code: 'partial_warning',
      message: 'Retried once',
      meta: { attempt: 2, provider_code: 'rate_limit' },
    });

    const omittedMeta = imageGenerationStatusRecordSchema.parse({
      ...failedBase,
      error: {
        code: 'timeout',
        message: 'Timed out',
      },
    });
    expect(omittedMeta.error).toEqual({
      code: 'timeout',
      message: 'Timed out',
    });

    const invalidMetas: unknown[] = [['unexpected'], [1], null, 'meta', 42, true];
    for (const invalidMeta of invalidMetas) {
      expect(
        imageGenerationStatusRecordSchema.safeParse({
          ...failedBase,
          error: {
            code: 'provider_rejected',
            message: 'Failed',
            meta: invalidMeta,
          },
        }).success,
      ).toBe(false);
    }
  });
});
