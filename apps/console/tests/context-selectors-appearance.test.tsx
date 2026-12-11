import { screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import tenancyMessages from '../messages/it/tenancy.json';
import { ContextSelectors } from '@/components/shell/context-selectors';
import { ProjectProvider } from '@/lib/tenancy/project-context';
import { renderWithProviders, setTenancyMock, testCompany, testProject, testUser } from './helpers';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  push: vi.fn(),
  pathname: '/dashboard',
  searchParams: new URLSearchParams(''),
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: navigation.replace,
    push: navigation.push,
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
  usePathname: () => navigation.pathname,
  useSearchParams: () => navigation.searchParams,
}));

function renderContextSelectors(options?: Parameters<typeof setTenancyMock>[0]) {
  setTenancyMock(options);
  return renderWithProviders(
    <ProjectProvider user={testUser}>
      <ContextSelectors />
    </ProjectProvider>,
  );
}

function visibleName(select: HTMLElement) {
  const label = select.closest('label');
  expect(label).not.toBeNull();
  const overlay = (label as HTMLElement).querySelector('span[aria-hidden="true"]');
  expect(overlay).not.toBeNull();
  return overlay as HTMLElement;
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.pathname = '/dashboard';
  navigation.searchParams = new URLSearchParams('');
});

describe('disabled context selectors', () => {
  it('keeps the disabled native hit target fully transparent over the custom text', async () => {
    renderContextSelectors();

    const company = await screen.findByRole('combobox', {
      name: tenancyMessages.selectors.company,
    });
    const project = screen.getByRole('combobox', { name: tenancyMessages.selectors.project });

    expect(company).toBeDisabled();
    expect(project).toBeDisabled();
    for (const select of [company, project]) {
      expect(select).toHaveClass('opacity-0', 'disabled:opacity-0');
      expect(select).toHaveClass('absolute', 'inset-0', 'h-full', 'w-full');
      expect(select.className).not.toContain('disabled:opacity-60');
      expect(select.closest('label')).toHaveClass('h-11');
    }
    expect(company).toHaveDisplayValue(tenancyMessages.selectors.companyPlaceholder);
    expect(project).toHaveDisplayValue(tenancyMessages.selectors.projectPlaceholder);
    expect(visibleName(company)).toHaveTextContent(tenancyMessages.selectors.companyPlaceholder);
    expect(visibleName(project)).toHaveTextContent(tenancyMessages.selectors.projectPlaceholder);
  });

  it('keeps the project selector transparent while disabled next to an enabled company selector', async () => {
    renderContextSelectors({ companies: [[testCompany]], projects: [[]] });

    const company = await screen.findByRole('combobox', {
      name: tenancyMessages.selectors.company,
    });
    const project = screen.getByRole('combobox', { name: tenancyMessages.selectors.project });

    await waitFor(() => expect(company).toBeEnabled());
    expect(project).toBeDisabled();
    expect(project).toHaveClass('opacity-0', 'disabled:opacity-0');
    expect(project.className).not.toContain('disabled:opacity-60');
    expect(project).toHaveDisplayValue(tenancyMessages.selectors.projectPlaceholder);
    expect(visibleName(project)).toHaveTextContent(tenancyMessages.selectors.projectPlaceholder);
    expect(visibleName(company)).toHaveTextContent(testCompany.name);
  });
});

describe('enabled context selectors', () => {
  it('keeps the enabled native select transparent with its options intact', async () => {
    renderContextSelectors({ companies: [[testCompany]], projects: [[testProject]] });

    const company = await screen.findByRole('combobox', {
      name: tenancyMessages.selectors.company,
    });
    const project = screen.getByRole('combobox', { name: tenancyMessages.selectors.project });

    await waitFor(() => expect(company).toHaveValue(testCompany.id));
    await waitFor(() => expect(project).toHaveValue(testProject.id));
    expect(company).toBeEnabled();
    expect(project).toBeEnabled();
    for (const select of [company, project]) {
      expect(select).toHaveClass('opacity-0', 'disabled:opacity-0');
      expect(select).toHaveClass('absolute', 'inset-0', 'h-full', 'w-full');
      expect(select.className).not.toContain('disabled:opacity-60');
    }
    expect(
      within(company).getByRole('option', { name: tenancyMessages.selectors.companyPlaceholder }),
    ).toBeInTheDocument();
    expect(within(company).getByRole('option', { name: testCompany.name })).toBeInTheDocument();
    expect(
      within(project).getByRole('option', { name: tenancyMessages.selectors.projectPlaceholder }),
    ).toBeInTheDocument();
    expect(within(project).getByRole('option', { name: testProject.name })).toBeInTheDocument();
  });
});
