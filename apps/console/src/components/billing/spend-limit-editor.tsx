'use client';

import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useEffect, useRef, useState } from 'react';
import { SpendLimitErrorState } from '@/components/billing/spend-limit-error-state';
import { ResourceState } from '@/components/resource-state';
import { Badge } from '@/components/ui/badge';
import { focusInvalidSaveField, useSaveOutcome } from '@/components/save-outcome';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { ApiError, isBillingDisabledError } from '@/lib/api/errors';
import { formatUtcDateTime } from '@/lib/format-date';
import {
  emptySpendLimitFormState,
  isSpendLimitFormDirty,
  spendLimitFormIssues,
  spendLimitFormStateFromSnapshot,
  spendLimitUpdateBody,
  timezoneOptionsWith,
  type SpendLimitFormIssue,
  type SpendLimitFormState,
} from '@/lib/billing/form-state';
import { formatMoney, moneyCompare } from '@/lib/billing/money';
import {
  apiKeySpendLimitQueryKey,
  getApiKeySpendLimit,
  getProjectSpendLimit,
  projectSpendLimitQueryKey,
  updateApiKeySpendLimit,
  updateProjectSpendLimit,
  type SpendLimitUpdate,
} from '@/lib/billing/service';
import type { SpendLimit } from '@/lib/billing/schemas';
import { useDraftGuard } from '@/lib/tenancy/project-context';

export type SpendLimitEditorProps = {
  companyId: string;
  userId: string;
  projectId: string;
  scopeKind: 'project' | 'api_key';
  scopeId: string;
  allowedKeyIds: readonly string[];
  title: string;
  editActionInHeader?: boolean;
};

const issueKeys: Record<SpendLimitFormIssue, string> = {
  limitAmountInvalid: 'limitAmountInvalid',
  limitAmountNegative: 'limitAmountNegative',
  limitEveryInvalid: 'limitEveryInvalid',
  limitAnchorRequired: 'limitAnchorRequired',
  limitTimezoneInvalid: 'limitTimezoneInvalid',
};

function issueError(
  issues: SpendLimitFormIssue[],
  candidates: SpendLimitFormIssue[],
  translate: (key: string) => string,
): string | undefined {
  const detected = candidates.find((candidate) => issues.includes(candidate));
  return detected === undefined ? undefined : translate(`errors.${issueKeys[detected]}`);
}

export function SpendLimitEditor({
  companyId,
  userId,
  projectId,
  scopeKind,
  scopeId,
  allowedKeyIds,
  title,
  editActionInHeader = false,
}: SpendLimitEditorProps) {
  const t = useTranslations('billing.limits');
  const saveNotice = useSaveOutcome();
  const queryClient = useQueryClient();
  const scope = { companyId, userId };
  const [formOverride, setFormOverride] = useState<SpendLimitFormState | null>(null);
  const [editing, setEditing] = useState(false);
  const [issues, setIssues] = useState<SpendLimitFormIssue[]>([]);
  const [failure, setFailure] = useState<ApiError | null>(null);
  const [pending, setPending] = useState(false);
  const scopeTokenRef = useRef<symbol | null>(null);
  useEffect(() => {
    scopeTokenRef.current = Symbol();
    return () => {
      scopeTokenRef.current = null;
    };
  }, [userId, companyId, projectId, scopeId]);

  const limitQuery = useQuery<SpendLimit, ApiError>({
    queryKey:
      scopeKind === 'project'
        ? projectSpendLimitQueryKey(scope, scopeId)
        : apiKeySpendLimitQueryKey(scope, scopeId),
    queryFn: ({ signal }) =>
      scopeKind === 'project'
        ? getProjectSpendLimit({ projectId: scopeId, signal })
        : getApiKeySpendLimit({ projectId, apiKeyId: scopeId, allowedKeyIds, signal }),
  });

  const snapshot = limitQuery.data ?? null;
  const snapshotForm =
    snapshot === null ? emptySpendLimitFormState() : spendLimitFormStateFromSnapshot(snapshot);
  const form = formOverride ?? snapshotForm;
  const dirty = formOverride !== null && isSpendLimitFormDirty(form, snapshotForm);
  const canManage = snapshot?.can_manage ?? false;
  const disabledBySave = failure !== null && isBillingDisabledError(failure);

  useDraftGuard({
    dirty,
    pending,
    message: t('leaveWarning'),
  });

  async function submitForm(): Promise<void> {
    saveNotice.clear?.();
    const detected = spendLimitFormIssues(form);
    setIssues(detected);
    if (detected.length > 0) {
      saveNotice.invalid(t('errors.summary'));
      const target = {
        limitAmountInvalid: 'amount',
        limitAmountNegative: 'amount',
        limitEveryInvalid: 'every',
        limitAnchorRequired: 'anchor',
        limitTimezoneInvalid: 'timezone',
      }[detected[0]!];
      focusInvalidSaveField(`billing-limit-${target}-${scopeId}`);
      return;
    }
    const body = spendLimitUpdateBody(form);
    if (body === null) {
      setIssues(['limitAmountInvalid']);
      saveNotice.invalid(t('errors.summary'));
      focusInvalidSaveField(`billing-limit-amount-${scopeId}`);
      return;
    }
    const update: SpendLimitUpdate = { amount: body.amount, reset: body.reset };
    setFailure(null);
    const token = scopeTokenRef.current;
    setPending(true);
    try {
      await (scopeKind === 'project'
        ? updateProjectSpendLimit({ projectId: scopeId, update })
        : updateApiKeySpendLimit({ projectId, apiKeyId: scopeId, allowedKeyIds, update }));
      if (scopeTokenRef.current !== token) {
        return;
      }
      setEditing(false);
      setFormOverride(null);
      saveNotice.success(t('saved'));
      await queryClient.invalidateQueries({
        queryKey:
          scopeKind === 'project'
            ? projectSpendLimitQueryKey(scope, scopeId)
            : apiKeySpendLimitQueryKey(scope, scopeId),
      });
    } catch (error) {
      if (scopeTokenRef.current !== token) {
        return;
      }
      const apiError = error instanceof ApiError ? error : new ApiError('server');
      setFailure(apiError);
      if (isBillingDisabledError(apiError)) {
        saveNotice.failure(apiError, t('disabledBody'), t('disabledTitle'));
      } else {
        saveNotice.failure(apiError, undefined, t('updateErrorTitle'));
      }
    } finally {
      if (scopeTokenRef.current === token) {
        setPending(false);
      }
    }
  }

  const editAction = canManage && !editing && !limitQuery.isError && (
    <Button
      variant="secondary"
      size={editActionInHeader ? 'sm' : undefined}
      className={editActionInHeader ? 'ml-auto min-h-11 shrink-0 sm:min-h-9' : undefined}
      onClick={() => {
        setEditing(true);
        setFormOverride(snapshotForm);
      }}
    >
      {t('editAction')}
    </Button>
  );

  return (
    <Card>
      <CardHeader
        className={
          editActionInHeader ? 'flex-row flex-wrap items-center justify-between gap-3' : undefined
        }
      >
        <CardTitle>{title}</CardTitle>
        {editActionInHeader && editAction}
      </CardHeader>
      <CardContent className="flex flex-col gap-5">
        {limitQuery.isPending ? (
          <ResourceState variant="loading" title={t('loading')} compact />
        ) : limitQuery.isError && limitQuery.error !== null ? (
          <SpendLimitErrorState
            error={limitQuery.error}
            action="load"
            onRetry={() => void limitQuery.refetch()}
          />
        ) : snapshot === null ? null : editing && canManage ? (
          <form
            className="flex flex-col gap-4"
            noValidate
            onSubmit={(event) => {
              event.preventDefault();
              void submitForm();
            }}
          >
            <Field
              id={`billing-limit-amount-${scopeId}`}
              label={t('amountLabel')}
              hint={t('amountHint')}
              error={issueError(issues, ['limitAmountInvalid', 'limitAmountNegative'], (key) =>
                t(key),
              )}
            >
              {(control) => (
                <Input
                  {...control}
                  name="amount"
                  inputMode="decimal"
                  autoComplete="off"
                  value={form.amount}
                  onChange={(event) => {
                    setFormOverride({ ...form, amount: event.target.value });
                    setIssues([]);
                  }}
                />
              )}
            </Field>
            <Field id={`billing-limit-reset-mode-${scopeId}`} label={t('resetModeLabel')}>
              {(control) => (
                <Select
                  {...control}
                  name="resetMode"
                  value={form.resetMode}
                  onChange={(event) => {
                    setFormOverride({
                      ...form,
                      resetMode: event.target.value === 'calendar' ? 'calendar' : 'none',
                    });
                    setIssues([]);
                  }}
                >
                  <option value="none">{t('resetModeNone')}</option>
                  <option value="calendar">{t('resetModeCalendar')}</option>
                </Select>
              )}
            </Field>
            {form.resetMode === 'calendar' && (
              <>
                <Field id={`billing-limit-unit-${scopeId}`} label={t('unitLabel')}>
                  {(control) => (
                    <Select
                      {...control}
                      name="unit"
                      value={form.unit}
                      onChange={(event) => {
                        setFormOverride({
                          ...form,
                          unit: event.target.value as SpendLimitFormState['unit'],
                        });
                        setIssues([]);
                      }}
                    >
                      <option value="hour">{t('resetUnit.hour')}</option>
                      <option value="day">{t('resetUnit.day')}</option>
                      <option value="week">{t('resetUnit.week')}</option>
                      <option value="month">{t('resetUnit.month')}</option>
                    </Select>
                  )}
                </Field>
                <Field
                  id={`billing-limit-every-${scopeId}`}
                  label={t('everyLabel')}
                  hint={t('everyHint')}
                  error={issueError(issues, ['limitEveryInvalid'], (key) => t(key))}
                >
                  {(control) => (
                    <Input
                      {...control}
                      name="every"
                      inputMode="numeric"
                      value={form.every}
                      onChange={(event) => {
                        setFormOverride({ ...form, every: event.target.value });
                        setIssues([]);
                      }}
                    />
                  )}
                </Field>
                <Field
                  id={`billing-limit-anchor-${scopeId}`}
                  label={t('anchorLabel')}
                  error={issueError(issues, ['limitAnchorRequired'], (key) => t(key))}
                >
                  {(control) => (
                    <Input
                      {...control}
                      name="anchorAt"
                      type="datetime-local"
                      value={form.anchorAt}
                      onChange={(event) => {
                        setFormOverride({ ...form, anchorAt: event.target.value });
                        setIssues([]);
                      }}
                    />
                  )}
                </Field>
                <Field
                  id={`billing-limit-timezone-${scopeId}`}
                  label={t('timezoneLabel')}
                  error={issueError(issues, ['limitTimezoneInvalid'], (key) => t(key))}
                >
                  {(control) => (
                    <Select
                      {...control}
                      name="timezone"
                      value={form.timezone}
                      onChange={(event) => {
                        setFormOverride({ ...form, timezone: event.target.value });
                        setIssues([]);
                      }}
                    >
                      {timezoneOptionsWith(form.timezone).map((timezone) => (
                        <option key={timezone} value={timezone}>
                          {timezone}
                        </option>
                      ))}
                    </Select>
                  )}
                </Field>
                <p className="text-sm leading-relaxed text-ink-muted">{t('scheduleWarning')}</p>
              </>
            )}
            <div className="flex flex-wrap gap-3">
              <Button type="submit" disabled={pending || disabledBySave}>
                {pending ? t('savePending') : t('saveAction')}
              </Button>
              <Button
                type="button"
                variant="secondary"
                disabled={pending}
                onClick={() => {
                  setEditing(false);
                  setFormOverride(null);
                  setIssues([]);
                }}
              >
                {t('cancelAction')}
              </Button>
            </div>
          </form>
        ) : (
          <div className="flex flex-col gap-4">
            <dl className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div className="flex flex-col gap-1">
                <dt className="text-sm text-ink-muted">{t('capLabel')}</dt>
                <dd className="flex flex-wrap items-center gap-2 text-base font-semibold text-ink">
                  {snapshot.amount === null ? t('capNone') : formatMoney(snapshot.amount)}
                  {snapshot.amount !== null &&
                    moneyCompare(snapshot.amount, '0.000000000000') === 0 && (
                      <Badge variant="neutral">{t('capZeroNote')}</Badge>
                    )}
                </dd>
              </div>
              <div className="flex flex-col gap-1">
                <dt className="text-sm text-ink-muted">{t('resetLabel')}</dt>
                <dd className="text-base text-ink">
                  {snapshot.reset === null
                    ? t('resetNone')
                    : t('resetOf', {
                        every: snapshot.reset.every,
                        unit: t(`resetUnit.${snapshot.reset.unit}`),
                      })}
                </dd>
              </div>
            </dl>
            {snapshot.period !== null && snapshot.period !== undefined && (
              <div className="flex flex-col gap-2 rounded-lg border border-border bg-surface-muted px-4 py-3">
                <p className="text-sm font-medium text-ink">{t('periodTitle')}</p>
                <dl className="grid grid-cols-1 gap-2 text-sm sm:grid-cols-2">
                  <div className="flex justify-between gap-2">
                    <dt className="text-ink-muted">{t('spentLabel')}</dt>
                    <dd className="text-ink">{formatMoney(snapshot.period.spent)}</dd>
                  </div>
                  <div className="flex justify-between gap-2">
                    <dt className="text-ink-muted">{t('reservedLabel')}</dt>
                    <dd className="text-ink">{formatMoney(snapshot.period.reserved)}</dd>
                  </div>
                  <div className="flex justify-between gap-2">
                    <dt className="text-ink-muted">{t('remainingLabel')}</dt>
                    <dd className="text-ink">
                      {snapshot.period.remaining === null || snapshot.period.remaining === undefined
                        ? t('remainingNone')
                        : formatMoney(snapshot.period.remaining)}
                    </dd>
                  </div>
                  <div className="flex justify-between gap-2">
                    <dt className="text-ink-muted">{t('resetAtLabel')}</dt>
                    <dd className="text-ink">
                      {snapshot.period.ends_at === null || snapshot.period.ends_at === undefined
                        ? t('resetAtNone')
                        : (formatUtcDateTime(snapshot.period.ends_at) ?? t('resetAtNone'))}
                    </dd>
                  </div>
                </dl>
              </div>
            )}
            {canManage ? (
              !editActionInHeader && <div>{editAction}</div>
            ) : (
              <p className="text-sm leading-relaxed text-ink-muted">{t('readOnlyNote')}</p>
            )}
          </div>
        )}
      </CardContent>
    </Card>
  );
}
