'use client';

import { useTranslations } from 'next-intl';
import { ArrowDown, ArrowUp, X } from 'lucide-react';
import { useState } from 'react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import type { AgentMode } from '@/lib/agents/schemas';

export type TeamMemberRow = {
  agentDefinitionId: string;
  name: string;
  mode: AgentMode | null;
  role: string;
};

export type TeamMemberOption = {
  id: string;
  name: string;
  mode: AgentMode;
};

type TeamMembersEditorProps = {
  members: readonly TeamMemberRow[];
  available: readonly TeamMemberOption[];
  noneAvailableText: string;
  emptyText: string;
  onAdd: (agentId: string) => void;
  onRoleChange: (index: number, role: string) => void;
  onRemove: (index: number) => void;
  onMove: (index: number, direction: 'up' | 'down') => void;
};

export function TeamMembersEditor({
  members,
  available,
  noneAvailableText,
  emptyText,
  onAdd,
  onRoleChange,
  onRemove,
  onMove,
}: TeamMembersEditorProps) {
  const t = useTranslations('teams');
  const [selected, setSelected] = useState('');

  const handleAdd = (value: string) => {
    if (value !== '') {
      onAdd(value);
    }
    setSelected('');
  };

  return (
    <div className="flex flex-col gap-4">
      <Field id="team-member-add" label={t('editor.memberAdd')} labelHidden>
        {(control) => (
          <Select
            {...control}
            value={selected}
            onChange={(event) => handleAdd(event.target.value)}
            disabled={available.length === 0}
          >
            <option value="">{t('editor.memberAddPlaceholder')}</option>
            {available.map((option) => (
              <option key={option.id} value={option.id}>
                {option.name} · {t(`modes.${option.mode}`)}
              </option>
            ))}
          </Select>
        )}
      </Field>
      {available.length === 0 && <p className="text-sm text-ink-muted">{noneAvailableText}</p>}
      {members.length === 0 ? (
        <p className="text-sm text-ink-muted">{emptyText}</p>
      ) : (
        <ul className="flex flex-col gap-3">
          {members.map((member, index) => (
            <li
              key={member.agentDefinitionId}
              className="flex flex-wrap items-end gap-3 rounded-lg border border-border bg-surface px-4 py-3"
            >
              <div className="flex min-w-40 flex-1 flex-col gap-1.5">
                <span className="font-medium text-ink">{member.name}</span>
                {member.mode !== null && (
                  <span>
                    <Badge variant={member.mode === 'primary' ? 'accent' : 'neutral'}>
                      {t(`modes.${member.mode}`)}
                    </Badge>
                  </span>
                )}
              </div>
              <div className="w-full sm:w-56">
                <Field
                  id={`team-member-role-${member.agentDefinitionId}`}
                  label={t('editor.memberRole')}
                  labelHidden
                >
                  {(control) => (
                    <Input
                      {...control}
                      value={member.role}
                      maxLength={255}
                      onChange={(event) => onRoleChange(index, event.target.value)}
                    />
                  )}
                </Field>
              </div>
              <div className="flex items-center gap-1">
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={t('editor.memberUp', { name: member.name })}
                  disabled={index === 0}
                  onClick={() => onMove(index, 'up')}
                >
                  <ArrowUp aria-hidden="true" className="size-4" />
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={t('editor.memberDown', { name: member.name })}
                  disabled={index === members.length - 1}
                  onClick={() => onMove(index, 'down')}
                >
                  <ArrowDown aria-hidden="true" className="size-4" />
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={t('editor.memberRemove', { name: member.name })}
                  onClick={() => onRemove(index)}
                >
                  <X aria-hidden="true" className="size-4" />
                </Button>
              </div>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
