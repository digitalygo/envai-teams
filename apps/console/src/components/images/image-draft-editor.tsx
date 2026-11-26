'use client';

import { Plus, Trash2, Upload } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useEffect, useRef, useState } from 'react';
import { ModelSelect, type ModelSelectChoice } from '@/components/agents/model-select';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';
import {
  clearIncompatibleModelFields,
  draftToRequestPayload,
  emptyDraftInputItem,
  findIncompatibleModelFields,
  isIntegerModelSettingType,
  parseIntegerModelSettingInput,
  parseJsonToDraft,
  validateIntegerModelSettingValue,
  type DraftInputItem,
  type ImageGenerationDraft,
  type ImageInputMode,
} from '@/lib/images/generator';
import {
  imageAspectRatios,
  imageFormats,
  imageResolutions,
  type ImageUploadRecord,
  type ModelCatalogEntry,
  type ModelSetting,
} from '@/lib/images/schemas';
import { cn } from '@/lib/cn';

type EditorTab = 'form' | 'json';

type ImageDraftEditorProps = {
  draft: ImageGenerationDraft;
  models: readonly ModelCatalogEntry[];
  modelsLoading: boolean;
  webhookDisplayValue: string;
  webhookUrlForJson: string;
  apiKeyPresent: boolean;
  uploadEnabled: boolean;
  disabled: boolean;
  jsonError: string | null;
  onDraftChange: (next: ImageGenerationDraft) => void;
  onJsonValidationChange: (error: string | null) => void;
  onUploadFile: (file: File, signal?: AbortSignal) => Promise<ImageUploadRecord>;
};

function InputItemEditor({
  idPrefix,
  title,
  item,
  apiKeyPresent,
  uploadEnabled,
  disabled,
  onChange,
  onRemove,
  onUploadFile,
}: {
  idPrefix: string;
  title: string;
  item: DraftInputItem;
  apiKeyPresent: boolean;
  uploadEnabled: boolean;
  disabled: boolean;
  onChange: (next: DraftInputItem) => void;
  onRemove?: () => void;
  onUploadFile: (file: File, signal?: AbortSignal) => Promise<ImageUploadRecord>;
}) {
  const t = useTranslations('images');
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [uploading, setUploading] = useState(false);
  const [uploadError, setUploadError] = useState<string | null>(null);
  const mountedRef = useRef(true);
  const uploadControllerRef = useRef<AbortController | null>(null);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      uploadControllerRef.current?.abort();
      uploadControllerRef.current = null;
    };
  }, []);

  async function handleUpload() {
    if (selectedFile === null || !apiKeyPresent || !uploadEnabled || uploading) {
      return;
    }
    const controller = new AbortController();
    uploadControllerRef.current = controller;
    setUploading(true);
    setUploadError(null);
    try {
      const record = await onUploadFile(selectedFile, controller.signal);
      if (!mountedRef.current || controller.signal.aborted) {
        return;
      }
      onChange({
        ...item,
        type: 'upload_id',
        payload: record.id,
        uploadedFilename: record.original_filename,
      });
      setSelectedFile(null);
    } catch {
      if (!mountedRef.current || controller.signal.aborted) {
        return;
      }
      setUploadError(t('generate.inputUploadError'));
    } finally {
      if (uploadControllerRef.current === controller) {
        uploadControllerRef.current = null;
      }
      if (mountedRef.current) {
        setUploading(false);
      }
    }
  }

  return (
    <div className="space-y-3 rounded-lg border border-border bg-page p-3">
      <div className="flex items-center justify-between gap-2">
        <p className="text-xs font-medium text-ink">{title}</p>
        {onRemove !== undefined && (
          <Button
            variant="ghost"
            size="sm"
            disabled={disabled || uploading}
            onClick={onRemove}
            aria-label={t('generate.inputRemoveItem')}
          >
            <Trash2 aria-hidden="true" className="size-3.5" />
            {t('generate.inputRemoveItem')}
          </Button>
        )}
      </div>

      <div className="grid gap-3 sm:grid-cols-2">
        <Field id={`${idPrefix}-type`} label={t('generate.inputSourceType')}>
          {(control) => (
            <Select
              {...control}
              disabled={disabled || uploading}
              value={item.type}
              onChange={(event) => {
                setUploadError(null);
                onChange({
                  type: event.target.value === 'upload_id' ? 'upload_id' : 'url',
                  payload: '',
                  reference: item.reference,
                });
              }}
            >
              <option value="url">{t('generate.inputSourceUrl')}</option>
              <option value="upload_id">{t('generate.inputSourceUpload')}</option>
            </Select>
          )}
        </Field>

        <Field id={`${idPrefix}-ref`} label={t('generate.inputReferenceLabel')}>
          {(control) => (
            <Input
              {...control}
              disabled={disabled || uploading}
              value={item.reference}
              onChange={(event) => onChange({ ...item, reference: event.target.value })}
            />
          )}
        </Field>
      </div>

      {item.type === 'url' ? (
        <Field id={`${idPrefix}-url`} label={t('generate.inputSourceUrl')}>
          {(control) => (
            <Input
              {...control}
              type="url"
              disabled={disabled}
              placeholder={t('generate.inputUrlPlaceholder')}
              value={item.payload}
              onChange={(event) => onChange({ ...item, payload: event.target.value })}
            />
          )}
        </Field>
      ) : (
        <div className="space-y-2">
          <p className="text-xs text-ink-muted">{t('generate.inputUploadFileLimit')}</p>
          <div className="flex flex-wrap items-center gap-2">
            <input
              id={`${idPrefix}-file`}
              type="file"
              accept="image/png,image/jpeg,image/webp,image/gif"
              disabled={disabled || uploading || !uploadEnabled}
              onChange={(event) => {
                setUploadError(null);
                setSelectedFile(event.target.files?.[0] ?? null);
              }}
              className="block min-w-0 flex-1 text-xs text-ink file:mr-3 file:rounded-lg file:border file:border-border file:bg-surface file:px-3 file:py-1.5 file:text-xs file:font-medium file:text-ink hover:file:bg-surface-muted"
            />
            <Button
              variant="secondary"
              size="sm"
              disabled={
                disabled || uploading || selectedFile === null || !apiKeyPresent || !uploadEnabled
              }
              onClick={() => void handleUpload()}
            >
              <Upload aria-hidden="true" className="size-3.5" />
              {uploading ? t('generate.inputUploading') : t('generate.inputUploadAction')}
            </Button>
          </div>
          {!apiKeyPresent && (
            <p className="text-xs text-ink-muted">{t('generate.apiKeyRequired')}</p>
          )}
          {item.payload !== '' && (
            <p className="font-mono text-xs text-success">
              {t('generate.inputUploadReady', {
                id: item.payload,
                filename: item.uploadedFilename ?? item.payload,
              })}
            </p>
          )}
          {uploadError !== null && (
            <p role="alert" className="text-xs text-danger">
              {uploadError}
            </p>
          )}
        </div>
      )}
    </div>
  );
}

function IntegerModelSettingField({
  setting,
  value,
  disabled,
  onChange,
}: {
  setting: ModelSetting;
  value: unknown;
  disabled: boolean;
  onChange: (next: unknown) => void;
}) {
  const id = `model-setting-${setting.key}`;
  const displayValue =
    typeof value === 'number' && Number.isFinite(value)
      ? String(value)
      : typeof value === 'string'
        ? value
        : '';

  const errorMessage = validateIntegerModelSettingValue(value, setting) ?? undefined;

  return (
    <Field id={id} label={setting.key} hint={setting.providers.join(', ')} error={errorMessage}>
      {(control) => (
        <Input
          {...control}
          type="text"
          inputMode="numeric"
          disabled={disabled}
          value={displayValue}
          onChange={(event) => {
            const raw = event.target.value;
            const parsed = parseIntegerModelSettingInput(raw, setting);
            if (parsed.kind === 'empty') {
              onChange(undefined);
              return;
            }
            if (parsed.kind === 'invalid') {
              onChange(raw);
              return;
            }
            onChange(parsed.value);
          }}
        />
      )}
    </Field>
  );
}

function ModelSettingField({
  setting,
  value,
  disabled,
  onChange,
}: {
  setting: ModelSetting;
  value: unknown;
  disabled: boolean;
  onChange: (next: unknown) => void;
}) {
  const id = `model-setting-${setting.key}`;
  if (Array.isArray(setting.enum) && setting.enum.length > 0) {
    return (
      <Field id={id} label={setting.key} hint={setting.providers.join(', ')}>
        {(control) => (
          <Select
            {...control}
            disabled={disabled}
            value={typeof value === 'string' ? value : ''}
            onChange={(event) =>
              onChange(event.target.value === '' ? undefined : event.target.value)
            }
          >
            <option value="">—</option>
            {setting.enum?.map((choice) => (
              <option key={choice} value={choice}>
                {choice}
              </option>
            ))}
          </Select>
        )}
      </Field>
    );
  }

  if (setting.type === 'boolean') {
    return (
      <label className="flex min-h-11 items-center gap-2 rounded-lg border border-border bg-page px-3 py-2 text-sm">
        <input
          id={id}
          type="checkbox"
          disabled={disabled}
          checked={value === true}
          onChange={(event) => onChange(event.target.checked ? true : undefined)}
          className="size-4 accent-accent"
        />
        <span className="font-mono text-xs">{setting.key}</span>
      </label>
    );
  }

  if (isIntegerModelSettingType(setting.type)) {
    return (
      <IntegerModelSettingField
        setting={setting}
        value={value}
        disabled={disabled}
        onChange={onChange}
      />
    );
  }

  if (setting.type === 'number') {
    return (
      <Field id={id} label={setting.key} hint={setting.providers.join(', ')}>
        {(control) => (
          <Input
            {...control}
            type="number"
            disabled={disabled}
            min={setting.range?.[0]}
            max={setting.range?.[1]}
            value={typeof value === 'number' ? String(value) : ''}
            onChange={(event) => {
              const raw = event.target.value.trim();
              if (raw === '') {
                onChange(undefined);
                return;
              }
              const parsed = Number(raw);
              if (Number.isFinite(parsed)) {
                onChange(parsed);
              }
            }}
          />
        )}
      </Field>
    );
  }

  return (
    <Field id={id} label={setting.key} hint={setting.providers.join(', ')}>
      {(control) => (
        <Input
          {...control}
          disabled={disabled}
          value={typeof value === 'string' ? value : ''}
          onChange={(event) => onChange(event.target.value === '' ? undefined : event.target.value)}
        />
      )}
    </Field>
  );
}

export function ImageDraftEditor({
  draft,
  models,
  modelsLoading,
  webhookDisplayValue,
  webhookUrlForJson,
  apiKeyPresent,
  uploadEnabled,
  disabled,
  jsonError,
  onDraftChange,
  onJsonValidationChange,
  onUploadFile,
}: ImageDraftEditorProps) {
  const t = useTranslations('images');
  const [activeTab, setActiveTab] = useState<EditorTab>('form');
  const [jsonEdit, setJsonEdit] = useState<{ syncedModel: string; text: string } | null>(null);
  const [pendingModelSwitch, setPendingModelSwitch] = useState<string | null>(null);

  const rawJsonText =
    jsonEdit !== null && jsonEdit.syncedModel === draft.model
      ? jsonEdit.text
      : JSON.stringify(draftToRequestPayload(draft, webhookUrlForJson), null, 2);

  const selectedModel = models.find((entry) => entry.model === draft.model);
  const modelOptions: ModelSelectChoice[] = models.map((entry) => ({
    id: entry.model,
    label: entry.model,
    deprecated: false,
  }));

  if (draft.model !== '' && !modelOptions.some((option) => option.id === draft.model)) {
    modelOptions.push({
      id: draft.model,
      label: draft.model,
      deprecated: true,
    });
  }

  function switchTab(nextTab: EditorTab) {
    if (nextTab === activeTab) {
      return;
    }
    setJsonEdit(null);
    onJsonValidationChange(null);
    setActiveTab(nextTab);
  }

  function handleModelChange(nextModelId: string) {
    if (nextModelId === draft.model) {
      return;
    }
    const nextModel = models.find((entry) => entry.model === nextModelId);
    const { incompatibleProviders, incompatibleSettingKeys } = findIncompatibleModelFields(
      draft,
      nextModel,
    );

    if (incompatibleProviders.length > 0 || incompatibleSettingKeys.length > 0) {
      setPendingModelSwitch(nextModelId);
      return;
    }
    onDraftChange({ ...draft, model: nextModelId });
  }

  function confirmModelSwitch() {
    if (pendingModelSwitch === null) {
      return;
    }
    const nextModel = models.find((entry) => entry.model === pendingModelSwitch);
    const cleaned = clearIncompatibleModelFields(
      { ...draft, model: pendingModelSwitch },
      nextModel,
    );
    onDraftChange(cleaned);
    setPendingModelSwitch(null);
  }

  function handleJsonChange(text: string) {
    const parsed = parseJsonToDraft(text);
    if (!parsed.ok) {
      setJsonEdit({ syncedModel: draft.model, text });
      onJsonValidationChange(parsed.error);
      return;
    }
    setJsonEdit({ syncedModel: parsed.draft.model, text });
    onJsonValidationChange(null);
    onDraftChange(parsed.draft);
  }

  return (
    <div className="space-y-5">
      <div
        role="tablist"
        aria-label={t('generate.title')}
        className="flex gap-1 rounded-lg border border-border bg-surface-muted p-1"
      >
        <button
          type="button"
          role="tab"
          aria-selected={activeTab === 'form'}
          onClick={() => switchTab('form')}
          className={cn(
            'min-h-9 flex-1 rounded-md px-3 text-sm font-medium transition-colors',
            'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent',
            activeTab === 'form'
              ? 'bg-surface text-ink shadow-xs'
              : 'text-ink-muted hover:text-ink',
          )}
        >
          {t('generate.tabForm')}
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={activeTab === 'json'}
          onClick={() => switchTab('json')}
          className={cn(
            'min-h-9 flex-1 rounded-md px-3 text-sm font-medium transition-colors',
            'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent',
            activeTab === 'json'
              ? 'bg-surface text-ink shadow-xs'
              : 'text-ink-muted hover:text-ink',
          )}
        >
          {t('generate.tabJson')}
        </button>
      </div>

      {activeTab === 'json' ? (
        <div className="space-y-3">
          <Field
            id="image-generate-json"
            label={t('generate.jsonEditorLabel')}
            error={jsonError !== null ? t('generate.jsonInvalid') : undefined}
          >
            {(control) => (
              <Textarea
                {...control}
                rows={18}
                disabled={disabled}
                value={rawJsonText}
                onChange={(event) => handleJsonChange(event.target.value)}
                className="font-mono text-xs leading-relaxed"
              />
            )}
          </Field>
          {jsonError !== null && (
            <p role="alert" className="text-xs text-danger">
              {jsonError}
            </p>
          )}
        </div>
      ) : (
        <div className="space-y-5">
          <ModelSelect
            id="image-generate-model"
            label={t('generate.modelLabel')}
            value={draft.model}
            options={modelOptions}
            searchPlaceholder={
              modelsLoading ? t('generate.modelLoading') : t('generate.modelSearchPlaceholder')
            }
            emptyLabel={t('generate.modelEmpty')}
            onChange={handleModelChange}
          />

          {selectedModel !== undefined && selectedModel.price_classes.length > 0 && (
            <div className="rounded-lg border border-border bg-page p-3">
              <p className="text-xs font-medium text-ink-muted">
                {t('generate.modelPriceClasses')}
              </p>
              <ul className="mt-2 flex flex-wrap gap-2">
                {selectedModel.price_classes.map((pc) => (
                  <li
                    key={pc.key}
                    className="rounded-md border border-border bg-surface px-2.5 py-1 text-xs"
                  >
                    <span className="font-medium">{pc.label}</span>
                    {pc.average_price.amount !== null && pc.average_price.currency !== null && (
                      <span className="ml-1.5 font-mono text-ink-muted tabular-nums">
                        ~{pc.average_price.amount}{' '}
                        {pc.average_price.currency.trim().toUpperCase() === 'USD'
                          ? 'EUR'
                          : pc.average_price.currency}
                      </span>
                    )}
                  </li>
                ))}
              </ul>
            </div>
          )}

          <Field id="image-generate-prompt" label={t('generate.promptLabel')}>
            {(control) => (
              <Textarea
                {...control}
                rows={4}
                disabled={disabled}
                maxLength={5000}
                placeholder={t('generate.promptPlaceholder')}
                value={draft.prompt}
                onChange={(event) => onDraftChange({ ...draft, prompt: event.target.value })}
              />
            )}
          </Field>

          {selectedModel !== undefined && selectedModel.providers.length > 0 && (
            <fieldset className="space-y-2">
              <legend className="text-sm font-medium text-ink">
                {t('generate.providersLabel')}
              </legend>
              <p className="text-xs text-ink-muted">{t('generate.providersHint')}</p>
              <div className="flex flex-wrap gap-2">
                {selectedModel.providers.map((provider) => {
                  const checked = draft.providers.includes(provider);
                  return (
                    <label
                      key={provider}
                      className="flex min-h-10 cursor-pointer items-center gap-2 rounded-lg border border-border bg-page px-3 py-1.5 text-xs font-medium"
                    >
                      <input
                        type="checkbox"
                        disabled={disabled}
                        checked={checked}
                        onChange={(event) => {
                          const next = event.target.checked
                            ? [...draft.providers, provider]
                            : draft.providers.filter((item) => item !== provider);
                          onDraftChange({ ...draft, providers: next });
                        }}
                        className="size-4 accent-accent"
                      />
                      <span>{provider}</span>
                    </label>
                  );
                })}
              </div>
            </fieldset>
          )}

          <div className="grid gap-4 sm:grid-cols-2">
            <Field id="image-generate-aspect" label={t('generate.aspectRatioLabel')}>
              {(control) => (
                <Select
                  {...control}
                  disabled={disabled}
                  value={draft.aspectRatio}
                  onChange={(event) => onDraftChange({ ...draft, aspectRatio: event.target.value })}
                >
                  <option value="">{t('generate.aspectRatioDefault')}</option>
                  {imageAspectRatios.map((ratio) => (
                    <option key={ratio} value={ratio}>
                      {ratio}
                    </option>
                  ))}
                </Select>
              )}
            </Field>

            <Field id="image-generate-resolution" label={t('generate.resolutionLabel')}>
              {(control) => (
                <Select
                  {...control}
                  disabled={disabled}
                  value={draft.resolution}
                  onChange={(event) => onDraftChange({ ...draft, resolution: event.target.value })}
                >
                  <option value="">{t('generate.resolutionDefault')}</option>
                  {imageResolutions.map((res) => (
                    <option key={res} value={res}>
                      {res}
                    </option>
                  ))}
                </Select>
              )}
            </Field>

            <Field id="image-generate-format" label={t('generate.formatLabel')}>
              {(control) => (
                <Select
                  {...control}
                  disabled={disabled}
                  value={draft.format}
                  onChange={(event) => onDraftChange({ ...draft, format: event.target.value })}
                >
                  <option value="">{t('generate.formatDefault')}</option>
                  {imageFormats.map((fmt) => (
                    <option key={fmt} value={fmt}>
                      {fmt}
                    </option>
                  ))}
                </Select>
              )}
            </Field>

            <Field id="image-generate-quality" label={t('generate.qualityLabel')}>
              {(control) => (
                <Input
                  {...control}
                  type="number"
                  min={1}
                  max={100}
                  disabled={disabled}
                  value={draft.quality}
                  onChange={(event) => onDraftChange({ ...draft, quality: event.target.value })}
                />
              )}
            </Field>
          </div>

          <fieldset className="space-y-3">
            <legend className="text-sm font-medium text-ink">
              {t('generate.dimensionsTitle')}
            </legend>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field id="image-generate-width" label={t('generate.widthLabel')}>
                {(control) => (
                  <Input
                    {...control}
                    type="number"
                    min={1}
                    disabled={disabled}
                    value={draft.width}
                    onChange={(event) => onDraftChange({ ...draft, width: event.target.value })}
                  />
                )}
              </Field>
              <Field id="image-generate-height" label={t('generate.heightLabel')}>
                {(control) => (
                  <Input
                    {...control}
                    type="number"
                    min={1}
                    disabled={disabled}
                    value={draft.height}
                    onChange={(event) => onDraftChange({ ...draft, height: event.target.value })}
                  />
                )}
              </Field>
            </div>
          </fieldset>

          {selectedModel !== undefined && selectedModel.model_settings.length > 0 && (
            <fieldset className="space-y-3">
              <legend className="text-sm font-medium text-ink">
                {t('generate.modelSettingsTitle')}
              </legend>
              <div className="grid gap-4 sm:grid-cols-2">
                {selectedModel.model_settings.map((setting) => (
                  <ModelSettingField
                    key={setting.key}
                    setting={setting}
                    value={draft.modelSettings[setting.key]}
                    disabled={disabled}
                    onChange={(nextValue) => {
                      const updated = { ...draft.modelSettings };
                      if (nextValue === undefined) {
                        delete updated[setting.key];
                      } else {
                        updated[setting.key] = nextValue;
                      }
                      onDraftChange({ ...draft, modelSettings: updated });
                    }}
                  />
                ))}
              </div>
            </fieldset>
          )}

          <div className="space-y-3">
            <Field id="image-generate-input-mode" label={t('generate.inputModeLabel')}>
              {(control) => (
                <Select
                  {...control}
                  disabled={disabled}
                  value={draft.inputMode}
                  onChange={(event) =>
                    onDraftChange({
                      ...draft,
                      inputMode: event.target.value as ImageInputMode,
                    })
                  }
                >
                  <option value="none">{t('generate.inputModeNone')}</option>
                  <option value="single">{t('generate.inputModeSingle')}</option>
                  <option value="list">{t('generate.inputModeList')}</option>
                </Select>
              )}
            </Field>

            {draft.inputMode === 'single' && (
              <div className="space-y-3">
                <InputItemEditor
                  idPrefix="input-single"
                  title={t('generate.inputSingleTitle')}
                  item={draft.inputImage}
                  apiKeyPresent={apiKeyPresent}
                  uploadEnabled={uploadEnabled}
                  disabled={disabled}
                  onChange={(next) => onDraftChange({ ...draft, inputImage: next })}
                  onUploadFile={onUploadFile}
                />
                <InputItemEditor
                  idPrefix="input-mask"
                  title={t('generate.inputMaskTitle')}
                  item={draft.maskImage ?? emptyDraftInputItem()}
                  apiKeyPresent={apiKeyPresent}
                  uploadEnabled={uploadEnabled}
                  disabled={disabled}
                  onChange={(next) => onDraftChange({ ...draft, maskImage: next })}
                  onUploadFile={onUploadFile}
                />
                <InputItemEditor
                  idPrefix="input-objects"
                  title={t('generate.inputObjectsTitle')}
                  item={draft.objectsImage ?? emptyDraftInputItem()}
                  apiKeyPresent={apiKeyPresent}
                  uploadEnabled={uploadEnabled}
                  disabled={disabled}
                  onChange={(next) => onDraftChange({ ...draft, objectsImage: next })}
                  onUploadFile={onUploadFile}
                />
              </div>
            )}

            {draft.inputMode === 'list' && (
              <div className="space-y-3">
                {draft.inputImages.map((item, idx) => (
                  <InputItemEditor
                    key={idx}
                    idPrefix={`input-list-${idx}`}
                    title={`#${idx + 1}`}
                    item={item}
                    apiKeyPresent={apiKeyPresent}
                    uploadEnabled={uploadEnabled}
                    disabled={disabled}
                    onChange={(next) => {
                      const updated = [...draft.inputImages];
                      updated[idx] = next;
                      onDraftChange({ ...draft, inputImages: updated });
                    }}
                    onRemove={() =>
                      onDraftChange({
                        ...draft,
                        inputImages: draft.inputImages.filter((_, i) => i !== idx),
                      })
                    }
                    onUploadFile={onUploadFile}
                  />
                ))}
                {draft.inputImages.length < 10 && (
                  <Button
                    variant="secondary"
                    size="sm"
                    disabled={disabled}
                    onClick={() =>
                      onDraftChange({
                        ...draft,
                        inputImages: [...draft.inputImages, emptyDraftInputItem()],
                      })
                    }
                  >
                    <Plus aria-hidden="true" className="size-4" />
                    {t('generate.inputAddItem')}
                  </Button>
                )}
              </div>
            )}
          </div>

          <Field id="image-generate-webhook" label={t('generate.webhookLabel')}>
            {(control) => (
              <Input
                {...control}
                readOnly
                value={webhookDisplayValue}
                className="font-mono text-xs text-ink-muted"
              />
            )}
          </Field>
        </div>
      )}

      <Dialog
        open={pendingModelSwitch !== null}
        title={t('generate.modelSwitchConfirmTitle')}
        description={t('generate.modelSwitchConfirmBody')}
        onClose={() => setPendingModelSwitch(null)}
      >
        <div className="mt-4 flex justify-end gap-3">
          <Button variant="secondary" onClick={() => setPendingModelSwitch(null)}>
            {t('generate.modelSwitchCancel')}
          </Button>
          <Button variant="primary" onClick={confirmModelSwitch}>
            {t('generate.modelSwitchConfirmAction')}
          </Button>
        </div>
      </Dialog>
    </div>
  );
}
