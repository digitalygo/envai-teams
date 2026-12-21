import activity from '../../messages/it/activity.json';
import agents from '../../messages/it/agents.json';
import apikeys from '../../messages/it/apikeys.json';
import billing from '../../messages/it/billing.json';
import common from '../../messages/it/common.json';
import dashboard from '../../messages/it/dashboard.json';
import events from '../../messages/it/events.json';
import filesystem from '../../messages/it/filesystem.json';
import images from '../../messages/it/images.json';
import login from '../../messages/it/login.json';
import markdownEditor from '../../messages/it/markdown-editor.json';
import models from '../../messages/it/models.json';
import overview from '../../messages/it/overview.json';
import projectMembers from '../../messages/it/project-members.json';
import registration from '../../messages/it/registration.json';
import shell from '../../messages/it/shell.json';
import settings from '../../messages/it/settings.json';
import skills from '../../messages/it/skills.json';
import teams from '../../messages/it/teams.json';
import testChat from '../../messages/it/test-chat.json';
import tenancy from '../../messages/it/tenancy.json';
import verifyEmail from '../../messages/it/verify-email.json';
import workspaces from '../../messages/it/workspaces.json';

export const locale = 'it';

export const messages = {
  activity,
  common,
  login,
  dashboard,
  events,
  shell,
  settings,
  tenancy,
  overview,
  projectMembers,
  registration,
  agents,
  models,
  skills,
  teams,
  testChat,
  workspaces,
  filesystem,
  images,
  apikeys,
  billing,
  markdownEditor,
  verifyEmail,
};

export type Messages = typeof messages;
