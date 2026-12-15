import { describe, expect, it } from 'vitest';
import ManagementRouteLayout from '@/app/(management)/layout';
import AccountPage from '@/app/(management)/account/page';
import ActivityPage from '@/app/(management)/activity/page';
import ActivityExplorePage from '@/app/(management)/activity/explore/page';
import AgentsPage from '@/app/(management)/agents/page';
import ApiKeysPage from '@/app/(management)/api-keys/page';
import BillingPage from '@/app/(management)/billing/page';
import DashboardPage from '@/app/(management)/dashboard/page';
import EventsPage from '@/app/(management)/events/page';
import ImagesPage from '@/app/(management)/images/page';
import ImageGeneratePage from '@/app/(management)/images/generate/page';
import ProjectCreatePage from '@/app/(management)/projects/new/page';
import CompanySettingsPage from '@/app/(management)/settings/company/page';
import CompanyBillingSettingsPage from '@/app/(management)/settings/company/billing/page';
import ProjectSettingsPage from '@/app/(management)/settings/project/page';
import SkillsPage from '@/app/(management)/skills/page';
import TeamPage from '@/app/(management)/team/page';
import TestChatPage from '@/app/(management)/team/test/page';
import WorkspacePage from '@/app/(management)/workspace/page';
import RootRedirectPage from '@/app/page';
import LoginPage from '@/app/login/page';
import RegisterPage from '@/app/register/page';
import VerifyEmailPage from '@/app/verify-email/page';
import InvitationAcceptPage from '@/app/invitations/accept/page';

const routeExports = [
  ['shared management layout', ManagementRouteLayout],
  ['account', AccountPage],
  ['activity', ActivityPage],
  ['activity explore', ActivityExplorePage],
  ['agents', AgentsPage],
  ['api keys', ApiKeysPage],
  ['billing bookmark', BillingPage],
  ['dashboard', DashboardPage],
  ['events', EventsPage],
  ['images', ImagesPage],
  ['images generate', ImageGeneratePage],
  ['project create', ProjectCreatePage],
  ['company settings', CompanySettingsPage],
  ['company billing settings', CompanyBillingSettingsPage],
  ['project settings', ProjectSettingsPage],
  ['project skills', SkillsPage],
  ['team', TeamPage],
  ['team test chat', TestChatPage],
  ['workspace', WorkspacePage],
  ['root redirect', RootRedirectPage],
  ['login', LoginPage],
  ['register', RegisterPage],
  ['verify email', VerifyEmailPage],
  ['invitation accept', InvitationAcceptPage],
] as const;

describe('route exports', () => {
  it.each(routeExports)('exports a default component for the %s route', (_name, route) => {
    expect(typeof route).toBe('function');
  });
});
