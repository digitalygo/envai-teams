<?php

declare(strict_types=1);

use App\Models\User;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\DB;

function refreshSeedAgentPromptsArtifactRulesMigrationFile(): string
{
    $files = glob(database_path('migrations/*_refresh_seed_agent_prompts_artifact_rules.php'));

    expect($files)->toHaveCount(1);

    return 'database/migrations/'.basename($files[0]);
}

function clearRefreshSeedAgentPromptsArtifactRulesMigrationRecord(): void
{
    DB::table('migrations')
        ->where('migration', 'like', '%refresh_seed_agent_prompts_artifact_rules')
        ->delete();
}

function runRefreshSeedAgentPromptsArtifactRulesMigration(): void
{
    clearRefreshSeedAgentPromptsArtifactRulesMigrationRecord();
    Artisan::call('migrate', ['--path' => refreshSeedAgentPromptsArtifactRulesMigrationFile()]);
}

function refreshSeedAgentPromptsArtifactRulesMigrationConstant(string $name): string
{
    $migration = require database_path('migrations/'.basename(refreshSeedAgentPromptsArtifactRulesMigrationFile()));
    $value = (new ReflectionClass($migration))->getConstant($name);

    if (! is_string($value)) {
        throw new RuntimeException(sprintf('Migration constant %s is not a string.', $name));
    }

    return $value;
}

function seedRefreshSeedAgentPromptsArtifactRulesAgent(string $id, string $name, string $prompt, string $userId): void
{
    DB::table('agent_definitions')->insert([
        'id' => $id,
        'user_id' => $userId,
        'name' => $name,
        'system_prompt' => $prompt,
        'created_at' => now(),
        'updated_at' => now(),
    ]);
}

function refreshSeedAgentPromptsArtifactRulesSnapshot(array $ids): array
{
    return DB::table('agent_definitions')
        ->whereIn('id', $ids)
        ->orderBy('id')
        ->get(['id', 'system_prompt', 'updated_at'])
        ->mapWithKeys(fn (object $agent): array => [
            (string) $agent->id => [
                'system_prompt' => (string) $agent->system_prompt,
                'updated_at' => (string) $agent->updated_at,
            ],
        ])
        ->all();
}

describe('refresh seed agent prompts artifact rules migration', function (): void {
    it('refreshes matching seed prompts and leaves a user-modified prompt untouched', function (): void {
        $user = User::factory()->create();
        $orchestratorId = 'agt_01M0SEED000000000000000001';
        $wikiAgentId = 'agt_01M0SEED000000000000000002';
        $skillsAgentId = 'agt_01M0SEED000000000000000003';
        $researcherId = 'agt_01M0SEED000000000000000004';
        $oldOrchestrator = refreshSeedAgentPromptsArtifactRulesMigrationConstant('OLD_ORCHESTRATOR_SYSTEM_PROMPT');
        $oldSubagent = refreshSeedAgentPromptsArtifactRulesMigrationConstant('OLD_SUBAGENT_SYSTEM_PROMPT');
        $newOrchestrator = refreshSeedAgentPromptsArtifactRulesMigrationConstant('NEW_ORCHESTRATOR_SYSTEM_PROMPT');
        $newSubagent = refreshSeedAgentPromptsArtifactRulesMigrationConstant('NEW_SUBAGENT_SYSTEM_PROMPT');

        seedRefreshSeedAgentPromptsArtifactRulesAgent($orchestratorId, 'orchestrator', $oldOrchestrator, $user->getKey());
        seedRefreshSeedAgentPromptsArtifactRulesAgent($wikiAgentId, 'wiki_agent', $oldSubagent, $user->getKey());
        seedRefreshSeedAgentPromptsArtifactRulesAgent($skillsAgentId, 'skills_agent', $oldSubagent, $user->getKey());
        seedRefreshSeedAgentPromptsArtifactRulesAgent($researcherId, 'researcher', 'User-modified prompt.', $user->getKey());

        runRefreshSeedAgentPromptsArtifactRulesMigration();

        $prompts = DB::table('agent_definitions')
            ->whereIn('id', [$orchestratorId, $wikiAgentId, $skillsAgentId, $researcherId])
            ->pluck('system_prompt', 'id')
            ->all();

        expect($prompts[$orchestratorId])->toBe($newOrchestrator);
        expect($prompts[$wikiAgentId])->toBe($newSubagent);
        expect($prompts[$skillsAgentId])->toBe($newSubagent);
        expect($prompts[$researcherId])->toBe('User-modified prompt.');
    });

    it('is idempotent and refreshes all four seed agents', function (): void {
        $user = User::factory()->create();
        $ids = [
            'agt_01M0SEED000000000000000001',
            'agt_01M0SEED000000000000000002',
            'agt_01M0SEED000000000000000003',
            'agt_01M0SEED000000000000000004',
        ];
        $oldOrchestrator = refreshSeedAgentPromptsArtifactRulesMigrationConstant('OLD_ORCHESTRATOR_SYSTEM_PROMPT');
        $oldSubagent = refreshSeedAgentPromptsArtifactRulesMigrationConstant('OLD_SUBAGENT_SYSTEM_PROMPT');
        $newOrchestrator = refreshSeedAgentPromptsArtifactRulesMigrationConstant('NEW_ORCHESTRATOR_SYSTEM_PROMPT');
        $newSubagent = refreshSeedAgentPromptsArtifactRulesMigrationConstant('NEW_SUBAGENT_SYSTEM_PROMPT');

        seedRefreshSeedAgentPromptsArtifactRulesAgent($ids[0], 'orchestrator', $oldOrchestrator, $user->getKey());
        seedRefreshSeedAgentPromptsArtifactRulesAgent($ids[1], 'wiki_agent', $oldSubagent, $user->getKey());
        seedRefreshSeedAgentPromptsArtifactRulesAgent($ids[2], 'skills_agent', $oldSubagent, $user->getKey());
        seedRefreshSeedAgentPromptsArtifactRulesAgent($ids[3], 'researcher', $oldSubagent, $user->getKey());

        runRefreshSeedAgentPromptsArtifactRulesMigration();

        $afterFirstRun = refreshSeedAgentPromptsArtifactRulesSnapshot($ids);

        expect($afterFirstRun[$ids[0]]['system_prompt'])->toBe($newOrchestrator);
        expect($afterFirstRun[$ids[1]]['system_prompt'])->toBe($newSubagent);
        expect($afterFirstRun[$ids[2]]['system_prompt'])->toBe($newSubagent);
        expect($afterFirstRun[$ids[3]]['system_prompt'])->toBe($newSubagent);

        runRefreshSeedAgentPromptsArtifactRulesMigration();

        expect(refreshSeedAgentPromptsArtifactRulesSnapshot($ids))->toEqual($afterFirstRun);
    });
});
