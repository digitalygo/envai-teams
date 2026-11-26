'use client';

import { Field } from '@/components/ui/field';
import { Textarea } from '@/components/ui/textarea';

type JsonFieldProps = {
  id: string;
  label: string;
  hint?: string;
  error?: string;
  value: string;
  rows?: number;
  onChange: (value: string) => void;
};

export function JsonField({ id, label, hint, error, value, rows = 8, onChange }: JsonFieldProps) {
  return (
    <Field id={id} label={label} hint={hint} error={error}>
      {(control) => (
        <Textarea
          {...control}
          rows={rows}
          spellCheck={false}
          wrap="off"
          className="font-mono text-base leading-relaxed sm:text-sm"
          value={value}
          onChange={(event) => onChange(event.target.value)}
        />
      )}
    </Field>
  );
}
