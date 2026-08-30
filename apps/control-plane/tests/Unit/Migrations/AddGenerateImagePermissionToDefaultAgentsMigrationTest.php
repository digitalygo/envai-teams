<?php

declare(strict_types=1);

use App\Models\User;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\DB;

function generateImagePermissionMigrationFile(): string
{
    $files = glob(database_path('migrations/*_add_generate_image_permission_to_default_agents.php'));

    expect($files)->toHaveCount(1);

    return 'database/migrations/'.basename($files[0]);
}

function clearGenerateImagePermissionMigrationRecord(): void
{
    DB::table('migrations')
        ->where('migration', 'like', '%add_generate_image_permission_to_default_agents')
        ->delete();
}

function runGenerateImagePermissionMigration(): void
{
    clearGenerateImagePermissionMigrationRecord();
    Artisan::call('migrate', ['--path' => generateImagePermissionMigrationFile()]);
}

describe('add generate_image permission to default agents migration', function (): void {
    it('grants generate_image only to the orchestrator and researcher', function (): void {
        $user = User::factory()->create();
        $agents = [
            'orchestrator' => [
                'id' => 'agt_01M0SEED000000000000000001',
                'permissions' => ['execute' => true],
            ],
            'wiki_agent' => [
                'id' => 'agt_01M0SEED000000000000000002',
                'permissions' => ['write' => true],
            ],
            'skills_agent' => [
                'id' => 'agt_01M0SEED000000000000000003',
                'permissions' => ['write' => true],
            ],
            'researcher' => [
                'id' => 'agt_01M0SEED000000000000000004',
                'permissions' => ['websearch' => true],
            ],
        ];

        foreach ($agents as $name => $agent) {
            DB::table('agent_definitions')->insert([
                'id' => $agent['id'],
                'user_id' => $user->getKey(),
                'name' => $name,
                'system_prompt' => 'Test agent.',
                'permissions' => json_encode($agent['permissions'], JSON_THROW_ON_ERROR),
                'created_at' => now(),
                'updated_at' => now(),
            ]);
        }

        runGenerateImagePermissionMigration();
        runGenerateImagePermissionMigration();

        $permissions = DB::table('agent_definitions')
            ->whereIn('id', array_column($agents, 'id'))
            ->get(['id', 'permissions'])
            ->mapWithKeys(fn (object $agent): array => [
                $agent->id => json_decode((string) $agent->permissions, true, 512, JSON_THROW_ON_ERROR),
            ])
            ->all();

        expect($permissions[$agents['orchestrator']['id']]['generate_image'])->toBeTrue();
        expect($permissions[$agents['researcher']['id']]['generate_image'])->toBeTrue();
        expect($permissions[$agents['wiki_agent']['id']])->not->toHaveKey('generate_image');
        expect($permissions[$agents['skills_agent']['id']])->not->toHaveKey('generate_image');
        expect($permissions[$agents['orchestrator']['id']]['execute'])->toBeTrue();
        expect($permissions[$agents['researcher']['id']]['websearch'])->toBeTrue();
    });
});
