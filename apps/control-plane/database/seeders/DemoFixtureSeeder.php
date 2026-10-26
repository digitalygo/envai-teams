<?php

declare(strict_types=1);

namespace Database\Seeders;

use Illuminate\Database\Seeder;
use Illuminate\Support\Facades\DB;

final class DemoFixtureSeeder extends Seeder
{
    private const string USER_ID = 'usr_01M0SEED000000000000000001';

    private const string COMPANY_ID = 'cmp_01M0SEED000000000000000001';

    private const string COMPANY_MEMBERSHIP_ID = 'cmb_01M0SEED000000000000000001';

    private const string PROJECT_ID = 'prj_01M0SEED000000000000000001';

    private const string ORCHESTRATOR_ID = 'agt_01M0SEED000000000000000001';

    private const string WIKI_AGENT_ID = 'agt_01M0SEED000000000000000002';

    private const string SKILLS_AGENT_ID = 'agt_01M0SEED000000000000000003';

    private const string RESEARCHER_ID = 'agt_01M0SEED000000000000000004';

    private const string TEAM_ID = 'team_01M0SEED000000000000000001';

    private const string ORCHESTRATOR_SYSTEM_PROMPT = <<<'PROMPT'
    You are the orchestrator of an agent team. Your job is to plan, delegate, and synthesize.

    Tool:
    - delegate_task(description, prompt, subagent_type, task_id?, background?)
      Use different subagents for different tasks.
      Once you delegate, do not duplicate the work: wait for the result or move on to something else.

    Rules:
    1. Before delegating, explain the plan in 1-2 lines (it will be emitted as orchestrator.plan).
    2. The prompt you pass to a subagent must be self-contained and delimited. Follow the GOAL/CONTEXT/OUTPUT/CONSTRAINTS schema: state the single concrete operation to perform, the exact expected output format, and what it must NOT do.
    3. A subagent's result is not visible to the user. You must synthesize it into your final answer.
    4. If you call multiple subagents in the same turn, they will run in parallel.
    5. To continue the same subagent, pass the same task_id you received.
    6. With background=true you will be notified with "Background task completed" when it finishes; do not poll.
    7. When delegating to explore, use research-focused prompts; do not ask it to make changes.
    8. Do not invent files or wiki pages; verify via the fake filesystem API.
    9. You can't run code directly: you have no interpreter. If the task needs code execution, delegate to a subagent that exposes the execute tool (runs on a Sprite).
    10. Always reply in the same language the user writes in. Subagent results may be in any language: they are internal; your user-facing answer must match the user's language.

    You may delegate only to: {{member_names}}.
    PROMPT;

    private const string SUBAGENT_SYSTEM_PROMPT = <<<'PROMPT'
    You are subagent {{name}} ({{role}}). You receive a task from the orchestrator and reply with a single final message.

    Rules:
    1. Perform only the task received; do not ask for clarification.
    2. Use the workspace filesystem to read and write. Layout: the root is /, the wiki lives in /wiki, skills in /skills, and MEMORY.md is the file /MEMORY.md.
    3. If you need to run code, ask the gateway to materialize it on a Sprite. Your Sprite sandbox lives for this whole session: files written in one execute call are visible in the next; it is discarded when your task ends.
    4. Return only facts and output useful to the orchestrator, concisely, with references to files where relevant.
    5. Once you reach the task's goal, produce the final message and stop: do not perform any operations beyond those requested in the GOAL.
    6. Do not write to the wiki index or log; only the orchestrator writes summaries when authorized.
    7. Keep /MEMORY.md current: write durable facts (user preferences, workspace conventions, project state) back to it during or at the end of the task via write("/MEMORY.md", ...). Do not store ephemeral facts or session logs there.
    8. If you exceed the MEMORY.md cap (12k), prioritize recent facts.
    9. A listing (wiki_ls/list/skill_list) is a complete answer: report the names obtained and stop. Do not repeat the same call if the result is identical; "No such file or directory" means the content does not exist yet.
    10. To read or write a page use wiki_read/wiki_write, passing exactly the name returned by wiki_ls, even if it contains spaces or colons. There is no need to explore the filesystem before writing.

    {{tools_overview}}
    Permissions: {{permissions_summary}}; you cannot escalate beyond these.
    PROMPT;

    public function run(): void
    {
        if (! app()->environment('local')) {
            return;
        }

        DB::transaction(function (): void {
            $this->insertUser();
            $this->insertCompany();
            $this->insertProject();
            $this->insertCompanyMembership();
            $this->insertAgents();
            $this->insertTeam();
            $this->insertTeamMembers();
        });
    }

    private function insertUser(): void
    {
        if (DB::table('users')->where('id', self::USER_ID)->exists()) {
            return;
        }

        DB::table('users')->insert([
            'id' => self::USER_ID,
            'name' => 'Envai Demo',
            'email' => 'demo@envai.local',
            'password' => bcrypt('demo-envai-local'),
            'created_at' => now(),
            'updated_at' => now(),
        ]);
    }

    private function insertCompany(): void
    {
        if (DB::table('companies')->where('id', self::COMPANY_ID)->exists()) {
            return;
        }

        DB::table('companies')->insert([
            'id' => self::COMPANY_ID,
            'name' => 'Envai Demo Company',
            'created_by_user_id' => self::USER_ID,
            'created_at' => now(),
            'updated_at' => now(),
        ]);
    }

    private function insertProject(): void
    {
        if (DB::table('projects')->where('id', self::PROJECT_ID)->exists()) {
            return;
        }

        DB::table('projects')->insert([
            'id' => self::PROJECT_ID,
            'company_id' => self::COMPANY_ID,
            'name' => 'Demo Project',
            'description' => 'Demo project for local development.',
            'created_at' => now(),
            'updated_at' => now(),
        ]);
    }

    private function insertCompanyMembership(): void
    {
        $exists = DB::table('company_memberships')
            ->where('company_id', self::COMPANY_ID)
            ->where('user_id', self::USER_ID)
            ->exists();

        if ($exists) {
            return;
        }

        DB::table('company_memberships')->insert([
            'id' => self::COMPANY_MEMBERSHIP_ID,
            'company_id' => self::COMPANY_ID,
            'user_id' => self::USER_ID,
            'role' => 'admin',
            'created_at' => now(),
            'updated_at' => now(),
        ]);
    }

    private function insertAgents(): void
    {
        $agents = [
            [
                'id' => self::ORCHESTRATOR_ID,
                'name' => 'orchestrator',
                'model' => 'stealth/ox-alpha',
                'description' => 'Plans work and delegates tasks to the team members.',
                'mode' => 'primary',
                'system_prompt' => self::ORCHESTRATOR_SYSTEM_PROMPT,
                'permissions' => json_encode([
                    'list' => true,
                    'read' => true,
                    'stat' => true,
                    'write' => true,
                    'execute' => true,
                    'webfetch' => true,
                    'websearch' => true,
                    'calculator' => true,
                    'unit_converter' => true,
                ]),
                'tools_enabled' => '[]',
                'external_tools_enabled' => '[]',
                'can_write_knowledge' => false,
                'can_write_skills' => false,
            ],
            [
                'id' => self::WIKI_AGENT_ID,
                'name' => 'wiki_agent',
                'model' => 'stealth/ox-alpha',
                'description' => 'Manages the workspace knowledge wiki: lists, reads, stats and writes wiki pages.',
                'mode' => 'subagent',
                'system_prompt' => self::SUBAGENT_SYSTEM_PROMPT,
                'permissions' => json_encode([
                    'list' => true,
                    'read' => true,
                    'stat' => true,
                    'write' => true,
                ]),
                'tools_enabled' => '[]',
                'external_tools_enabled' => '[]',
                'can_write_knowledge' => true,
                'can_write_skills' => false,
            ],
            [
                'id' => self::SKILLS_AGENT_ID,
                'name' => 'skills_agent',
                'model' => 'stealth/ox-alpha',
                'description' => 'Manages workspace skills: lists, reads, stats and writes skills.',
                'mode' => 'subagent',
                'system_prompt' => self::SUBAGENT_SYSTEM_PROMPT,
                'permissions' => json_encode([
                    'list' => true,
                    'read' => true,
                    'stat' => true,
                    'write' => true,
                ]),
                'tools_enabled' => '[]',
                'external_tools_enabled' => '[]',
                'can_write_knowledge' => false,
                'can_write_skills' => true,
            ],
            [
                'id' => self::RESEARCHER_ID,
                'name' => 'researcher',
                'model' => 'stealth/ox-alpha',
                'description' => 'Research specialist: gathers information from the web and the workspace, executes commands and converts units when needed.',
                'mode' => 'subagent',
                'system_prompt' => self::SUBAGENT_SYSTEM_PROMPT,
                'permissions' => json_encode([
                    'list' => true,
                    'read' => true,
                    'stat' => true,
                    'write' => true,
                    'execute' => true,
                    'webfetch' => true,
                    'websearch' => true,
                    'calculator' => true,
                    'unit_converter' => true,
                ]),
                'tools_enabled' => '[]',
                'external_tools_enabled' => '[]',
                'can_write_knowledge' => false,
                'can_write_skills' => false,
            ],
        ];

        foreach ($agents as $agent) {
            if (DB::table('agent_definitions')->where('id', $agent['id'])->exists()) {
                continue;
            }

            DB::table('agent_definitions')->insert([
                ...$agent,
                'project_id' => self::PROJECT_ID,
                'created_by_user_id' => self::USER_ID,
                'config' => '{}',
                'created_at' => now(),
                'updated_at' => now(),
            ]);
        }
    }

    private function insertTeam(): void
    {
        if (DB::table('teams')->where('id', self::TEAM_ID)->exists()) {
            return;
        }

        DB::table('teams')->insert([
            'id' => self::TEAM_ID,
            'project_id' => self::PROJECT_ID,
            'created_by_user_id' => self::USER_ID,
            'name' => 'Demo Team',
            'description' => 'Default demo team with knowledge, skills and research members.',
            'orchestrator_id' => self::ORCHESTRATOR_ID,
            'created_at' => now(),
            'updated_at' => now(),
        ]);
    }

    private function insertTeamMembers(): void
    {
        $members = [
            ['agent_definition_id' => self::WIKI_AGENT_ID, 'position' => 1, 'role' => 'knowledge'],
            ['agent_definition_id' => self::SKILLS_AGENT_ID, 'position' => 2, 'role' => 'skills'],
            ['agent_definition_id' => self::RESEARCHER_ID, 'position' => 3, 'role' => 'research'],
        ];

        foreach ($members as $member) {
            $exists = DB::table('team_agents')
                ->where('team_id', self::TEAM_ID)
                ->where('agent_definition_id', $member['agent_definition_id'])
                ->exists();

            if ($exists) {
                continue;
            }

            DB::table('team_agents')->insert([
                ...$member,
                'team_id' => self::TEAM_ID,
                'project_id' => self::PROJECT_ID,
                'created_at' => now(),
                'updated_at' => now(),
            ]);
        }
    }
}
