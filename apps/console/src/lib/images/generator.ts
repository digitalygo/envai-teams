import {
  imageGenerationAcceptedRecordSchema,
  imageGenerationRequestSchema,
  imageUploadRecordSchema,
  type ImageGenerationAcceptedRecord,
  type ImageGenerationRequest,
  type ImageUploadRecord,
  type InputImage,
  type ModelCatalogEntry,
  type ModelSetting,
} from '@/lib/images/schemas';

export type ImageInputMode = 'none' | 'single' | 'list';

export type DraftInputItem = {
  type: 'url' | 'upload_id';
  payload: string;
  reference: string;
  uploadedFilename?: string;
};

export type ImageGenerationDraft = {
  model: string;
  prompt: string;
  providers: string[];
  aspectRatio: string;
  resolution: string;
  format: string;
  quality: string;
  width: string;
  height: string;
  modelSettings: Record<string, unknown>;
  inputMode: ImageInputMode;
  inputImage: DraftInputItem;
  maskImage: DraftInputItem | null;
  objectsImage: DraftInputItem | null;
  inputImages: DraftInputItem[];
};

export function emptyDraftInputItem(): DraftInputItem {
  return {
    type: 'url',
    payload: '',
    reference: '',
  };
}

export function createEmptyImageDraft(model = ''): ImageGenerationDraft {
  return {
    model,
    prompt: '',
    providers: [],
    aspectRatio: '',
    resolution: '',
    format: '',
    quality: '',
    width: '',
    height: '',
    modelSettings: {},
    inputMode: 'none',
    inputImage: emptyDraftInputItem(),
    maskImage: null,
    objectsImage: null,
    inputImages: [],
  };
}

function toInputImage(item: DraftInputItem): InputImage | null {
  const payload = item.payload.trim();
  if (payload === '') {
    return null;
  }
  const ref = item.reference.trim();
  return {
    type: item.type,
    payload,
    ...(ref === '' ? {} : { reference: ref }),
  };
}

function fromInputImage(input: InputImage): DraftInputItem {
  return {
    type: input.type === 'upload_id' ? 'upload_id' : 'url',
    payload: input.payload,
    reference: input.reference ?? '',
  };
}

export function draftToRequestPayload(
  draft: ImageGenerationDraft,
  webhookUrl: string,
): Record<string, unknown> {
  const payload: Record<string, unknown> = {
    model: draft.model.trim(),
    prompt: draft.prompt,
    webhook_url: webhookUrl,
  };

  if (draft.providers.length > 0) {
    payload.providers = draft.providers;
  }
  if (draft.aspectRatio !== '') {
    payload.aspect_ratio = draft.aspectRatio;
  }
  if (draft.resolution !== '') {
    payload.resolution = draft.resolution;
  }
  if (draft.format !== '') {
    payload.format = draft.format;
  }
  if (draft.quality.trim() !== '') {
    const parsedQuality = Number(draft.quality.trim());
    payload.quality = Number.isFinite(parsedQuality) ? parsedQuality : draft.quality.trim();
  }
  if (draft.width.trim() !== '' || draft.height.trim() !== '') {
    const width = Number(draft.width.trim());
    const height = Number(draft.height.trim());
    payload.dimensions = {
      width: Number.isFinite(width) ? width : draft.width.trim(),
      height: Number.isFinite(height) ? height : draft.height.trim(),
    };
  }
  if (Object.keys(draft.modelSettings).length > 0) {
    payload.model_settings = draft.modelSettings;
  }
  if (draft.inputMode === 'single') {
    const main = toInputImage(draft.inputImage);
    if (main !== null) {
      payload.input_image = main;
    }
    if (draft.maskImage !== null) {
      const mask = toInputImage(draft.maskImage);
      if (mask !== null) {
        payload.mask_image = mask;
      }
    }
    if (draft.objectsImage !== null) {
      const objects = toInputImage(draft.objectsImage);
      if (objects !== null) {
        payload.objects_image = objects;
      }
    }
  } else if (draft.inputMode === 'list') {
    const items = draft.inputImages
      .map(toInputImage)
      .filter((item): item is InputImage => item !== null);
    if (items.length > 0) {
      payload.input_images = items;
    }
  }
  return payload;
}

export function parseJsonToDraft(
  jsonText: string,
):
  | { ok: true; draft: ImageGenerationDraft; request: ImageGenerationRequest }
  | { ok: false; error: string } {
  let raw: unknown;
  try {
    raw = JSON.parse(jsonText);
  } catch {
    return { ok: false, error: 'Sintassi JSON non valida.' };
  }
  const parsed = imageGenerationRequestSchema.safeParse(raw);
  if (!parsed.success) {
    return {
      ok: false,
      error: parsed.error.issues[0]?.message ?? 'Struttura JSON non valida.',
    };
  }
  const req = parsed.data;
  let inputMode: ImageInputMode = 'none';
  if (req.input_images !== undefined) {
    inputMode = 'list';
  } else if (req.input_image !== undefined) {
    inputMode = 'single';
  }

  const draft: ImageGenerationDraft = {
    model: req.model,
    prompt: req.prompt,
    providers: req.providers ?? [],
    aspectRatio: req.aspect_ratio ?? '',
    resolution: req.resolution ?? '',
    format: req.format ?? '',
    quality: req.quality !== undefined ? String(req.quality) : '',
    width: req.dimensions !== undefined ? String(req.dimensions.width) : '',
    height: req.dimensions !== undefined ? String(req.dimensions.height) : '',
    modelSettings: req.model_settings ?? {},
    inputMode,
    inputImage:
      req.input_image !== undefined ? fromInputImage(req.input_image) : emptyDraftInputItem(),
    maskImage: req.mask_image !== undefined ? fromInputImage(req.mask_image) : null,
    objectsImage: req.objects_image !== undefined ? fromInputImage(req.objects_image) : null,
    inputImages: req.input_images !== undefined ? req.input_images.map(fromInputImage) : [],
  };

  return { ok: true, draft, request: req };
}

export function findIncompatibleModelFields(
  draft: ImageGenerationDraft,
  nextModel: ModelCatalogEntry | undefined,
): { incompatibleProviders: string[]; incompatibleSettingKeys: string[] } {
  if (nextModel === undefined) {
    return {
      incompatibleProviders: [...draft.providers],
      incompatibleSettingKeys: Object.keys(draft.modelSettings),
    };
  }
  const allowedProviders = new Set(nextModel.providers);
  const allowedSettings = new Set(nextModel.model_settings.map((setting) => setting.key));
  return {
    incompatibleProviders: draft.providers.filter((provider) => !allowedProviders.has(provider)),
    incompatibleSettingKeys: Object.keys(draft.modelSettings).filter(
      (key) => !allowedSettings.has(key),
    ),
  };
}

export function clearIncompatibleModelFields(
  draft: ImageGenerationDraft,
  nextModel: ModelCatalogEntry | undefined,
): ImageGenerationDraft {
  if (nextModel === undefined) {
    return {
      ...draft,
      providers: [],
      modelSettings: {},
    };
  }
  const allowedProviders = new Set(nextModel.providers);
  const allowedSettings = new Set(nextModel.model_settings.map((setting) => setting.key));
  const nextSettings: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(draft.modelSettings)) {
    if (allowedSettings.has(key)) {
      nextSettings[key] = value;
    }
  }
  return {
    ...draft,
    providers: draft.providers.filter((provider) => allowedProviders.has(provider)),
    modelSettings: nextSettings,
  };
}

export function isIntegerModelSettingType(type: string): boolean {
  return type === 'integer' || type === 'int';
}

export type IntegerModelSettingParseResult =
  { kind: 'empty' } | { kind: 'valid'; value: number } | { kind: 'invalid'; message: string };

const integerInputPattern = /^-?\d+$/;

export function formatIntegerRangeError(
  key: string,
  range: readonly [number, number] | null | undefined,
): string {
  if (range !== null && range !== undefined) {
    return `${key} deve essere un numero intero tra ${range[0]} e ${range[1]}.`;
  }
  return `${key} deve essere un numero intero valido.`;
}

export function parseIntegerModelSettingInput(
  raw: string,
  setting: Pick<ModelSetting, 'key' | 'range'>,
): IntegerModelSettingParseResult {
  const trimmed = raw.trim();
  if (trimmed === '') {
    return { kind: 'empty' };
  }
  if (!integerInputPattern.test(trimmed)) {
    return { kind: 'invalid', message: formatIntegerRangeError(setting.key, setting.range) };
  }
  const parsed = Number(trimmed);
  if (!Number.isSafeInteger(parsed)) {
    return { kind: 'invalid', message: formatIntegerRangeError(setting.key, setting.range) };
  }
  const normalized = Object.is(parsed, -0) ? 0 : parsed;
  if (
    setting.range !== null &&
    setting.range !== undefined &&
    (normalized < setting.range[0] || normalized > setting.range[1])
  ) {
    return { kind: 'invalid', message: formatIntegerRangeError(setting.key, setting.range) };
  }
  return { kind: 'valid', value: normalized };
}

export function validateIntegerModelSettingValue(
  value: unknown,
  setting: Pick<ModelSetting, 'key' | 'range'>,
): string | null {
  if (value === undefined) {
    return null;
  }
  if (typeof value !== 'number' || !Number.isSafeInteger(value)) {
    return formatIntegerRangeError(setting.key, setting.range);
  }
  if (
    setting.range !== null &&
    setting.range !== undefined &&
    (value < setting.range[0] || value > setting.range[1])
  ) {
    return formatIntegerRangeError(setting.key, setting.range);
  }
  return null;
}

export function validateModelSettingsForModel(
  modelSettings: Record<string, unknown>,
  model: ModelCatalogEntry | undefined,
): Record<string, string> {
  if (model === undefined) {
    return {};
  }
  const errors: Record<string, string> = {};
  for (const setting of model.model_settings) {
    if (!isIntegerModelSettingType(setting.type)) {
      continue;
    }
    const err = validateIntegerModelSettingValue(modelSettings[setting.key], setting);
    if (err !== null) {
      errors[setting.key] = err;
    }
  }
  return errors;
}

export function clearDraftUploadBindings(draft: ImageGenerationDraft): ImageGenerationDraft {
  const clearItem = (item: DraftInputItem): DraftInputItem =>
    item.type === 'upload_id' ? emptyDraftInputItem() : item;
  return {
    ...draft,
    inputImage: clearItem(draft.inputImage),
    maskImage: draft.maskImage === null ? null : clearItem(draft.maskImage),
    objectsImage: draft.objectsImage === null ? null : clearItem(draft.objectsImage),
    inputImages: draft.inputImages.map(clearItem),
  };
}

export type ImageGeneratorErrorKind =
  | 'unauthenticated'
  | 'billing'
  | 'conflict'
  | 'validation'
  | 'rateLimit'
  | 'unavailable'
  | 'network'
  | 'server'
  | 'aborted';

export class ImageGeneratorError extends Error {
  readonly kind: ImageGeneratorErrorKind;
  readonly status: number | null;
  readonly uncertainOutcome: boolean;
  readonly messageText: string | null;

  constructor(
    kind: ImageGeneratorErrorKind,
    status: number | null = null,
    uncertainOutcome = false,
    messageText: string | null = null,
  ) {
    super(kind);
    this.name = 'ImageGeneratorError';
    this.kind = kind;
    this.status = status;
    this.uncertainOutcome = uncertainOutcome;
    this.messageText = messageText;
  }
}

function mapStatusToKind(status: number): ImageGeneratorErrorKind {
  switch (status) {
    case 401:
      return 'unauthenticated';
    case 402:
      return 'billing';
    case 409:
      return 'conflict';
    case 422:
      return 'validation';
    case 429:
      return 'rateLimit';
    case 503:
      return 'unavailable';
    default:
      return 'server';
  }
}

async function extractErrorMessage(response: Response): Promise<string | null> {
  try {
    const data: unknown = await response.json();
    if (typeof data === 'object' && data !== null) {
      const record = data as Record<string, unknown>;
      if (typeof record.message === 'string' && record.message.trim() !== '') {
        return record.message;
      }
      if (typeof record.error === 'object' && record.error !== null) {
        const err = record.error as Record<string, unknown>;
        if (typeof err.message === 'string' && err.message.trim() !== '') {
          return err.message;
        }
      }
    }
  } catch {
    return null;
  }
  return null;
}

export async function uploadInputImage(args: {
  apiKey: string;
  projectId: string;
  file: File;
  signal?: AbortSignal;
}): Promise<ImageUploadRecord> {
  if (args.apiKey.trim() === '' || /[\r\n]/.test(args.apiKey) || args.projectId.trim() === '') {
    throw new ImageGeneratorError('validation');
  }
  const formData = new FormData();
  formData.append('file', args.file);

  let response: Response;
  try {
    response = await fetch('/api/v1/images/uploads', {
      method: 'POST',
      credentials: 'omit',
      cache: 'no-store',
      redirect: 'error',
      referrerPolicy: 'no-referrer',
      signal: args.signal,
      headers: {
        Authorization: `Bearer ${args.apiKey.trim()}`,
        'X-Envai-Project-Id': args.projectId,
        Accept: 'application/json',
      },
      body: formData,
    });
  } catch {
    throw new ImageGeneratorError(args.signal?.aborted ? 'aborted' : 'network', null, false);
  }

  if (!response.ok) {
    const message = await extractErrorMessage(response);
    throw new ImageGeneratorError(
      mapStatusToKind(response.status),
      response.status,
      false,
      message,
    );
  }

  const json: unknown = await response.json();
  const payload =
    typeof json === 'object' && json !== null && 'data' in json
      ? (json as { data: unknown }).data
      : json;
  return imageUploadRecordSchema.parse(payload);
}

export async function submitImageGeneration(args: {
  apiKey: string;
  projectId: string;
  payload: ImageGenerationRequest;
  idempotencyKey: string;
  signal?: AbortSignal;
}): Promise<ImageGenerationAcceptedRecord> {
  if (
    args.apiKey.trim() === '' ||
    /[\r\n]/.test(args.apiKey) ||
    args.projectId.trim() === '' ||
    args.idempotencyKey.trim() === ''
  ) {
    throw new ImageGeneratorError('validation');
  }

  let response: Response;
  try {
    response = await fetch('/api/v1/images/generations', {
      method: 'POST',
      credentials: 'omit',
      cache: 'no-store',
      redirect: 'error',
      referrerPolicy: 'no-referrer',
      signal: args.signal,
      headers: {
        Authorization: `Bearer ${args.apiKey.trim()}`,
        'X-Envai-Project-Id': args.projectId,
        'Idempotency-Key': args.idempotencyKey,
        'Content-Type': 'application/json',
        Accept: 'application/json',
      },
      body: JSON.stringify(args.payload),
    });
  } catch {
    const aborted = args.signal?.aborted ?? false;
    throw new ImageGeneratorError(aborted ? 'aborted' : 'network', null, !aborted);
  }

  if (!response.ok) {
    const message = await extractErrorMessage(response);
    const kind = mapStatusToKind(response.status);
    const uncertainOutcome = response.status >= 500;
    throw new ImageGeneratorError(kind, response.status, uncertainOutcome, message);
  }

  const json: unknown = await response.json();
  const payload =
    typeof json === 'object' && json !== null && 'data' in json
      ? (json as { data: unknown }).data
      : json;
  return imageGenerationAcceptedRecordSchema.parse(payload);
}
