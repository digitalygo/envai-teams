import { z } from 'zod';

export const imageLifecycleStatuses = [
  'accepted',
  'submitted',
  'queued',
  'processing',
  'succeeded',
  'failed',
  'cancelled',
] as const;

export type ImageLifecycleStatus = (typeof imageLifecycleStatuses)[number];

export const imageInProgressStatuses: readonly ImageLifecycleStatus[] = [
  'accepted',
  'submitted',
  'queued',
  'processing',
];

export const imageStatusFilterValues = [
  'in_progress',
  'expired_without_result',
  ...imageLifecycleStatuses,
] as const;

export type ImageStatusFilter = (typeof imageStatusFilterValues)[number];

export const imageHistoryCostSchema = z.object({
  amount: z.string(),
  currency: z.string(),
});

export type ImageHistoryCost = z.infer<typeof imageHistoryCostSchema>;

export const imageHistoryRowSchema = z.object({
  id: z.string(),
  project_id: z.string(),
  model: z.string(),
  provider: z.string().nullable(),
  status: z.enum(imageLifecycleStatuses),
  created_at: z.string(),
  submitted_at: z.string().nullable(),
  completed_at: z.string().nullable(),
  expires_at: z.string(),
  queue_ms: z.number().int().nullable(),
  run_ms: z.number().int().nullable(),
  total_ms: z.number().int().nullable(),
  cost: imageHistoryCostSchema.nullable(),
});

export type ImageHistoryRow = z.infer<typeof imageHistoryRowSchema>;

export const imageHistoryPageSchema = z.object({
  data: z.array(imageHistoryRowSchema),
  meta: z.object({
    next_cursor: z.string().nullable(),
  }),
});

export type ImageHistoryPage = z.infer<typeof imageHistoryPageSchema>;

export const imageResultFileSchema = z.object({
  artifact_id: z.string(),
  mime_type: z.string(),
  size: z.number().int(),
  download_url: z.string().nullable(),
});

export type ImageResultFile = z.infer<typeof imageResultFileSchema>;

const decimalCostStringSchema = z.string().regex(/^\d+(?:\.\d+)?$/);

const errorMetaSchema = z.preprocess(
  (value) => (Array.isArray(value) && value.length === 0 ? {} : value),
  z.record(z.string(), z.unknown()),
);

export const imageGenerationStatusRecordSchema = z.object({
  id: z.string(),
  status: z.enum(imageLifecycleStatuses),
  provider: z.string(),
  initial_provider: z.string(),
  routed: z.boolean(),
  model: z.string(),
  created_at: z.string(),
  submitted_at: z.string().nullable(),
  completed_at: z.string().nullable(),
  expires_at: z.string(),
  result: z.record(z.string(), z.unknown()).optional(),
  error: z
    .object({
      code: z.string().optional(),
      message: z.string().optional(),
      meta: errorMetaSchema.optional(),
    })
    .optional(),
  files: z.array(imageResultFileSchema).optional(),
  price: z
    .object({
      amount: z.string(),
      currency: z.string(),
      source: z.string(),
    })
    .optional(),
  usage: z
    .object({
      schema_version: z.number().int(),
      attempts_total: z.number().int(),
      attempts_priced: z.number().int(),
    })
    .optional(),
  cost_usd: z.union([z.number().finite().nonnegative(), decimalCostStringSchema]).optional(),
  duration_ms: z.number().int().optional(),
});

export type ImageGenerationStatusRecord = z.infer<typeof imageGenerationStatusRecordSchema>;

export const modelPriceClassSchema = z.object({
  key: z.string(),
  label: z.string(),
  providers_count: z.number().int(),
  average_price: z.object({
    amount: z.string().nullable(),
    currency: z.string().nullable(),
  }),
});

export const modelSettingSchema = z.object({
  key: z.string(),
  type: z.string(),
  providers: z.array(z.string()),
  default: z.unknown().optional(),
  enum: z.array(z.string()).nullable().optional(),
  range: z.tuple([z.number(), z.number()]).nullable().optional(),
  defaults_by_provider: z.record(z.string(), z.unknown()).nullable().optional(),
});

export type ModelSetting = z.infer<typeof modelSettingSchema>;

export const modelCatalogEntrySchema = z.object({
  model: z.string(),
  providers: z.array(z.string()),
  price_classes: z.array(modelPriceClassSchema),
  model_settings: z.array(modelSettingSchema),
});

export type ModelCatalogEntry = z.infer<typeof modelCatalogEntrySchema>;

export const modelCatalogListSchema = z.array(modelCatalogEntrySchema);

export const imageUploadRecordSchema = z.object({
  id: z.string(),
  mime_type: z.string(),
  size: z.number().int(),
  original_filename: z.string(),
  expires_at: z.string(),
  created_at: z.string(),
});

export type ImageUploadRecord = z.infer<typeof imageUploadRecordSchema>;

export const imageGenerationAcceptedRecordSchema = z.object({
  id: z.string(),
  status: z.enum(imageLifecycleStatuses),
  provider: z.string(),
  initial_provider: z.string(),
  routed: z.boolean(),
  model: z.string(),
  webhook_url: z.string(),
  status_url: z.string(),
  created_at: z.string(),
  expires_at: z.string(),
});

export type ImageGenerationAcceptedRecord = z.infer<typeof imageGenerationAcceptedRecordSchema>;

export const inputImageSchema = z
  .object({
    type: z.enum(['url', 'base64', 'upload_id']),
    payload: z.string().min(1).max(10_485_760),
    reference: z.string().max(255).nullable().optional(),
    mime_type: z.enum(['image/png', 'image/jpeg', 'image/webp']).nullable().optional(),
  })
  .strict();

export type InputImage = z.infer<typeof inputImageSchema>;

export const imageAspectRatios = [
  '1:1',
  '16:9',
  '9:16',
  '4:3',
  '3:4',
  '3:2',
  '2:3',
  '21:9',
  '9:21',
  'as_input_image',
] as const;

export const imageResolutions = ['0.5k', '1k', '2k', '3k', '4k'] as const;
export const imageFormats = ['png', 'jpeg', 'webp', 'svg'] as const;

export const imageGenerationRequestSchema = z
  .object({
    model: z.string().trim().min(1).max(255),
    prompt: z.string().trim().min(1).max(5000),
    webhook_url: z.string().url().max(2048),
    input_images: z.array(inputImageSchema).max(10).optional(),
    input_image: inputImageSchema.optional(),
    mask_image: inputImageSchema.optional(),
    objects_image: inputImageSchema.optional(),
    resolution: z.enum(imageResolutions).optional(),
    dimensions: z
      .object({
        width: z.number().int().min(1),
        height: z.number().int().min(1),
      })
      .strict()
      .optional(),
    aspect_ratio: z.enum(imageAspectRatios).optional(),
    format: z.enum(imageFormats).optional(),
    quality: z.number().int().min(1).max(100).optional(),
    model_settings: z.record(z.string(), z.unknown()).optional(),
    providers: z.array(z.string().min(1)).min(1).optional(),
  })
  .strict()
  .superRefine((data, ctx) => {
    if (data.input_image !== undefined && data.input_images !== undefined) {
      ctx.addIssue({
        code: 'custom',
        message: 'input_image e input_images sono mutuamente esclusivi',
        path: ['input_images'],
      });
    }
    if (
      (data.mask_image !== undefined || data.objects_image !== undefined) &&
      data.input_image === undefined
    ) {
      ctx.addIssue({
        code: 'custom',
        message: 'mask_image e objects_image richiedono input_image',
        path: ['input_image'],
      });
    }
    if (data.providers !== undefined && new Set(data.providers).size !== data.providers.length) {
      ctx.addIssue({
        code: 'custom',
        message: 'I provider devono essere distinti',
        path: ['providers'],
      });
    }
  });

export type ImageGenerationRequest = z.infer<typeof imageGenerationRequestSchema>;
