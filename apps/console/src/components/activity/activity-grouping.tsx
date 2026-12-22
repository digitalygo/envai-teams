'use client';

import { useTranslations } from 'next-intl';
import { Field } from '@/components/ui/field';
import { Select } from '@/components/ui/select';
import { type ActivityGrouping, readActivityGrouping } from '@/lib/activity/buckets';

export function ActivityGroupingSelect({
  value,
  onChange,
}: {
  value: ActivityGrouping;
  onChange: (grouping: ActivityGrouping) => void;
}) {
  const t = useTranslations('activity');
  return (
    <Field id="activity-grouping" label={t('grouping')}>
      {(control) => (
        <Select
          {...control}
          value={value}
          onChange={(event) => onChange(readActivityGrouping(event.target.value))}
        >
          <option value="day">{t('groupDay')}</option>
          <option value="week">{t('groupWeek')}</option>
          <option value="month">{t('groupMonth')}</option>
        </Select>
      )}
    </Field>
  );
}
