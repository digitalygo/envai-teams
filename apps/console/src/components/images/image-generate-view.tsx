'use client';

import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, OctagonX, RotateCw, Sparkles } from 'lucide-react';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { ImageArtifactPreview } from '@/components/images/image-artifact-preview';
import { ImageDraftEditor } from '@/components/images/image-draft-editor';
import { ImagesStatusBadge } from '@/components/images/images-status-badge';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { PasswordInput } from '@/components/ui/password-input';
import { ApiError } from '@/lib/api/errors';
import {
  buildLiveResultJson,
  buildPersistentSummaryJson,
  isMediaExpired,
  parseRequestedImageModel,
  projectStatusToSummaryRow,
} from '@/lib/images/filters';
import {
  clearDraftUploadBindings,
  clearIncompatibleModelFields,
  createEmptyImageDraft,
  draftToRequestPayload,
  ImageGeneratorError,
  submitImageGeneration,
  uploadInputImage,
  validateModelSettingsForModel,
  type ImageGenerationDraft,
} from '@/lib/images/generator';
import {
  imageGenerationRequestSchema,
  imageInProgressStatuses,
  type ImageGenerationAcceptedRecord,
  type ImageGenerationStatusRecord,
  type ImageHistoryRow,
  type ModelCatalogEntry,
} from '@/lib/images/schemas';
import {
  getImageGenerationStatus,
  getImageHistoryRecord,
  imageHistoryDetailQueryKey,
  imageModelsQueryKey,
  imageStatusDetailQueryKey,
  isDefinitiveAccessError,
  listImageModels,
} from '@/lib/images/service';
import { resolvePlatformWebhook } from '@/lib/images/webhook';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import { useProjectContext } from '@/lib/tenancy/project-context';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import { cn } from '@/lib/cn';

type SubmitFailureState = {
  message: string;
  retryable: boolean;
  uncertain: boolean;
};

type ResultTab = 'preview' | 'json';

function generateIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

function redactPolledStatus(record: ImageGenerationStatusRecord): ImageGenerationStatusRecord {
  if (
    record.result === undefined &&
    record.files === undefined &&
    record.error === undefined &&
    record.price === undefined &&
    record.usage === undefined &&
    record.cost_usd === undefined
  ) {
    return record;
  }
  return {
    ...record,
    result: undefined,
    files: undefined,
    error: undefined,
    price: undefined,
    usage: undefined,
    cost_usd: undefined,
  };
}

function ImageGeneratePanel({ scope, projectName }: { scope: TenancyScope; projectName: string }) {
  const t = useTranslations('images');
  const tc = useTranslations('common');
  const queryClient = useQueryClient();
  const searchParams = useSearchParams();
  const { hrefFor } = useProjectContext();

  const rawModelParams = searchParams.getAll('model');
  const paramKey = rawModelParams.join('\u0000');
  const requestedModel = useMemo(() => parseRequestedImageModel(searchParams), [searchParams]);

  const [apiKeyPresent, setApiKeyPresent] = useState(false);
  const [prevParamKey, setPrevParamKey] = useState(paramKey);
  const [draft, setDraft] = useState<ImageGenerationDraft>(() => createEmptyImageDraft());
  const [manualOverride, setManualOverride] = useState(false);
  const [jsonError, setJsonError] = useState<string | null>(null);

  if (prevParamKey !== paramKey) {
    setPrevParamKey(paramKey);
    setManualOverride(false);
    setDraft((current) => clearIncompatibleModelFields({ ...current, model: '' }, undefined));
  }
  const [submitting, setSubmitting] = useState(false);
  const [submitFailure, setSubmitFailure] = useState<SubmitFailureState | null>(null);
  const [accepted, setAccepted] = useState<ImageGenerationAcceptedRecord | null>(null);
  const [polledStatus, setPolledStatus] = useState<ImageGenerationStatusRecord | null>(null);
  const [pollError, setPollError] = useState<ApiError | null>(null);
  const [pollAccessDenied, setPollAccessDenied] = useState(false);
  const [pollingStopped, setPollingStopped] = useState(false);
  const [nowMs, setNowMs] = useState(() => Date.now());
  const [resultTab, setResultTab] = useState<ResultTab>('preview');

  const apiKeyInputRef = useRef<HTMLInputElement | null>(null);
  const submittingRef = useRef(false);
  const idempotencyKeyRef = useRef<string | null>(null);
  const lastPayloadHashRef = useRef<string | null>(null);
  const submitAbortRef = useRef<AbortController | null>(null);
  const pollAbortRef = useRef<AbortController | null>(null);
  const generationEpochRef = useRef(0);
  const pollDeniedEpochRef = useRef(0);
  const uploadControllersRef = useRef<Set<AbortController>>(new Set());
  const resultTablistRef = useRef<HTMLDivElement | null>(null);
  const resultTitleId = useId();
  const previewTabId = useId();
  const jsonTabId = useId();
  const previewPanelId = useId();
  const jsonPanelId = useId();

  const scopeKey = `${scope.companyId}:${scope.projectId}`;
  const webhookResolution = resolvePlatformWebhook();
  const webhookEnabled = webhookResolution.enabled;
  const webhookUrlForJson = webhookEnabled
    ? webhookResolution.url
    : 'https://example.invalid/api/v1/atp/v3/image-generations/notifications';
  const webhookDisplayValue = webhookEnabled
    ? webhookResolution.url
    : t('generate.webhookDisabledValue');

  const modelsQuery = useQuery<ModelCatalogEntry[], ApiError>({
    queryKey: imageModelsQueryKey(scope),
    queryFn: ({ signal }) => listImageModels(scope, signal),
    staleTime: 60_000,
  });

  useEffect(() => {
    const capturedInput = apiKeyInputRef.current;
    const controllers = uploadControllersRef.current;
    const submitController = submitAbortRef;
    const pollController = pollAbortRef;
    return () => {
      submitController.current?.abort();
      pollController.current?.abort();
      for (const controller of controllers) {
        controller.abort();
      }
      controllers.clear();
      if (capturedInput !== null) {
        capturedInput.value = '';
      }
    };
  }, []);

  const effectiveDraft = useMemo(() => {
    if (manualOverride) {
      return draft;
    }
    if (!modelsQuery.isSuccess) {
      return draft;
    }
    if (requestedModel.kind === 'requested') {
      const match = modelsQuery.data.find((entry) => entry.model === requestedModel.model);
      if (match !== undefined) {
        return clearIncompatibleModelFields({ ...draft, model: match.model }, match);
      }
      return clearIncompatibleModelFields({ ...draft, model: '' }, undefined);
    }
    if (requestedModel.kind === 'invalid') {
      return clearIncompatibleModelFields({ ...draft, model: '' }, undefined);
    }
    if (draft.model === '') {
      const first = modelsQuery.data[0];
      return first === undefined ? draft : { ...draft, model: first.model };
    }
    return draft;
  }, [draft, manualOverride, modelsQuery.data, modelsQuery.isSuccess, requestedModel]);

  const isManuallyOverridden = manualOverride && effectiveDraft.model.trim() !== '';

  const modelParamAlertMessage = useMemo(() => {
    if (isManuallyOverridden) {
      return null;
    }
    if (requestedModel.kind === 'invalid') {
      return t('generate.requestedModelInvalid');
    }
    if (requestedModel.kind === 'requested' && modelsQuery.isSuccess) {
      const exactMatch = modelsQuery.data.some((entry) => entry.model === requestedModel.model);
      if (!exactMatch) {
        return t('generate.requestedModelUnavailable', { model: requestedModel.model });
      }
    }
    return null;
  }, [isManuallyOverridden, modelsQuery.data, modelsQuery.isSuccess, requestedModel, t]);

  function handleDraftChange(next: ImageGenerationDraft) {
    if (next.model !== '' && (manualOverride || next.model !== effectiveDraft.model)) {
      setManualOverride(true);
    }
    setDraft(next);
  }

  const rawActiveExpiresAt = polledStatus?.expires_at ?? accepted?.expires_at ?? null;
  const expired = rawActiveExpiresAt !== null && isMediaExpired(rawActiveExpiresAt, nowMs);
  const displayPolledStatus =
    pollAccessDenied || polledStatus === null
      ? null
      : expired
        ? redactPolledStatus(polledStatus)
        : polledStatus;
  const activeRecord = displayPolledStatus ?? accepted;
  const activeExpiresAt = rawActiveExpiresAt;
  const isTerminal =
    activeRecord !== null && !imageInProgressStatuses.includes(activeRecord.status);
  const isPolling =
    accepted !== null && !pollingStopped && !pollAccessDenied && !expired && !isTerminal;
  const displayPollError = expired ? null : pollError;

  const deniedSummaryQuery = useQuery<ImageHistoryRow, ApiError>({
    queryKey: imageHistoryDetailQueryKey(scope, accepted?.id ?? ''),
    queryFn: async ({ signal }) => {
      const record = await getImageHistoryRecord(scope, accepted!.id, signal);
      const arrivalMs = Date.now();
      setNowMs(arrivalMs);
      return isMediaExpired(record.expires_at, arrivalMs) && record.cost !== null
        ? { ...record, cost: null }
        : record;
    },
    enabled: accepted !== null && pollAccessDenied,
    retry: false,
    staleTime: 0,
    gcTime: 0,
  });

  useEffect(() => {
    if (activeExpiresAt === null) {
      return;
    }
    const expiryMs = Date.parse(activeExpiresAt);
    if (Number.isNaN(expiryMs)) {
      return;
    }
    const remaining = expiryMs - Date.now();
    const delay = remaining <= 0 ? 0 : Math.min(remaining, 2_147_483_647);
    const generationId = accepted?.id ?? null;
    const timer = window.setTimeout(() => {
      setNowMs(Date.now());
      pollAbortRef.current?.abort();
      setPollError(null);
      setPolledStatus((previous) => (previous === null ? previous : redactPolledStatus(previous)));
      if (generationId !== null) {
        queryClient.removeQueries({
          queryKey: imageStatusDetailQueryKey(scope, generationId),
          exact: true,
        });
      }
    }, delay);
    return () => window.clearTimeout(timer);
  }, [accepted, activeExpiresAt, nowMs, queryClient, scope]);

  useEffect(() => {
    function refreshNow() {
      setNowMs(Date.now());
    }
    function handleVisibility() {
      if (document.visibilityState === 'visible') {
        refreshNow();
      }
    }
    window.addEventListener('focus', refreshNow);
    document.addEventListener('visibilitychange', handleVisibility);
    return () => {
      window.removeEventListener('focus', refreshNow);
      document.removeEventListener('visibilitychange', handleVisibility);
    };
  }, []);

  useEffect(() => {
    if (!expired) {
      return;
    }
    pollAbortRef.current?.abort();
    if (accepted !== null) {
      queryClient.removeQueries({
        queryKey: imageStatusDetailQueryKey(scope, accepted.id),
        exact: true,
      });
    }
  }, [accepted, expired, queryClient, scope]);

  useEffect(() => {
    if (!isPolling || accepted === null) {
      return;
    }
    let cancelled = false;
    const controller = new AbortController();
    pollAbortRef.current = controller;
    const generationId = accepted.id;
    const generationExpiresAt = accepted.expires_at;
    const generationEpoch = generationEpochRef.current;
    let inFlight = false;
    let sequence = 0;

    async function pollOnce() {
      if (
        cancelled ||
        inFlight ||
        generationEpoch !== generationEpochRef.current ||
        pollDeniedEpochRef.current === generationEpoch
      ) {
        return;
      }
      if (isMediaExpired(generationExpiresAt)) {
        setNowMs(Date.now());
        return;
      }
      sequence += 1;
      const currentSequence = sequence;
      inFlight = true;
      try {
        const nextStatus = await getImageGenerationStatus(scope, generationId, controller.signal);
        if (
          cancelled ||
          controller.signal.aborted ||
          currentSequence !== sequence ||
          generationEpoch !== generationEpochRef.current ||
          pollDeniedEpochRef.current === generationEpoch
        ) {
          return;
        }
        if (isMediaExpired(generationExpiresAt) || isMediaExpired(nextStatus.expires_at)) {
          setNowMs(Date.now());
          return;
        }
        setPolledStatus(nextStatus);
        setPollError(null);
        if (!imageInProgressStatuses.includes(nextStatus.status)) {
          void queryClient.invalidateQueries({
            queryKey: managementQueryKey(scope, 'images', 'list'),
          });
        }
      } catch (err) {
        if (
          cancelled ||
          controller.signal.aborted ||
          generationEpoch !== generationEpochRef.current
        ) {
          return;
        }
        if (isDefinitiveAccessError(err)) {
          pollDeniedEpochRef.current = generationEpoch;
          setPollAccessDenied(true);
          setPollingStopped(true);
          setPolledStatus(null);
          setPollError(err);
          queryClient.removeQueries({
            queryKey: imageStatusDetailQueryKey(scope, generationId),
            exact: true,
          });
          return;
        }
        if (err instanceof ApiError) {
          setPollError(err);
        }
      } finally {
        inFlight = false;
      }
    }

    void pollOnce();
    const interval = window.setInterval(() => {
      void pollOnce();
    }, 2000);

    return () => {
      cancelled = true;
      controller.abort();
      if (pollAbortRef.current === controller) {
        pollAbortRef.current = null;
      }
      window.clearInterval(interval);
    };
  }, [accepted, isPolling, queryClient, scope]);

  function handleResultTabKeyDown(event: KeyboardEvent<HTMLButtonElement>) {
    if (event.key !== 'ArrowRight' && event.key !== 'ArrowLeft') {
      return;
    }
    event.preventDefault();
    const nextTab: ResultTab = resultTab === 'preview' ? 'json' : 'preview';
    setResultTab(nextTab);
    const tabs = resultTablistRef.current?.querySelectorAll<HTMLElement>('[role="tab"]');
    const target = nextTab === 'preview' ? tabs?.[0] : tabs?.[1];
    target?.focus();
  }

  function mapGeneratorError(err: ImageGeneratorError): SubmitFailureState {
    if (err.uncertainOutcome || err.kind === 'unavailable' || err.kind === 'server') {
      return {
        message: t('generate.errors.uncertain'),
        retryable: false,
        uncertain: true,
      };
    }
    switch (err.kind) {
      case 'unauthenticated':
        return {
          message: t('generate.errors.unauthenticated'),
          retryable: false,
          uncertain: false,
        };
      case 'billing':
        return {
          message: err.messageText ?? t('generate.errors.billing'),
          retryable: false,
          uncertain: false,
        };
      case 'conflict':
        return {
          message: t('generate.errors.conflict'),
          retryable: false,
          uncertain: false,
        };
      case 'validation':
        return {
          message: err.messageText ?? t('generate.errors.validation'),
          retryable: false,
          uncertain: false,
        };
      case 'rateLimit':
        return {
          message: t('generate.errors.rateLimit'),
          retryable: true,
          uncertain: false,
        };
      default:
        return {
          message: t('generate.errors.network'),
          retryable: false,
          uncertain: true,
        };
    }
  }

  async function handleSubmit(isRetry: boolean) {
    if (submittingRef.current || !webhookEnabled) {
      return;
    }
    if (submitFailure?.uncertain === true && !isRetry) {
      return;
    }
    const rawKey = apiKeyInputRef.current?.value ?? '';
    if (rawKey.trim() === '') {
      setSubmitFailure({
        message: t('generate.apiKeyRequired'),
        retryable: false,
        uncertain: false,
      });
      return;
    }
    if (jsonError !== null) {
      setSubmitFailure({
        message: t('generate.jsonInvalid'),
        retryable: false,
        uncertain: false,
      });
      return;
    }

    const selectedModel = (modelsQuery.data ?? []).find(
      (entry) => entry.model === effectiveDraft.model,
    );
    const modelSettingValidationErrors = validateModelSettingsForModel(
      effectiveDraft.modelSettings,
      selectedModel,
    );
    const firstModelSettingError = Object.values(modelSettingValidationErrors)[0];
    if (firstModelSettingError !== undefined) {
      setSubmitFailure({
        message: firstModelSettingError,
        retryable: false,
        uncertain: false,
      });
      return;
    }

    const rawPayload = draftToRequestPayload(effectiveDraft, webhookResolution.url);
    const parsed = imageGenerationRequestSchema.safeParse(rawPayload);
    if (!parsed.success) {
      setSubmitFailure({
        message: parsed.error.issues[0]?.message ?? t('generate.errors.validation'),
        retryable: false,
        uncertain: false,
      });
      return;
    }

    const serialized = JSON.stringify(parsed.data);
    if (
      !isRetry ||
      idempotencyKeyRef.current === null ||
      lastPayloadHashRef.current !== serialized
    ) {
      idempotencyKeyRef.current = generateIdempotencyKey();
      lastPayloadHashRef.current = serialized;
    }

    submittingRef.current = true;
    setSubmitting(true);
    setSubmitFailure(null);

    const controller = new AbortController();
    submitAbortRef.current = controller;

    try {
      const record = await submitImageGeneration({
        apiKey: rawKey,
        projectId: scope.projectId,
        payload: parsed.data,
        idempotencyKey: idempotencyKeyRef.current,
        signal: controller.signal,
      });
      if (controller.signal.aborted) {
        return;
      }
      idempotencyKeyRef.current = null;
      lastPayloadHashRef.current = null;
      generationEpochRef.current += 1;
      pollDeniedEpochRef.current = 0;
      setPollAccessDenied(false);
      setAccepted(record);
      setPolledStatus(null);
      setPollError(null);
      setPollingStopped(false);
      setResultTab('preview');
      setNowMs(Date.now());
      setDraft(clearDraftUploadBindings(effectiveDraft));
      void queryClient.invalidateQueries({
        queryKey: managementQueryKey(scope, 'images', 'list'),
      });
    } catch (err) {
      if (
        controller.signal.aborted ||
        (err instanceof ImageGeneratorError && err.kind === 'aborted')
      ) {
        return;
      }
      if (err instanceof ImageGeneratorError) {
        const mapped = mapGeneratorError(err);
        if (!mapped.retryable && !mapped.uncertain) {
          idempotencyKeyRef.current = null;
          lastPayloadHashRef.current = null;
        }
        setSubmitFailure(mapped);
      } else {
        setSubmitFailure({
          message: t('generate.errors.uncertain'),
          retryable: false,
          uncertain: true,
        });
      }
    } finally {
      submittingRef.current = false;
      setSubmitting(false);
      if (submitAbortRef.current === controller) {
        submitAbortRef.current = null;
      }
    }
  }

  function handleUploadFile(file: File, signal?: AbortSignal) {
    if (!webhookEnabled) {
      throw new ImageGeneratorError('validation');
    }
    const rawKey = apiKeyInputRef.current?.value ?? '';
    if (rawKey.trim() === '') {
      throw new ImageGeneratorError('validation');
    }
    const controller = new AbortController();
    uploadControllersRef.current.add(controller);
    const forwardAbort = () => controller.abort();
    if (signal !== undefined) {
      if (signal.aborted) {
        controller.abort();
      } else {
        signal.addEventListener('abort', forwardAbort, { once: true });
      }
    }
    return uploadInputImage({
      apiKey: rawKey,
      projectId: scope.projectId,
      file,
      signal: controller.signal,
    }).finally(() => {
      uploadControllersRef.current.delete(controller);
      signal?.removeEventListener('abort', forwardAbort);
    });
  }

  function handleStartNewExplicitRequest() {
    submitAbortRef.current?.abort();
    idempotencyKeyRef.current = null;
    lastPayloadHashRef.current = null;
    setSubmitFailure(null);
  }

  const livePolledStatus = expired || pollAccessDenied ? null : polledStatus;
  const summaryFallbackRow: ImageHistoryRow | null = useMemo(() => {
    if (pollAccessDenied) {
      return deniedSummaryQuery.isSuccess ? deniedSummaryQuery.data : null;
    }
    if (activeRecord === null) {
      return null;
    }
    return projectStatusToSummaryRow(scope.projectId, activeRecord, displayPolledStatus);
  }, [
    activeRecord,
    deniedSummaryQuery.data,
    deniedSummaryQuery.isSuccess,
    displayPolledStatus,
    pollAccessDenied,
    scope.projectId,
  ]);

  const badgeStatus = useMemo(() => {
    if (pollAccessDenied) {
      if (!deniedSummaryQuery.isSuccess) {
        return null;
      }
      const row = deniedSummaryQuery.data;
      return isMediaExpired(row.expires_at, nowMs) && imageInProgressStatuses.includes(row.status)
        ? 'expired_without_result'
        : row.status;
    }
    if (activeRecord === null) {
      return null;
    }
    return expired && imageInProgressStatuses.includes(activeRecord.status)
      ? 'expired_without_result'
      : activeRecord.status;
  }, [
    activeRecord,
    deniedSummaryQuery.data,
    deniedSummaryQuery.isSuccess,
    expired,
    nowMs,
    pollAccessDenied,
  ]);

  const resultJson = useMemo(() => {
    if (summaryFallbackRow === null) {
      return null;
    }
    if (expired || livePolledStatus === null) {
      return JSON.stringify(buildPersistentSummaryJson(summaryFallbackRow), null, 2);
    }
    return JSON.stringify(buildLiveResultJson(livePolledStatus), null, 2);
  }, [expired, livePolledStatus, summaryFallbackRow]);

  const submitDisabled =
    !webhookEnabled ||
    submitting ||
    jsonError !== null ||
    submitFailure?.uncertain === true ||
    effectiveDraft.model.trim() === '';

  return (
    <div className="flex min-w-0 flex-col gap-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex flex-col gap-2">
          <p className="text-xs font-medium break-all text-ink-muted">{projectName}</p>
          <h1 className="text-[1.75rem] font-semibold tracking-tight">{t('generate.title')}</h1>
          <p className="text-sm text-ink-muted">{t('generate.subtitle')}</p>
        </div>
        <Link
          href={hrefFor('/images')}
          onClick={guardNavigationClick}
          className="inline-flex min-h-11 items-center gap-2 self-start rounded-lg text-sm font-medium text-accent hover:text-accent-strong focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
        >
          <ArrowLeft aria-hidden="true" className="size-4" />
          {t('backToImages')}
        </Link>
      </header>

      {!webhookEnabled && (
        <ResourceState
          variant="error"
          title={t('generate.webhookBannerTitle')}
          description={
            webhookResolution.reason === 'http'
              ? t('generate.webhookBannerHttp')
              : t('generate.webhookBannerDisabled')
          }
        />
      )}

      <div className="grid gap-6 lg:grid-cols-2 lg:items-start">
        <section className="space-y-5 rounded-xl border border-border bg-surface p-5">
          <Field
            id="image-generate-api-key"
            label={t('generate.apiKeyLabel')}
            hint={t('generate.apiKeyHint')}
          >
            {(control) => (
              <PasswordInput
                ref={apiKeyInputRef}
                {...control}
                autoComplete="off"
                placeholder={t('generate.apiKeyPlaceholder')}
                showLabel={t('generate.apiKeyShow')}
                hideLabel={t('generate.apiKeyHide')}
                onChange={(event) => {
                  setApiKeyPresent(event.target.value.trim() !== '');
                }}
              />
            )}
          </Field>

          {modelsQuery.isPending && (
            <ResourceState variant="loading" title={t('generate.modelLoading')} compact />
          )}
          {modelsQuery.isError && (
            <ResourceState
              variant="error"
              title={t('generate.catalogErrorTitle')}
              description={t('generate.catalogErrorDescription')}
              action={{
                label: tc('actions.retry'),
                onClick: () => void modelsQuery.refetch(),
              }}
              compact
            />
          )}
          {modelParamAlertMessage !== null && (
            <div
              role="alert"
              className="rounded-lg border border-warning/40 bg-warning-soft p-3 text-sm text-ink"
            >
              {modelParamAlertMessage}
            </div>
          )}

          <ImageDraftEditor
            draft={effectiveDraft}
            models={modelsQuery.data ?? []}
            modelsLoading={modelsQuery.isPending}
            webhookDisplayValue={webhookDisplayValue}
            webhookUrlForJson={webhookUrlForJson}
            apiKeyPresent={apiKeyPresent}
            uploadEnabled={webhookEnabled}
            disabled={submitting}
            jsonError={jsonError}
            onDraftChange={handleDraftChange}
            onJsonValidationChange={setJsonError}
            onUploadFile={handleUploadFile}
          />

          {submitFailure !== null && (
            <div
              role="alert"
              className="space-y-2 rounded-lg border border-danger/30 bg-danger-soft p-3 text-sm text-danger"
            >
              <p>{submitFailure.message}</p>
              {submitFailure.retryable && webhookEnabled && (
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={submitting}
                  onClick={() => void handleSubmit(true)}
                >
                  <RotateCw aria-hidden="true" className="size-4" />
                  {t('generate.retrySubmit')}
                </Button>
              )}
              {submitFailure.uncertain && (
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={submitting}
                  onClick={handleStartNewExplicitRequest}
                >
                  {t('generate.newRequestAction')}
                </Button>
              )}
            </div>
          )}

          <div className="flex flex-wrap items-center gap-3 pt-2">
            <Button
              variant="primary"
              disabled={submitDisabled}
              onClick={() => void handleSubmit(false)}
            >
              <Sparkles aria-hidden="true" className="size-4" />
              {submitting ? t('generate.submitting') : t('generate.submit')}
            </Button>

            {isPolling && (
              <Button variant="secondary" onClick={() => setPollingStopped(true)}>
                <OctagonX aria-hidden="true" className="size-4" />
                {t('generate.stopPolling')}
              </Button>
            )}
          </div>

          {pollingStopped && (
            <p className="text-xs text-ink-muted">{t('generate.pollingStopped')}</p>
          )}
        </section>

        <section className="space-y-5 rounded-xl border border-border bg-surface p-5">
          <div className="flex items-center justify-between gap-3">
            <h2 id={resultTitleId} className="text-base font-semibold">
              {t('generate.resultTitle')}
            </h2>
            {badgeStatus !== null && <ImagesStatusBadge status={badgeStatus} />}
          </div>

          {activeRecord === null ? (
            <ResourceState variant="empty" title={t('generate.resultEmpty')} compact />
          ) : (
            <div className="space-y-4">
              {isPolling && <p className="text-xs text-ink-muted">{t('generate.pollingActive')}</p>}

              <div
                ref={resultTablistRef}
                role="tablist"
                aria-labelledby={resultTitleId}
                className="flex gap-1 rounded-lg border border-border bg-surface-muted p-1"
              >
                <button
                  type="button"
                  role="tab"
                  id={previewTabId}
                  aria-selected={resultTab === 'preview'}
                  aria-controls={previewPanelId}
                  tabIndex={resultTab === 'preview' ? 0 : -1}
                  onClick={() => setResultTab('preview')}
                  onKeyDown={handleResultTabKeyDown}
                  className={cn(
                    'min-h-9 flex-1 rounded-md px-3 text-sm font-medium transition-colors',
                    'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent',
                    resultTab === 'preview'
                      ? 'bg-surface text-ink shadow-xs'
                      : 'text-ink-muted hover:text-ink',
                  )}
                >
                  {t('generate.resultTabPreview')}
                </button>
                <button
                  type="button"
                  role="tab"
                  id={jsonTabId}
                  aria-selected={resultTab === 'json'}
                  aria-controls={jsonPanelId}
                  tabIndex={resultTab === 'json' ? 0 : -1}
                  onClick={() => setResultTab('json')}
                  onKeyDown={handleResultTabKeyDown}
                  className={cn(
                    'min-h-9 flex-1 rounded-md px-3 text-sm font-medium transition-colors',
                    'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent',
                    resultTab === 'json'
                      ? 'bg-surface text-ink shadow-xs'
                      : 'text-ink-muted hover:text-ink',
                  )}
                >
                  {expired || livePolledStatus === null
                    ? t('details.tabSummaryJson')
                    : t('generate.resultTabJson')}
                </button>
              </div>

              <div
                role="tabpanel"
                id={previewPanelId}
                aria-labelledby={previewTabId}
                hidden={resultTab !== 'preview'}
              >
                <ImageArtifactPreview
                  generationId={activeRecord.id}
                  status={
                    expired && imageInProgressStatuses.includes(activeRecord.status)
                      ? 'expired_without_result'
                      : activeRecord.status
                  }
                  expiresAt={activeRecord.expires_at}
                  files={expired ? undefined : livePolledStatus?.files}
                  statusLoading={isPolling && livePolledStatus === null}
                  statusError={displayPollError}
                  scopeKey={scopeKey}
                  expired={expired}
                />
              </div>

              <div
                role="tabpanel"
                id={jsonPanelId}
                aria-labelledby={jsonTabId}
                hidden={resultTab !== 'json'}
              >
                {pollAccessDenied && deniedSummaryQuery.isError ? (
                  <ResourceErrorState
                    error={deniedSummaryQuery.error}
                    onRetry={() => void deniedSummaryQuery.refetch()}
                  />
                ) : pollAccessDenied && deniedSummaryQuery.isPending ? (
                  <ResourceState variant="loading" title={t('details.jsonLoading')} compact />
                ) : resultJson !== null ? (
                  <pre className="max-h-96 overflow-auto rounded-xl border border-border bg-page p-4 font-mono text-xs leading-relaxed text-ink">
                    {resultJson}
                  </pre>
                ) : null}
              </div>
            </div>
          )}
        </section>
      </div>
    </div>
  );
}

export function ImageGenerateView({ sessionIdentity = '' }: { sessionIdentity?: string }) {
  const { scope, project } = useProjectContext();
  if (scope === null || project === null) {
    return null;
  }
  return (
    <ImageGeneratePanel
      key={`${sessionIdentity}:${scope.companyId}:${scope.projectId}`}
      scope={scope}
      projectName={project.name}
    />
  );
}
