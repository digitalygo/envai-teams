import { SaveOutcomeProvider } from '@/components/save-outcome';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { NextIntlClientProvider } from 'next-intl';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import filesystemMessages from '../messages/it/filesystem.json';
import workspaceMessages from '../messages/it/workspaces.json';
import { messages } from '@/i18n/messages';
import { ApiError } from '@/lib/api/errors';
import { sessionQueryKey, useSession } from '@/lib/auth/hooks';
import { fetchMe } from '@/lib/auth/service';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import type { WorkspaceFile } from '@/lib/filesystem/schemas';
import { FilesystemExplorer } from '@/components/filesystem/filesystem-explorer';
import {
  createWorkspaceFile,
  deleteWorkspaceFile,
  downloadWorkspaceFile,
  readWorkspaceFile,
  updateWorkspaceFile,
  workspaceFileQueryKey,
} from '@/lib/filesystem/service';
import { createTestQueryClient, testUser } from './helpers';

const services = vi.hoisted(() => ({
  create: vi.fn(),
  remove: vi.fn(),
  download: vi.fn(),
  read: vi.fn(),
  update: vi.fn(),
}));

vi.mock('@/lib/auth/service', () => ({ fetchMe: vi.fn() }));

vi.mock('@/lib/filesystem/service', async () => {
  const actual = await vi.importActual<typeof import('@/lib/filesystem/service')>(
    '@/lib/filesystem/service',
  );
  return {
    ...actual,
    createWorkspaceFile: services.create,
    deleteWorkspaceFile: services.remove,
    downloadWorkspaceFile: services.download,
    readWorkspaceFile: services.read,
    updateWorkspaceFile: services.update,
  };
});

const scope = { companyId: 'cmp-a', projectId: 'prj-a' };
const rootDirectory: WorkspaceFile = {
  path: '/',
  name: '',
  type: 'directory',
  size: 0,
  modified_at: null,
  mime_type: null,
  entries: [
    {
      path: '/skills',
      name: 'skills',
      type: 'directory',
      size: 0,
      modified_at: null,
      mime_type: null,
    },
    {
      path: '/page.html',
      name: 'page.html',
      type: 'file',
      size: 26,
      modified_at: null,
      mime_type: 'text/html',
    },
    {
      path: '/archive.bin',
      name: 'archive.bin',
      type: 'file',
      size: 12,
      modified_at: null,
      mime_type: 'application/octet-stream',
    },
  ],
};
const skillsDirectory: WorkspaceFile = {
  path: '/skills',
  name: 'skills',
  type: 'directory',
  size: 0,
  modified_at: null,
  mime_type: null,
  entries: [],
};
const htmlFile: WorkspaceFile = {
  path: '/page.html',
  name: 'page.html',
  type: 'file',
  size: 26,
  modified_at: null,
  mime_type: 'text/html',
  content: '<script>window.pwned = true</script>',
};
const binaryFile: WorkspaceFile = {
  path: '/archive.bin',
  name: 'archive.bin',
  type: 'file',
  size: 12,
  modified_at: null,
  mime_type: 'application/octet-stream',
};

function directory(path: string, entries: WorkspaceFile['entries'] = []): WorkspaceFile {
  return {
    path,
    name: path.split('/').pop() ?? '',
    type: 'directory',
    size: 0,
    modified_at: null,
    mime_type: null,
    entries,
  };
}

function textFile(path: string, content = 'Initial text\n'): WorkspaceFile {
  return {
    path,
    name: path.split('/').pop() ?? '',
    type: 'file',
    size: content.length,
    modified_at: null,
    mime_type: path.endsWith('.html') ? 'text/html' : 'text/plain',
    content,
  };
}

function SessionProbe() {
  useSession();
  return null;
}

type RenderExplorerOptions = {
  queryClient?: QueryClient;
  observeSession?: boolean;
};

function renderExplorer(
  path: string,
  file: WorkspaceFile = rootDirectory,
  currentScope: TenancyScope | null = scope,
  options: RenderExplorerOptions = {},
) {
  const queryClient =
    options.queryClient ??
    new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: Number.POSITIVE_INFINITY } },
    });
  const onNavigatePath = vi.fn();
  const onGuardChange = vi.fn();
  const result = render(
    <NextIntlClientProvider
      locale="it"
      messages={{ ...messages, filesystem: filesystemMessages, workspaces: workspaceMessages }}
      timeZone="Europe/Rome"
    >
      <QueryClientProvider client={queryClient}>
        <SaveOutcomeProvider>
          <FilesystemExplorer
            scope={currentScope}
            workspaceId="wsp-a"
            path={path}
            onNavigatePath={onNavigatePath}
            onGuardChange={onGuardChange}
          />
          {options.observeSession && <SessionProbe />}
        </SaveOutcomeProvider>
      </QueryClientProvider>
    </NextIntlClientProvider>,
  );
  return { ...result, queryClient, onNavigatePath, onGuardChange, file };
}

function submitButton(name: string): HTMLButtonElement {
  const button = screen
    .getAllByRole('button', { name })
    .find((candidate) => candidate.closest('form') !== null);
  if (button === undefined) {
    throw new Error(`Missing form button: ${name}`);
  }
  return button as HTMLButtonElement;
}

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(readWorkspaceFile).mockImplementation(async ({ path }) => {
    if (path === '/') return rootDirectory;
    if (path === '/skills') return skillsDirectory;
    if (path === '/MEMORY.md') throw new ApiError('notFound', 404);
    if (path === '/page.html') return htmlFile;
    if (path === '/archive.bin') return binaryFile;
    if (path === '/folder') return directory('/folder');
    if (path === '/folder/note.txt') return textFile('/folder/note.txt');
    if (path === '/missing.txt') throw new ApiError('notFound', 404);
    if (path === '/unavailable.txt') throw new ApiError('unavailable', 503);
    return directory(path);
  });
  vi.mocked(createWorkspaceFile).mockImplementation(async ({ path, content }) =>
    textFile(path, content),
  );
  vi.mocked(updateWorkspaceFile).mockImplementation(async ({ path, content }) =>
    textFile(path, content),
  );
  vi.mocked(deleteWorkspaceFile).mockResolvedValue(undefined);
  vi.mocked(downloadWorkspaceFile).mockResolvedValue(new Blob(['download bytes']));
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('filesystem explorer', () => {
  it('browses relative API entries as canonical paths and searches only the current folder', async () => {
    const user = userEvent.setup();
    const view = renderExplorer('/');

    expect(await screen.findByRole('button', { name: /skills/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /page.html/ })).toBeInTheDocument();
    await user.type(screen.getByRole('textbox', { name: 'Cerca nella cartella corrente' }), 'page');
    expect(screen.getByRole('button', { name: /page.html/ })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /archive.bin/ })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /page.html/ }));

    expect(view.onNavigatePath).toHaveBeenCalledWith('/page.html');
  });

  it('shows managed Wiki Pages without changing the workspace path', async () => {
    const user = userEvent.setup();
    const pages = directory('/wiki/artifacts');
    vi.mocked(readWorkspaceFile).mockResolvedValueOnce(
      directory('/wiki', [pages, directory('/wiki/raw')]),
    );
    const view = renderExplorer('/wiki');

    expect(await screen.findByRole('button', { name: /Pages/ })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /artifacts/ })).not.toBeInTheDocument();
    await user.type(
      screen.getByRole('textbox', { name: 'Cerca nella cartella corrente' }),
      'pages',
    );
    expect(screen.queryByRole('button', { name: /raw/ })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Pages/ }));
    expect(view.onNavigatePath).toHaveBeenCalledWith('/wiki/artifacts');
    view.unmount();

    renderExplorer('/wiki/artifacts');
    const breadcrumbs = screen.getByRole('navigation', { name: 'Percorso del workspace' });
    expect(within(breadcrumbs).getByRole('button', { name: 'Pages' })).toBeDisabled();
  });

  it('keeps the names of generic artifact and folders outside the Wiki', async () => {
    vi.mocked(readWorkspaceFile).mockResolvedValue(
      directory('/', [directory('/artifact'), directory('/artifacts')]),
    );
    renderExplorer('/');

    const names = within(await screen.findByRole('list'));
    expect(names.getByText('artifact', { exact: true })).toBeVisible();
    expect(names.getByText('artifacts', { exact: true })).toBeVisible();
    expect(screen.queryByRole('button', { name: /Pages/ })).not.toBeInTheDocument();
  });

  it('sorts folders before files in the current directory', async () => {
    const entries: NonNullable<WorkspaceFile['entries']> = [
      {
        path: '/sort/alpha.md',
        name: 'alpha.md',
        type: 'file',
        size: 4,
        modified_at: null,
        mime_type: 'text/markdown',
      },
      {
        path: '/sort/zebra',
        name: 'zebra',
        type: 'directory',
        size: 0,
        modified_at: null,
        mime_type: null,
      },
    ];
    vi.mocked(readWorkspaceFile).mockResolvedValue(directory('/sort', entries));
    renderExplorer('/sort', directory('/sort', entries));
    const listedEntries = within(await screen.findByRole('list')).getAllByRole('button');

    expect(listedEntries.map((entry) => entry.textContent?.trim())).toEqual([
      'zebraCartella',
      'alpha.mdFile',
    ]);
  });

  it('keeps the filesystem read disabled without a project scope', async () => {
    renderExplorer('/', rootDirectory, null);

    expect(await screen.findByText('Caricamento dei file')).toBeInTheDocument();
    expect(readWorkspaceFile).not.toHaveBeenCalled();
  });

  it('keeps HTML content in a plain text editor and saves the captured file', async () => {
    const user = userEvent.setup();
    renderExplorer('/page.html', htmlFile);
    const editor = await screen.findByRole('textbox', { name: 'Contenuto del file' });

    expect(editor).toHaveValue('<script>window.pwned = true</script>');
    expect(document.querySelector('script')).toBeNull();
    await user.clear(editor);
    await user.type(editor, '<h1>Testo</h1>');
    expect(await screen.findByText('Modifiche non salvate')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Salva file' }));

    await waitFor(() =>
      expect(updateWorkspaceFile).toHaveBeenCalledWith({
        projectId: scope.projectId,
        workspaceId: 'wsp-a',
        path: '/page.html',
        content: '<h1>Testo</h1>',
      }),
    );
    expect(await screen.findByText('Nessuna modifica da salvare')).toBeInTheDocument();
  });

  it('keeps the file editor at a 16px base font for mobile zoom safety', async () => {
    renderExplorer('/page.html', htmlFile);
    const editor = await screen.findByRole('textbox', { name: 'Contenuto del file' });

    expect(editor.className).toMatch(/(?:^|\s)text-base(?:\s|$)/);
    expect(editor.className).toContain('sm:text-sm');
  });

  it('keeps the new file textarea at a 16px base font for mobile zoom safety', async () => {
    const user = userEvent.setup();
    renderExplorer('/');
    await user.click(await screen.findByRole('button', { name: 'Crea file' }));
    const content = screen.getByLabelText('Contenuto iniziale');

    expect(content.className).toMatch(/(?:^|\s)text-base(?:\s|$)/);
    expect(content.className).toContain('sm:text-sm');
  });

  it('confirms before leaving an unsaved file and keeps the draft when the user stays', async () => {
    const user = userEvent.setup();
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const view = renderExplorer('/page.html', htmlFile);
    const editor = await screen.findByRole('textbox', { name: 'Contenuto del file' });
    await user.type(editor, ' draft');
    await user.click(screen.getByRole('button', { name: 'Wiki' }));

    expect(confirm).toHaveBeenCalledWith(filesystemMessages.leaveWarning);
    expect(view.onNavigatePath).not.toHaveBeenCalled();
    expect(editor).toHaveValue('<script>window.pwned = true</script> draft');
  });

  it('does not restore a captured file response after the editor unmounts', async () => {
    const user = userEvent.setup();
    let resolveUpdate: ((file: WorkspaceFile) => void) | undefined;
    vi.mocked(updateWorkspaceFile).mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveUpdate = resolve;
        }),
    );
    const view = renderExplorer('/page.html', htmlFile);
    const editor = await screen.findByRole('textbox', { name: 'Contenuto del file' });
    await user.type(editor, ' draft');
    await user.click(screen.getByRole('button', { name: 'Salva file' }));
    view.unmount();

    await act(async () => {
      resolveUpdate?.(textFile('/page.html', 'Stale result'));
    });
    expect(
      view.queryClient.getQueryData(workspaceFileQueryKey(scope, 'wsp-a', '/page.html')),
    ).toBeUndefined();
    expect(view.onNavigatePath).not.toHaveBeenCalled();
  });

  it('clears the editor and navigates after the user confirms leaving a draft', async () => {
    const user = userEvent.setup();
    vi.spyOn(window, 'confirm').mockReturnValue(true);
    const view = renderExplorer('/page.html', htmlFile);
    await user.type(await screen.findByRole('textbox', { name: 'Contenuto del file' }), ' draft');
    await user.click(screen.getByRole('button', { name: 'Memoria' }));

    expect(view.onNavigatePath).toHaveBeenCalledWith('/MEMORY.md');
  });

  it('keeps a dirty file creation draft until the user confirms cancellation', async () => {
    const user = userEvent.setup();
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
    renderExplorer('/');
    await user.click(await screen.findByRole('button', { name: 'Crea file' }));
    await user.type(screen.getByLabelText('Percorso del file'), '/notes/draft.md');
    await user.type(screen.getByLabelText('Contenuto iniziale'), 'Bozza');
    await user.click(screen.getByRole('button', { name: 'Annulla' }));

    expect(confirm).toHaveBeenCalledWith(filesystemMessages.leaveWarning);
    expect(screen.getByLabelText('Percorso del file')).toHaveValue('/notes/draft.md');

    confirm.mockReturnValue(true);
    await user.click(screen.getByRole('button', { name: 'Annulla' }));
    expect(screen.queryByLabelText('Percorso del file')).not.toBeInTheDocument();
  });

  it('keeps a file creation draft when the user declines switching to a skill', async () => {
    const user = userEvent.setup();
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
    renderExplorer('/');
    await user.click(await screen.findByRole('button', { name: 'Crea file' }));
    await user.type(screen.getByLabelText('Percorso del file'), '/notes/draft.md');
    await user.type(screen.getByLabelText('Contenuto iniziale'), 'Bozza da conservare');
    await user.click(screen.getByRole('button', { name: 'Crea skill' }));

    expect(confirm).toHaveBeenCalledWith(filesystemMessages.leaveWarning);
    expect(screen.getByLabelText('Percorso del file')).toHaveValue('/notes/draft.md');
    expect(screen.getByLabelText('Contenuto iniziale')).toHaveValue('Bozza da conservare');
    expect(screen.queryByLabelText('Nome della skill')).not.toBeInTheDocument();
    expect(createWorkspaceFile).not.toHaveBeenCalled();
  });

  it('resets the file creation draft after confirming a switch to a skill', async () => {
    const user = userEvent.setup();
    vi.spyOn(window, 'confirm').mockReturnValue(true);
    renderExplorer('/');
    await user.click(await screen.findByRole('button', { name: 'Crea file' }));
    await user.type(screen.getByLabelText('Percorso del file'), '/notes/draft.md');
    await user.type(screen.getByLabelText('Contenuto iniziale'), 'Bozza da scartare');
    await user.click(screen.getByRole('button', { name: 'Crea skill' }));

    expect(await screen.findByRole('heading', { name: 'Crea una skill' })).toBeInTheDocument();
    expect(screen.queryByLabelText('Percorso del file')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Contenuto iniziale')).not.toBeInTheDocument();
    expect(screen.getByLabelText('Nome della skill')).toHaveValue('');
    expect(createWorkspaceFile).not.toHaveBeenCalled();
  });

  it('blocks manual creation inside the managed Wiki and keeps ordinary folders writable', async () => {
    const user = userEvent.setup();
    renderExplorer('/wiki', directory('/wiki'));
    await user.click(await screen.findByRole('button', { name: 'Crea file' }));
    const path = screen.getByLabelText('Percorso del file');
    await user.type(path, '/wiki/nota.md');
    await user.type(screen.getByLabelText('Contenuto iniziale'), 'Nota di test');

    expect(path).toHaveAccessibleDescription(filesystemMessages.errors.managedWikiCreatePath);
    expect(submitButton('Crea file')).toBeDisabled();
    expect(createWorkspaceFile).not.toHaveBeenCalled();

    await user.clear(path);
    await user.type(path, '/wiki-notes/nota.md');
    expect(submitButton('Crea file')).toBeEnabled();
  });

  it('creates a nested text file through the existing file endpoint', async () => {
    const user = userEvent.setup();
    renderExplorer('/');
    await user.click(await screen.findByRole('button', { name: 'Crea file' }));
    await user.type(screen.getByLabelText('Percorso del file'), '/notes/new.md');
    await user.type(screen.getByLabelText('Contenuto iniziale'), '# Note\n');
    await user.click(submitButton('Crea file'));

    await waitFor(() =>
      expect(createWorkspaceFile).toHaveBeenCalledWith({
        projectId: scope.projectId,
        workspaceId: 'wsp-a',
        path: '/notes/new.md',
        content: '# Note\n',
      }),
    );
  });

  it('rejects an unsafe new file path before calling the API', async () => {
    const user = userEvent.setup();
    renderExplorer('/');
    await user.click(await screen.findByRole('button', { name: 'Crea file' }));
    await user.type(screen.getByLabelText('Percorso del file'), '/notes/../secret.txt');
    await user.type(screen.getByLabelText('Contenuto iniziale'), 'plain text');

    expect(screen.getByRole('alert')).toHaveTextContent('Inserisci un percorso assoluto valido');
    expect(submitButton('Crea file')).toBeDisabled();
    expect(createWorkspaceFile).not.toHaveBeenCalled();
  });

  it('shows the text byte limit before creating a file', async () => {
    const user = userEvent.setup();
    renderExplorer('/');
    await user.click(await screen.findByRole('button', { name: 'Crea file' }));
    await user.type(screen.getByLabelText('Percorso del file'), '/notes/large.txt');
    fireEvent.change(screen.getByLabelText('Contenuto iniziale'), {
      target: { value: 'a'.repeat(10 * 1024 * 1024 + 1) },
    });

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Il contenuto supera il limite di 10 MiB.',
    );
    expect(submitButton('Crea file')).toBeDisabled();
    expect(createWorkspaceFile).not.toHaveBeenCalled();
  });

  it('reports a file creation conflict without hiding the current folder', async () => {
    const user = userEvent.setup();
    vi.mocked(createWorkspaceFile).mockRejectedValue(new ApiError('conflict', 409));
    renderExplorer('/');
    await user.click(await screen.findByRole('button', { name: 'Crea file' }));
    await user.type(screen.getByLabelText('Percorso del file'), '/notes/existing.md');
    await user.type(screen.getByLabelText('Contenuto iniziale'), 'Nuovo contenuto');
    await user.click(submitButton('Crea file'));

    expect(await screen.findByRole('alert')).toHaveTextContent(
      filesystemMessages.errors.api.conflict,
    );
    expect(screen.getByRole('navigation', { name: 'Percorso del workspace' })).toBeInTheDocument();
  });

  it('requires a workspace skill description and writes it as YAML frontmatter', async () => {
    const user = userEvent.setup();
    renderExplorer('/skills', skillsDirectory);
    await user.click(await screen.findByRole('button', { name: 'Crea skill' }));
    await user.type(screen.getByLabelText('Nome della skill'), 'Review guide');
    expect(screen.getByText(/# Review guide/)).toBeInTheDocument();
    expect(submitButton('Crea skill')).toBeDisabled();
    expect(createWorkspaceFile).not.toHaveBeenCalled();
    await user.type(screen.getByLabelText('Descrizione della skill'), 'Usala per la revisione.');
    await user.click(submitButton('Crea skill'));

    await waitFor(() =>
      expect(createWorkspaceFile).toHaveBeenCalledWith({
        projectId: scope.projectId,
        workspaceId: 'wsp-a',
        path: '/skills/review-guide/SKILL.md',
        content:
          '---\nname: "review-guide"\ndescription: "Usala per la revisione."\n---\n\n# Review guide\n',
      }),
    );
  });

  it('keeps an existing undescribed workspace skill readable and blocks edits that omit YAML description', async () => {
    const path = '/skills/review-guide/SKILL.md';
    const legacy = textFile(path, '# Guida senza descrizione\n');
    vi.mocked(readWorkspaceFile).mockResolvedValue(legacy);
    const user = userEvent.setup();
    renderExplorer(path, legacy);
    const editor = await screen.findByRole('textbox', { name: 'Contenuto del file' });
    expect(editor).toHaveValue(legacy.content);
    expect(editor).toHaveAttribute('aria-invalid', 'true');
    await user.type(editor, 'Bozza');
    const save = screen.getByRole('button', { name: 'Salva file' });
    expect(save).toBeDisabled();
    expect(updateWorkspaceFile).not.toHaveBeenCalled();
    const repaired = '---\ndescription: Quando rivedi un documento.\n---\n\n# Guida\n';
    await user.clear(editor);
    fireEvent.change(editor, { target: { value: repaired } });
    expect(save).toBeEnabled();
    await user.click(save);
    await waitFor(() =>
      expect(updateWorkspaceFile).toHaveBeenCalledWith(
        expect.objectContaining({ path, content: repaired }),
      ),
    );
  });

  it('rejects a skill name that cannot become a safe directory path', async () => {
    const user = userEvent.setup();
    renderExplorer('/skills', skillsDirectory);
    await user.click(await screen.findByRole('button', { name: 'Crea skill' }));
    await user.type(screen.getByLabelText('Nome della skill'), '../private');

    expect(screen.getByText('Usa lettere e numeri separati da trattini.')).toBeInTheDocument();
    expect(submitButton('Crea skill')).toBeDisabled();
    expect(createWorkspaceFile).not.toHaveBeenCalled();
  });

  it('offers a create action when MEMORY.md is missing', async () => {
    const user = userEvent.setup();
    renderExplorer('/MEMORY.md');
    await user.click(await screen.findByRole('button', { name: 'Crea file della memoria' }));
    expect(await screen.findByText('# Memoria')).toBeInTheDocument();
    await user.click(submitButton('Crea file della memoria'));

    await waitFor(() =>
      expect(createWorkspaceFile).toHaveBeenCalledWith({
        projectId: scope.projectId,
        workspaceId: 'wsp-a',
        path: '/MEMORY.md',
        content: '# Memoria\n',
      }),
    );
  });

  it('blocks invalid URL paths without making a filesystem request', async () => {
    renderExplorer('/../../secret.txt');

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Il percorso non può contenere punti o segmenti relativi.',
    );
    expect(readWorkspaceFile).not.toHaveBeenCalled();
  });

  it('shows a typed error for missing files and lets the reader retry', async () => {
    const user = userEvent.setup();
    renderExplorer('/missing.txt');

    expect(await screen.findByRole('alert')).toHaveTextContent(messages.common.errors.notFound);
    await user.click(screen.getByRole('button', { name: 'Riprova' }));
    expect(readWorkspaceFile).toHaveBeenCalledTimes(2);
  });

  it('explains a file service outage and reloads the same workspace path on retry', async () => {
    const user = userEvent.setup();
    vi.mocked(readWorkspaceFile).mockRejectedValueOnce(new ApiError('unavailable', 503));
    renderExplorer('/skills', skillsDirectory);
    expect(await screen.findByRole('alert')).toHaveTextContent(
      filesystemMessages.errors.serviceUnavailableTitle,
    );
    expect(screen.getByRole('alert')).toHaveTextContent(
      filesystemMessages.errors.serviceUnavailableBody,
    );
    await user.click(screen.getByRole('button', { name: filesystemMessages.actions.retryFiles }));
    expect(await screen.findByRole('button', { name: 'Crea skill' })).toBeVisible();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(readWorkspaceFile).toHaveBeenCalledTimes(2);
  });

  it('offers binary files only as downloads and reports storage unavailability', async () => {
    const user = userEvent.setup();
    vi.mocked(downloadWorkspaceFile).mockRejectedValue(new ApiError('unavailable', 503));
    renderExplorer('/archive.bin', binaryFile);
    expect(
      await screen.findByText(/Questo formato non è disponibile nell'editor/),
    ).toBeInTheDocument();
    expect(screen.queryByRole('textbox', { name: 'Contenuto del file' })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Scarica file' }));

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'I file binari potrebbero richiedere uno storage non configurato.',
    );
  });

  it('locks download actions while pending and ignores a late blob after unmount', async () => {
    const user = userEvent.setup();
    let resolveDownload: ((blob: Blob) => void) | undefined;
    const createObjectUrl = vi.fn(() => 'blob:workspace-file');
    vi.mocked(downloadWorkspaceFile).mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveDownload = resolve;
        }),
    );
    vi.stubGlobal('URL', { createObjectURL: createObjectUrl, revokeObjectURL: vi.fn() });
    const view = renderExplorer('/archive.bin', binaryFile);
    const downloadButton = await screen.findByRole('button', { name: 'Scarica file' });
    await user.click(downloadButton);

    expect(downloadButton).toBeDisabled();
    await waitFor(() =>
      expect(view.onGuardChange).toHaveBeenLastCalledWith(
        expect.objectContaining({ pending: true }),
      ),
    );
    view.unmount();
    await act(async () => {
      resolveDownload?.(new Blob(['late download']));
    });

    expect(createObjectUrl).not.toHaveBeenCalled();
  });

  it('downloads an attachment and revokes its object URL', async () => {
    const user = userEvent.setup();
    const createObjectUrl = vi.fn(() => 'blob:workspace-file');
    const revokeObjectUrl = vi.fn();
    vi.stubGlobal('URL', { createObjectURL: createObjectUrl, revokeObjectURL: revokeObjectUrl });
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, 'click')
      .mockImplementation(() => undefined);
    renderExplorer('/archive.bin', binaryFile);
    await user.click(await screen.findByRole('button', { name: 'Scarica file' }));

    expect(createObjectUrl).toHaveBeenCalledWith(expect.any(Blob));
    expect(click).toHaveBeenCalled();
    await waitFor(() => expect(revokeObjectUrl).toHaveBeenCalledWith('blob:workspace-file'));
  });

  it('uses an inert fallback name when the API returns a dot-only filename', async () => {
    const user = userEvent.setup();
    const createObjectUrl = vi.fn(() => 'blob:workspace-file');
    vi.mocked(readWorkspaceFile).mockResolvedValue({ ...binaryFile, name: '..' });
    vi.stubGlobal('URL', { createObjectURL: createObjectUrl, revokeObjectURL: vi.fn() });
    const downloadedNames: string[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      downloadedNames.push(this.download);
    });
    renderExplorer('/archive.bin', binaryFile);
    await user.click(await screen.findByRole('button', { name: 'Scarica file' }));

    expect(downloadedNames).toEqual(['download']);
  });

  it('requires an explicit recursive confirmation before deleting a directory', async () => {
    const user = userEvent.setup();
    const view = renderExplorer('/folder', directory('/folder'));
    await user.click(await screen.findByRole('button', { name: 'Elimina cartella' }));
    expect(screen.getByRole('dialog')).toHaveTextContent('/folder');
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Elimina cartella' }),
    );

    await waitFor(() =>
      expect(deleteWorkspaceFile).toHaveBeenCalledWith({
        projectId: scope.projectId,
        workspaceId: 'wsp-a',
        path: '/folder',
        recursive: true,
      }),
    );
    expect(view.onNavigatePath).toHaveBeenCalledWith('/');
  });

  it.each(['/skills', '/wiki', '/'])(
    'does not expose a delete action for protected directory %s',
    async (path) => {
      const protectedDirectory = path === '/skills' ? skillsDirectory : directory(path);
      renderExplorer(path, protectedDirectory);
      await screen.findByRole('heading', { name: 'File del workspace' });

      expect(screen.queryByRole('button', { name: 'Elimina cartella' })).not.toBeInTheDocument();
    },
  );

  it.each([
    ['emailNotVerified', messages.common.errors.emailNotVerified],
    ['forbidden', messages.common.errors.forbidden],
    ['notFound', messages.common.errors.notFound],
    ['conflict', messages.common.errors.conflict],
    ['csrf', messages.common.errors.csrf],
    ['validation', messages.common.errors.validation],
    ['rateLimit', messages.common.errors.rateLimit],
    ['network', messages.common.errors.network],
    ['server', messages.common.errors.server],
  ] as const)('maps API error %s to localized guidance', async (kind, message) => {
    vi.mocked(readWorkspaceFile).mockRejectedValue(new ApiError(kind));
    renderExplorer('/unavailable.txt');

    expect(await screen.findByRole('alert')).toHaveTextContent(message);
  });

  it.each([
    ['unauthenticated', filesystemMessages.errors.api.unauthenticated],
    ['emailNotVerified', filesystemMessages.errors.api.emailNotVerified],
    ['forbidden', filesystemMessages.errors.api.forbidden],
    ['notFound', filesystemMessages.errors.api.notFound],
    ['conflict', filesystemMessages.errors.api.conflict],
    ['csrf', filesystemMessages.errors.api.csrf],
    ['validation', filesystemMessages.errors.api.validation],
    ['unavailable', filesystemMessages.errors.api.unavailable],
    ['rateLimit', filesystemMessages.errors.api.rateLimit],
    ['network', filesystemMessages.errors.api.network],
    ['server', filesystemMessages.errors.api.server],
  ] as const)('maps download error %s to localized guidance', async (kind, message) => {
    const user = userEvent.setup();
    vi.mocked(downloadWorkspaceFile).mockRejectedValue(new ApiError(kind));
    renderExplorer('/archive.bin', binaryFile);
    await user.click(await screen.findByRole('button', { name: 'Scarica file' }));

    expect(await screen.findByRole('alert')).toHaveTextContent(message);
  });

  it('clears cached management files and revalidates the session after a download 401', async () => {
    const user = userEvent.setup();
    vi.mocked(fetchMe).mockResolvedValue(testUser);
    const queryClient = createTestQueryClient();
    const cachedDocumentKey = workspaceFileQueryKey(scope, 'wsp-a', '/skills/cached/SKILL.md');
    const cachedDocument = textFile('/skills/cached/SKILL.md', 'Cached private content');
    queryClient.setQueryData(sessionQueryKey, testUser);
    queryClient.setQueryData(cachedDocumentKey, cachedDocument);
    renderExplorer('/page.html', htmlFile, scope, { queryClient, observeSession: true });
    await screen.findByRole('textbox', { name: 'Contenuto del file' });
    await waitFor(() => expect(fetchMe).toHaveBeenCalledTimes(1));
    expect(queryClient.getQueryData(cachedDocumentKey)).toEqual(cachedDocument);
    vi.mocked(downloadWorkspaceFile).mockRejectedValueOnce(new ApiError('unauthenticated', 401));

    await user.click(screen.getByRole('button', { name: 'Scarica file' }));

    expect(downloadWorkspaceFile).toHaveBeenCalledWith({
      projectId: scope.projectId,
      workspaceId: 'wsp-a',
      path: '/page.html',
    });
    expect(
      queryClient.getMutationCache().findAll({
        mutationKey: managementQueryKey(scope, 'workspace', 'wsp-a', 'files', 'download'),
        exact: true,
      }),
    ).toHaveLength(1);
    expect(await screen.findByRole('alert')).toHaveTextContent(
      filesystemMessages.errors.api.unauthenticated,
    );
    await waitFor(() => expect(fetchMe).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(queryClient.getQueryData(cachedDocumentKey)).toBeUndefined());
  });

  it('shows a validation message when file content exceeds the editor limits', async () => {
    vi.mocked(readWorkspaceFile).mockResolvedValue(textFile('/MEMORY.md', '# Memory\n'));
    renderExplorer('/MEMORY.md', textFile('/MEMORY.md', '# Memory\n'));
    const editor = await screen.findByRole('textbox', { name: 'Contenuto del file' });
    fireEvent.change(editor, { target: { value: `# Memory\n${'😀'.repeat(24001)}` } });

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Il file della memoria supera il limite di 24000 caratteri Unicode.',
    );
    expect(screen.getByRole('button', { name: 'Salva file' })).toBeDisabled();
  });
});
