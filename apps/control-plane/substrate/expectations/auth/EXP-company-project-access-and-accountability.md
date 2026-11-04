---
type: feature
priority: critical
area: auth
---

# Company and project access and accountability

## Purpose & value

Organizations need multiple people and automated integrations to work together on shared resources without tying ownership, credentials, or billing to a single person's account. Moving ownership to company projects lets teams collaborate on shared workspaces, agents, chats, tools, and media while giving company administrators control over who can access each project and keeping every billable action attributable to the project credential that ran it.

## Expected outcomes

### Primary outcome

Every operational resource belongs to a project inside a company rather than to an individual person. People can belong to multiple companies with distinct roles, collaborate on all resources inside the projects available to them, and manage project access keys whose validity and consumption tracking remain independent of individual team members joining or leaving.

### Key behaviors

- A person can belong to multiple companies at the same time and hold either the `user` role or the `admin` role independently in each company. A separate global `super admin` role grants administrative and operational access across all companies, projects, and platform identities. Once the first global super admin has been provisioned, the platform must always retain at least one super admin: a super admin can step down or demote another super admin when at least one other super admin remains, and any attempt to demote the last remaining super admin (including self-demotion or simultaneous demotion requests) is rejected and recorded in the platform audit trail.
- Company admins see and manage all projects within their company, manage company memberships and roles, invite people to the company, and assign company members to specific projects. Every company must retain at least one admin, so the last admin of a company cannot be removed or demoted.
- Company members with the `user` role can access only the projects assigned to them within that company. Inside an assigned project, they share full create, read, update, and delete access to all project resources with other authorized members.
- Any authenticated person can create a new company and immediately becomes an admin of that company.
- Public self-service registration creates both the person's profile and their initial company with admin membership, without creating unsolicited default projects, agents, teams, or access keys; registration leaves the person signed out and directs them to check their email and then sign in explicitly.
- Accepting an invitation into an existing company grants membership in that company without creating an extra personal or default company, whether the recipient already has an account or registers through the invitation.
- Account access includes email verification and password recovery so people can confirm their address from the verification link without needing an authenticated session and regain access to their profile.
- Every project belongs to one company, requires a name, and accepts an optional description.
- Workspaces, agent definitions, teams, shared project skills, chats, project access keys, client tools, and media uploads and generations belong to a single project. Workspace knowledge (workspace wiki, workspace skills, and workspace memory) and chat attachments belong to the same project as their parent workspace or chat. Shared project skills provide reusable instructions across every workspace and team in the project while remaining read-only to running agents: authorized people (through the web console or API) and project access keys (through the API) can create, update, and remove them, changes apply on subsequent turns without disturbing active runs, and built-in platform skills and shared project skills take precedence over same-named workspace skills without deleting the underlying workspace files.
- A team can include only agents from its own project, and a chat must use a workspace and a team from the same project, with the team required and fixed when the chat is created.
- Projects are strictly isolated from one another. An access key or request scoped to one project can never view, reuse, or link resources, conversation history, tools, media items, or consumption records from another project, even when both projects belong to the same company or were created by the same person. People authorized on multiple projects, such as company admins, global super admins, or members assigned to each project, can explicitly access each authorized project separately without crossing project boundaries in a single request or credential.
- Access keys belong to a project rather than to a person. A key stays valid and project resources remain intact when the person who created them leaves the project, loses company membership, or has their account removed, until an authorized person explicitly revokes the key or archives the project or company.
- Creating, listing, and revoking project access keys requires an authenticated human identity with access to the project. An access key cannot create, list, or revoke access keys or inspect companies, people, or memberships.
- All paid work and execution logs record the project and the specific project access key that initiated the work, without attributing automated key usage to the key's human creator. Authorized project members and project keys can view consumption and logs for their project, while company admins and super admins can also view aggregated company consumption.
- Deleting a company, project, workspace, or chat immediately cuts off access and removes all underlying content, including messages, conversation context, prompts, and stored files, while retaining only allowed content-free metadata and accounting aggregates under the existing media expiry and trace retention windows so historical usage and billing totals remain intact. Deleting a project or company also removes its shared project skills, whereas deleting a single workspace removes only that workspace's files and conversations and leaves shared project skills intact for the rest of the project.

### User segments

- Organization administrators set up companies, invite colleagues, assign members to projects, protect administrative continuity, and review project and company consumption without sharing personal accounts.
- Project collaborators work together on the same agents, teams, workspaces, chats, tools, and media inside their assigned projects, and manage shared project access keys without losing continuity when team membership changes.
- API integrators run automated workloads with project-scoped access keys that stay restricted to one project and produce per-key consumption and execution records.
- Platform super administrators oversee all companies, projects, and global user roles across the platform.

## Success criteria

- [ ] A person can belong to multiple companies with independent `user` or `admin` roles in each, and a global `super admin` can access and manage all companies and projects.
- [ ] A company `user` can see and work only inside projects assigned to them, where they have full create, read, update, and delete access to shared project resources, and receives no visibility into unassigned projects in the same company.
- [ ] Company admins can manage company invitations, member roles, projects, and project assignments within their company, while attempts to remove or demote the last admin of a company are rejected.
- [ ] Once a global `super admin` exists, the platform always retains at least one `super admin`: self-demotion is permitted when another `super admin` remains, while any attempt to demote the last remaining `super admin`, including self-demotion or concurrent requests, is rejected and audited.
- [ ] Any authenticated person can create a new company and automatically becomes its admin.
- [ ] Public registration creates a user profile and an initial company with admin membership, whereas registration or acceptance from a company invitation joins the inviting company without creating an extra company.
- [ ] People can verify their email address and recover their password through dedicated account flows.
- [ ] Project access keys can be created, listed, and revoked only by authenticated people authorized on the project, never by another access key, and remain valid if their creator is removed from the project or company.
- [ ] Every billable operation and execution log is bound to the project and the specific access key that triggered it; when a collaborator is removed or project resources are deleted, allowed content-free metadata and accounting aggregates remain intact without creating permanent per-generation media logs, while deleted content is removed and existing media expiry and trace retention windows continue to apply.
- [ ] Authorized project members and project access keys can view consumption and execution logs for their project, and company admins and super admins can view aggregated consumption across a company.
- [ ] Workspaces, agents, teams, shared project skills, chats, access keys, client tools, and media uploads and generations are isolated per project: a project credential or project-scoped request cannot access or link another project's resources even within the same company or by the same creator, while people authorized on multiple projects (company admins, global super admins, and users assigned to both) can explicitly access each authorized project.
- [ ] Shared project skills are available across all workspaces and teams in their project, remain read-only to runtime agents even when workspace skill writing is enabled, can be managed by authorized project members and project access keys with updates taking effect on the next turn, and are removed when the project or company is deleted while surviving single-workspace deletion.
- [ ] Deleting a company, project, workspace, or chat revokes access and removes its content while keeping only allowed content-free metadata and accounting aggregates, subject to existing media expiry and trace retention policies.

## Out of scope

- Company credit, top-ups, and spend limits are expected by the [company credit and spend limits expectation](../billing/EXP-company-credit-and-spend-limits.md) and are not part of this expectation.

- Any new user interface or administrative dashboard in this delivery. A separate, later console does not change this expectation. It started as sign in, a basic account dashboard, and sign out. The user has explicitly extended it to project management of agents, prompts and configuration, per-agent tool assignments, team composition, shared project skills, workspaces, files, workspace skills, and memory, and a read-only project overview, for people who already have access. A separately requested extension also covers project creation for company admins or global super admins using existing rights, without automatically creating agents, teams, workspaces, or keys. Another separately requested extension covers project access key listing, creation with the token shown once, and confirmed revocation by people already authorized on that project, including assigned company users. A further extension lets the internal team test chat obtain its own one-hour project access key after the person explicitly opens a chat, without showing or asking for the key; opening a chat never sends a message, and only an explicit send starts paid work. Another separately requested and approved extension (implemented and locally verified, without claiming real email delivery or production deployment) adds a login password visibility toggle, public self-service registration (`/console/register/`, redirecting to `/console/login/?registered=1` with a check-mail notice instead of automatic sign-in), email confirmation at `/console/verify-email/` (explicitly authorized to supersede the earlier exclusion of a standalone verification page, showing the verification result and redirecting to sign in after confirmation), company invitation acceptance and registration (`/console/invitations/accept/#token`, scrubbing the fragment token from the URL into memory and creating no extra company), a footer user menu linking to Account and company settings, company invitation listing, creation, resend, and revocation in `/console/settings/company/` for existing company admins and global super admins, and a separate primary `Fatturazione` link to `/console/settings/company/billing/` (`/console/billing/` bookmark preserved). It grants no new access rights, except the financial operations defined in the company credit expectation, and does not cover company CRUD or member-role editing screens, password reset or single sign-on screens, automatic paid runs, or company transfer. Any visual reference to other products is inspiration only, with no copied assets.
- Moving projects between companies or transferring resources between projects.
- Retaining message, prompt, or file content after a company, project, workspace, or chat is deleted, or extending media retention windows.
- Automatic migration or reassignment of pre-existing personal data into companies or projects.
