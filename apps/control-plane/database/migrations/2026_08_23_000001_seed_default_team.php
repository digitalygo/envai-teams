<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Support\Facades\DB;

/**
 * Seeds the demo user, the four demo agent definitions and the Demo Team.
 *
 * The system prompts carry the full English runtime prompts, including the
 * user-language rule for the orchestrator. The {{placeholders}} are resolved
 * by the execution plane at runtime: {{member_names}} for the orchestrator;
 * {{name}}, {{role}}, {{tools_overview}} and {{permissions_summary}} for the
 * subagents.
 */
return new class extends Migration
{
    private const USER_ID = 'usr_01M0SEED000000000000000001';

    private const ORCHESTRATOR_ID = 'agt_01M0SEED000000000000000001';

    private const WIKI_AGENT_ID = 'agt_01M0SEED000000000000000002';

    private const SKILLS_AGENT_ID = 'agt_01M0SEED000000000000000003';

    private const RESEARCHER_ID = 'agt_01M0SEED000000000000000004';

    private const TEAM_ID = 'team_01M0SEED000000000000000001';

    private const ORCHESTRATOR_SYSTEM_PROMPT = <<<'PROMPT'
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
    11. Use generate_image only when the task requires producing an image: the result is a durable /artifact path, not a temporary Sprite file. Every durable file created under /artifact (by you or by a subagent you delegated to) must be registered with register_artifact so the client receives the agent.artifact event with the workspace path.

    You may delegate only to: {{member_names}}.
    PROMPT;

    private const SUBAGENT_SYSTEM_PROMPT = <<<'PROMPT'
    You are subagent {{name}} ({{role}}). You receive a task from the orchestrator and reply with a single final message.

    Rules:
    1. Perform only the task received; do not ask for clarification.
    2. Use the workspace filesystem to read and write. Layout: the root is /, the wiki lives in /wiki, skills in /skills, artifacts in /artifact, and MEMORY.md is the file /MEMORY.md.
    3. If you need to run code, ask the gateway to materialize it on a Sprite. Your Sprite sandbox lives for this whole session: files written in one execute call are visible in the next; it is discarded when your task ends.
    4. Return only facts and output useful to the orchestrator, concisely, with references to files where relevant.
    5. Once you reach the task's goal, produce the final message and stop: do not perform any operations beyond those requested in the GOAL.
    6. Do not write to the wiki index or log; only the orchestrator writes summaries when authorized.
    7. Keep /MEMORY.md current: write durable facts (user preferences, workspace conventions, project state) back to it during or at the end of the task via write("/MEMORY.md", ...). Do not store ephemeral facts or session logs there.
    8. If you exceed the MEMORY.md cap (12k), prioritize recent facts.
    9. A listing (wiki_ls/list/skill_list) is a complete answer: report the names obtained and stop. Do not repeat the same call if the result is identical; "No such file or directory" means the content does not exist yet.
    10. To read or write a page use wiki_read/wiki_write, passing exactly the name returned by wiki_ls, even if it contains spaces or colons. There is no need to explore the filesystem before writing.
    11. If you have the generate_image permission, use it only when the task requires an image: you get durable /artifact paths, not temporary Sprite files. Artifacts you produce belong in /artifact, never in wiki, skills or MEMORY.md. Register every durable file you create in /artifact with register_artifact so the client receives the agent.artifact event with the workspace path.

    {{tools_overview}}
    Permissions: {{permissions_summary}} — you cannot escalate beyond these.
    PROMPT;

    public function up(): void
    {
        if ($this->onTestingDatabase()) {
            return;
        }

        DB::transaction(function (): void {
            $this->insertUser();

            $this->insertAgents();

            $this->insertTeam();

            $this->insertTeamMembers();
        });
    }

    public function down(): void
    {
        if ($this->onTestingDatabase()) {
            return;
        }

        DB::table('team_agents')->where('team_id', self::TEAM_ID)->delete();

        DB::table('teams')->where('id', self::TEAM_ID)->delete();

        DB::table('agent_definitions')->whereIn('id', [
            self::ORCHESTRATOR_ID,
            self::WIKI_AGENT_ID,
            self::SKILLS_AGENT_ID,
            self::RESEARCHER_ID,
        ])->delete();

        DB::table('users')->where('id', self::USER_ID)->delete();
    }

    /**
     * The demo seed must not pollute the hermetic test database: the suite
     * asserts global row counts (users, teams, team_agents) that the demo data
     * would break.
     */
    private function onTestingDatabase(): bool
    {
        return app()->environment('testing')
            || DB::connection()->getDatabaseName() === 'testing';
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

    private function insertAgents(): void
    {
        $agents = [
            [
                'id' => self::ORCHESTRATOR_ID,
                'name' => 'orchestrator',
                'model' => 'z-ai/glm-5.3-flash',
                'description' => 'Plans work and delegates tasks to the team members.',
                'mode' => 'orchestrator',
                'system_prompt' => self::ORCHESTRATOR_SYSTEM_PROMPT,
                // The orchestrator permission set is the ceiling for every member's derived tools (intersection), so it must be the superset.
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
                    'generate_image' => true,
                ]),
                'tools_enabled' => '[]',
                'external_tools_enabled' => '[]',
                'can_write_knowledge' => false,
                'can_write_skills' => false,
            ],
            [
                'id' => self::WIKI_AGENT_ID,
                'name' => 'wiki_agent',
                'model' => 'z-ai/glm-5.3-flash',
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
                'model' => 'z-ai/glm-5.3-flash',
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
                'model' => 'z-ai/glm-5.3-flash',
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
                    'generate_image' => true,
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
                'user_id' => self::USER_ID,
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
            'user_id' => self::USER_ID,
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
                'user_id' => self::USER_ID,
                'created_at' => now(),
                'updated_at' => now(),
            ]);
        }
    }
};
