import { fireEvent, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import {
  AssignUserCombobox,
  type AssignUserComboboxProps,
} from '@/components/settings/project-members/assign-user-combobox';
import {
  matchCandidates,
  mergeProjectAccess,
  projectAccessCandidates,
  type AssignCandidate,
} from '@/lib/project-members/access';
import type { CompanyMember } from '@/lib/company-members/schemas';
import {
  accentUser,
  assignmentAdminSelf,
  assignmentAssignedUser,
  defaultCompanyMembers,
  homonymOne,
  homonymTwo,
  renderProjectMembers,
} from './fixtures';

const rows = mergeProjectAccess({
  companyMembers: defaultCompanyMembers(),
  assignments: [assignmentAssignedUser, assignmentAdminSelf],
});
const candidates = projectAccessCandidates({ companyMembers: defaultCompanyMembers(), rows });

function manyFoldCandidates(): AssignCandidate[] {
  return Array.from({ length: 8 }, (_, index) => {
    const name = `Persona Tipo ${index + 1}`;
    const email = `persona.tipo${index + 1}@example.com`;
    return { userId: `usr_fold_${index + 1}`, name, email, searchText: `${name} ${email}` };
  });
}

function renderCombobox(overrides: Partial<AssignUserComboboxProps> = {}) {
  const onAssign = overrides.onAssign ?? vi.fn();
  const props: AssignUserComboboxProps = {
    candidates,
    status: 'ready',
    busy: false,
    ...overrides,
    onAssign,
  };
  const result = renderProjectMembers(<AssignUserCombobox {...props} />);
  const rerenderCombobox = (next: Partial<AssignUserComboboxProps> = {}) => {
    result.rerender(<AssignUserCombobox {...props} {...next} onAssign={onAssign} />);
  };
  return { onAssign, rerenderCombobox };
}

describe('assign user combobox', () => {
  it('exposes a labelled combobox with guidance and filters candidates while typing', async () => {
    const user = userEvent.setup();
    renderCombobox();

    const input = screen.getByRole('combobox', { name: 'Nome o indirizzo email' });
    expect(input).toHaveAttribute('aria-autocomplete', 'list');
    expect(input).toHaveAttribute('aria-expanded', 'false');
    expect(screen.getByText(/Digita per cercare/)).toBeInTheDocument();

    await user.type(input, 'MARIO');
    expect(input).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getAllByRole('option')).toHaveLength(2);
    expect(screen.getByText(homonymOne.email!)).toBeInTheDocument();
    expect(screen.getByText(homonymTwo.email!)).toBeInTheDocument();

    await user.clear(input);
    await user.type(input, 'jose alvarez');
    expect(screen.getAllByRole('option')).toHaveLength(1);
    expect(screen.getByText(accentUser.name!)).toBeInTheDocument();
  });

  it('selects the exact candidate with the keyboard and distinguishes homonyms', async () => {
    const user = userEvent.setup();
    const { onAssign } = renderCombobox();
    const input = screen.getByRole('combobox', { name: 'Nome o indirizzo email' });

    await user.type(input, 'mario');
    await user.keyboard('{ArrowDown}');
    const firstActive = input.getAttribute('aria-activedescendant');
    expect(firstActive).toBeTruthy();
    expect(document.getElementById(firstActive!)).toHaveTextContent(homonymOne.email!);
    expect(input).toHaveFocus();

    await user.keyboard('{ArrowDown}');
    const secondActive = input.getAttribute('aria-activedescendant');
    expect(secondActive).not.toBe(firstActive);
    expect(document.getElementById(secondActive!)).toHaveTextContent(homonymTwo.email!);

    await user.keyboard('{Enter}');
    expect(input).toHaveValue(homonymTwo.name);
    expect(input).toHaveAttribute('aria-expanded', 'false');

    await user.click(screen.getByRole('button', { name: 'Assegna utente' }));
    expect(onAssign).toHaveBeenCalledTimes(1);
    expect(onAssign).toHaveBeenCalledWith(expect.objectContaining({ userId: homonymTwo.user_id }));
  });

  it('scrolls the active option into view while keyboard navigation goes past the fold', async () => {
    const scrollIntoView = vi.fn();
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', {
      configurable: true,
      writable: true,
      value: scrollIntoView,
    });
    try {
      const user = userEvent.setup();
      const { onAssign } = renderCombobox({ candidates: manyFoldCandidates() });
      const input = screen.getByRole('combobox', { name: 'Nome o indirizzo email' });

      await user.type(input, 'tipo');
      expect(screen.getAllByRole('option')).toHaveLength(manyFoldCandidates().length);

      const activeIds: string[] = [];
      for (let index = 0; index < manyFoldCandidates().length; index += 1) {
        await user.keyboard('{ArrowDown}');
        const activeId = input.getAttribute('aria-activedescendant');
        expect(activeId).toContain(`-option-${index}`);
        activeIds.push(activeId!);
      }

      expect(scrollIntoView).toHaveBeenCalledTimes(activeIds.length);
      expect(scrollIntoView).toHaveBeenLastCalledWith({ block: 'nearest' });
      expect(scrollIntoView.mock.instances.at(-1)).toBe(document.getElementById(activeIds.at(-1)!));

      const selected = matchCandidates(manyFoldCandidates(), 'tipo').at(-1);
      await user.keyboard('{Enter}');
      expect(input).toHaveValue(selected!.name!);
      expect(input).toHaveAttribute('aria-expanded', 'false');

      await user.click(screen.getByRole('button', { name: 'Assegna utente' }));
      expect(onAssign).toHaveBeenCalledWith(expect.objectContaining({ userId: selected!.userId }));
    } finally {
      delete (HTMLElement.prototype as unknown as { scrollIntoView?: unknown }).scrollIntoView;
    }
  });

  it('keeps keyboard selection working when scrollIntoView is unavailable', async () => {
    const user = userEvent.setup();
    const { onAssign } = renderCombobox({ candidates: manyFoldCandidates() });
    const input = screen.getByRole('combobox', { name: 'Nome o indirizzo email' });

    await user.type(input, 'tipo');
    for (let index = 0; index < manyFoldCandidates().length - 1; index += 1) {
      await user.keyboard('{ArrowDown}');
    }
    expect(input.getAttribute('aria-activedescendant')).toContain('-option-6');

    await user.keyboard('{Escape}');
    expect(input).toHaveAttribute('aria-expanded', 'false');
    expect(screen.queryByRole('listbox')).toBeNull();

    await user.keyboard(
      '{ArrowUp}{ArrowUp}{ArrowUp}{ArrowUp}{ArrowUp}{ArrowUp}{ArrowUp}{ArrowDown}',
    );
    expect(input.getAttribute('aria-activedescendant')).toContain('-option-1');
    const reopened = matchCandidates(manyFoldCandidates(), 'tipo')[1];
    await user.keyboard('{Enter}');
    expect(input).toHaveValue(reopened!.name!);

    await user.click(screen.getByRole('button', { name: 'Assegna utente' }));
    expect(onAssign).toHaveBeenCalledWith(expect.objectContaining({ userId: reopened!.userId }));
  });

  it('selects a candidate with the pointer while keeping focus in the input', async () => {
    const user = userEvent.setup();
    const { onAssign } = renderCombobox();
    const input = screen.getByRole('combobox', { name: 'Nome o indirizzo email' });

    await user.type(input, 'jose');
    await user.click(screen.getByRole('option'));
    expect(input).toHaveValue(accentUser.name);
    expect(input).toHaveFocus();

    await user.click(screen.getByRole('button', { name: 'Assegna utente' }));
    expect(onAssign).toHaveBeenCalledWith(expect.objectContaining({ userId: accentUser.user_id }));
  });

  it('closes with Escape and resets the selected identity whenever the text changes', async () => {
    const user = userEvent.setup();
    const { onAssign } = renderCombobox();
    const input = screen.getByRole('combobox', { name: 'Nome o indirizzo email' });

    await user.type(input, 'mario');
    await user.keyboard('{ArrowDown}{Enter}');
    expect(screen.getByRole('button', { name: 'Assegna utente' })).toBeEnabled();

    await user.type(input, 'x');
    expect(screen.getByRole('button', { name: 'Assegna utente' })).toBeDisabled();
    await user.keyboard('{Enter}');
    expect(onAssign).not.toHaveBeenCalled();

    await user.keyboard('{Escape}');
    expect(input).toHaveAttribute('aria-expanded', 'false');
    expect(input).toHaveValue('Mario Rossix');
    await user.keyboard('{Escape}');
    expect(input).toHaveValue('');
  });

  it('never submits arbitrary typed text and discards stale selections', async () => {
    const user = userEvent.setup();
    const { onAssign } = renderCombobox();
    const input = screen.getByRole('combobox', { name: 'Nome o indirizzo email' });
    const submit = screen.getByRole('button', { name: 'Assegna utente' });

    expect(submit).toBeDisabled();
    await user.type(input, 'nome inventato{Enter}');
    expect(onAssign).not.toHaveBeenCalled();
    expect(submit).toBeDisabled();

    await user.clear(input);
    await user.type(input, 'mario.rossi1@example.com');
    await user.keyboard('{Enter}');
    expect(input).toHaveValue(homonymOne.name);
    expect(submit).toBeEnabled();

    await user.type(input, ' altrove');
    expect(submit).toBeDisabled();
    await user.click(submit);
    expect(onAssign).not.toHaveBeenCalled();
  });

  it('navigates options with ArrowUp and closes the list with Tab', async () => {
    const user = userEvent.setup();
    const { onAssign } = renderCombobox();
    const input = screen.getByRole('combobox', { name: 'Nome o indirizzo email' });

    await user.type(input, 'mario');
    await user.keyboard('{Enter}');
    expect(screen.getByRole('button', { name: 'Assegna utente' })).toBeDisabled();
    expect(onAssign).not.toHaveBeenCalled();

    await user.keyboard('{ArrowDown}{ArrowDown}{ArrowUp}');
    expect(input.getAttribute('aria-activedescendant')).toContain('-option-0');
    await user.tab();
    expect(input).toHaveAttribute('aria-expanded', 'false');
  });

  it('falls back to email and user id when a candidate has no name', async () => {
    const user = userEvent.setup();
    const { onAssign } = renderCombobox({
      candidates: [
        {
          userId: 'usr_raw_email',
          name: null,
          email: 'sola@example.com',
          searchText: 'sola@example.com',
        },
        {
          userId: 'usr_raw_bare',
          name: null,
          email: null,
          searchText: 'usr_raw_bare',
        },
      ],
    });
    const input = screen.getByRole('combobox', { name: 'Nome o indirizzo email' });

    await user.type(input, 'sola');
    await user.click(screen.getByRole('option'));
    expect(input).toHaveValue('sola@example.com');

    await user.clear(input);
    await user.type(input, 'usr_raw_bare');
    await user.click(screen.getByRole('option'));
    expect(input).toHaveValue('usr_raw_bare');

    await user.click(screen.getByRole('button', { name: 'Assegna utente' }));
    expect(onAssign).toHaveBeenCalledWith(expect.objectContaining({ userId: 'usr_raw_bare' }));
  });

  it('drops a selected candidate when a refreshed candidate list excludes them', async () => {
    const user = userEvent.setup();
    const { onAssign, rerenderCombobox } = renderCombobox();
    const input = screen.getByRole('combobox', { name: 'Nome o indirizzo email' });

    await user.type(input, 'mario.rossi1@example.com');
    await user.keyboard('{Enter}');
    expect(input).toHaveValue(homonymOne.name);

    rerenderCombobox({
      candidates: candidates.filter((candidate) => candidate.userId !== homonymOne.user_id),
    });

    expect(input).toHaveValue('');
    expect(screen.getByRole('button', { name: 'Assegna utente' })).toBeDisabled();
    fireEvent.submit(input.closest('form')!);
    expect(onAssign).not.toHaveBeenCalled();
  });

  it('drops a selected candidate that a refreshed snapshot promotes to company admin', async () => {
    const user = userEvent.setup();
    const { onAssign, rerenderCombobox } = renderCombobox();
    const input = screen.getByRole('combobox', { name: 'Nome o indirizzo email' });

    await user.type(input, 'mario.rossi2@example.com');
    await user.keyboard('{Enter}');
    expect(input).toHaveValue(homonymTwo.name);

    const promotedMembers: CompanyMember[] = defaultCompanyMembers().map((member) =>
      member.user_id === homonymTwo.user_id ? { ...member, role: 'admin' } : member,
    );
    const promotedRows = mergeProjectAccess({
      companyMembers: promotedMembers,
      assignments: [assignmentAssignedUser, assignmentAdminSelf],
    });
    rerenderCombobox({
      candidates: projectAccessCandidates({ companyMembers: promotedMembers, rows: promotedRows }),
    });

    fireEvent.submit(input.closest('form')!);
    expect(onAssign).not.toHaveBeenCalled();
    expect(input).toHaveValue('');
  });

  it('announces loading, error, and no-results states without suggestions', async () => {
    const user = userEvent.setup();
    const loading = renderProjectMembers(
      <AssignUserCombobox
        candidates={candidates}
        status="loading"
        busy={false}
        onAssign={vi.fn()}
      />,
    );
    expect(screen.getByRole('combobox')).toBeDisabled();
    expect(screen.getByText('Caricamento dei membri in corso…')).toBeInTheDocument();
    loading.unmount();

    const failed = renderProjectMembers(
      <AssignUserCombobox candidates={candidates} status="error" busy={false} onAssign={vi.fn()} />,
    );
    expect(screen.getByRole('combobox')).toBeDisabled();
    expect(
      screen.getByText("Impossibile caricare i membri dell'azienda. Riprova."),
    ).toBeInTheDocument();
    failed.unmount();

    renderCombobox();
    await user.type(screen.getByRole('combobox'), 'zzz');
    expect(screen.getByText('Nessun risultato')).toBeInTheDocument();
    expect(screen.queryAllByRole('option')).toHaveLength(0);
  });

  it('disables the field and the action while an assignment is pending', () => {
    renderCombobox({ busy: true });

    expect(screen.getByRole('combobox')).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Assegnazione in corso…' })).toBeDisabled();
  });
});
