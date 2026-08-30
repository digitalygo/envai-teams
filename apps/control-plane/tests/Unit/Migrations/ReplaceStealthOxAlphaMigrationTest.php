<?php

declare(strict_types=1);

use App\Models\User;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\DB;

const RETIRED_MODEL_ID = 'stealth/ox-alpha';

const REPLACEMENT_MODEL_ID = 'z-ai/glm-5.3-flash';

const UNRELATED_MODEL_ID = 'deepseek/deepseek-v4-pro-0813';

function replaceStealthOxAlphaMigrationFile(): string
{
    $files = glob(database_path('migrations/*_replace_stealth_ox_alpha_with_zai_glm.php'));

    expect($files)->toHaveCount(1);

    return 'database/migrations/'.basename($files[0]);
}

function clearReplaceStealthOxAlphaMigrationRecord(): void
{
    DB::table('migrations')
        ->where('migration', 'like', '%replace_stealth_ox_alpha_with_zai_glm')
        ->delete();
}

function runReplaceStealthOxAlphaMigration(): void
{
    clearReplaceStealthOxAlphaMigrationRecord();
    Artisan::call('migrate', ['--path' => replaceStealthOxAlphaMigrationFile()]);
}

/**
 * Simulates a database seeded before the rename: the catalog replacement does
 * not exist yet and the retired model is present.
 */
function seedRetiredModelState(): void
{
    DB::table('models')->where('id', REPLACEMENT_MODEL_ID)->delete();

    DB::table('models')->insert([
        'id' => RETIRED_MODEL_ID,
        'provider' => 'stealth',
        'display_name' => 'Ox Alpha',
        'released_at' => '2026-08-20 21:24:55',
        'deprecated_at' => null,
        'sunset_at' => null,
        'created_at' => '2026-08-23 00:00:00',
        'updated_at' => '2026-08-23 00:00:00',
    ]);
}

function seedAgentWithModel(string $id, int|string $userId, string $model): void
{
    DB::table('agent_definitions')->insert([
        'id' => $id,
        'user_id' => $userId,
        'name' => $id,
        'system_prompt' => 'Test agent.',
        'model' => $model,
        'created_at' => now(),
        'updated_at' => now(),
    ]);
}

function seedModelDefault(string $role, string $modelId): void
{
    DB::table('models_defaults')->insert([
        'role' => $role,
        'model_id' => $modelId,
        'created_at' => now(),
        'updated_at' => now(),
    ]);
}

// completions.model_orchestrator and the image-generation history columns
// (image_generation_requests.model, image_generation_attempts.model) are plain
// strings without foreign keys holding historical records: the migration
// intentionally never rewrites them, so no fixture or assertion covers them
// here. Old completions keep reporting the retired id they actually ran with.
describe('replace stealth/ox-alpha with z-ai/glm-5.3-flash migration', function (): void {
    it('renames the retired model and moves agent and default references onto the replacement', function (): void {
        $user = User::factory()->create();

        seedRetiredModelState();
        seedAgentWithModel('agt_rename_first', $user->getKey(), RETIRED_MODEL_ID);
        seedAgentWithModel('agt_rename_second', $user->getKey(), RETIRED_MODEL_ID);
        seedAgentWithModel('agt_rename_other', $user->getKey(), UNRELATED_MODEL_ID);
        seedModelDefault('test-rename-orchestrator', RETIRED_MODEL_ID);

        runReplaceStealthOxAlphaMigration();

        expect(DB::table('models')->where('id', RETIRED_MODEL_ID)->exists())->toBeFalse();

        $model = DB::table('models')->where('id', REPLACEMENT_MODEL_ID)->first();

        expect($model)->not->toBeNull();
        expect($model->provider)->toBe('z-ai');
        expect($model->display_name)->toBe('glm-5.3-flash');
        // Lifecycle metadata and creation time survive the rename; only
        // updated_at is bumped.
        expect($model->released_at)->toBe('2026-08-20 21:24:55');
        expect($model->created_at)->toBe('2026-08-23 00:00:00');
        expect($model->updated_at)->not->toBe('2026-08-23 00:00:00');

        $agentModels = DB::table('agent_definitions')
            ->whereIn('id', ['agt_rename_first', 'agt_rename_second', 'agt_rename_other'])
            ->pluck('model', 'id')
            ->all();

        expect($agentModels['agt_rename_first'])->toBe(REPLACEMENT_MODEL_ID);
        expect($agentModels['agt_rename_second'])->toBe(REPLACEMENT_MODEL_ID);
        expect($agentModels['agt_rename_other'])->toBe(UNRELATED_MODEL_ID);

        expect(DB::table('models_defaults')->where('role', 'test-rename-orchestrator')->value('model_id'))
            ->toBe(REPLACEMENT_MODEL_ID);
        expect(DB::table('models_defaults')->where('role', 'orchestrator')->value('model_id'))
            ->toBe(UNRELATED_MODEL_ID);
    });

    it('deletes the retired row and leaves a pre-existing replacement row untouched', function (): void {
        $user = User::factory()->create();

        seedRetiredModelState();
        DB::table('models')->insert([
            'id' => REPLACEMENT_MODEL_ID,
            'provider' => 'z-ai',
            'display_name' => 'glm-5.3-flash',
            'released_at' => '2026-08-01 10:00:00',
            'deprecated_at' => null,
            'sunset_at' => null,
            'created_at' => '2026-08-01 10:00:00',
            'updated_at' => '2026-08-01 10:00:00',
        ]);
        seedAgentWithModel('agt_both_agent', $user->getKey(), RETIRED_MODEL_ID);
        seedModelDefault('test-both-orchestrator', RETIRED_MODEL_ID);

        runReplaceStealthOxAlphaMigration();

        expect(DB::table('models')->where('id', RETIRED_MODEL_ID)->exists())->toBeFalse();

        $model = DB::table('models')->where('id', REPLACEMENT_MODEL_ID)->first();

        expect($model)->not->toBeNull();
        // The pre-existing row keeps its own metadata: provider, display_name,
        // released_at and timestamps are not overwritten by the rename.
        expect($model->provider)->toBe('z-ai');
        expect($model->display_name)->toBe('glm-5.3-flash');
        expect($model->released_at)->toBe('2026-08-01 10:00:00');
        expect($model->created_at)->toBe('2026-08-01 10:00:00');
        expect($model->updated_at)->toBe('2026-08-01 10:00:00');

        expect(DB::table('agent_definitions')->where('id', 'agt_both_agent')->value('model'))
            ->toBe(REPLACEMENT_MODEL_ID);
        expect(DB::table('models_defaults')->where('role', 'test-both-orchestrator')->value('model_id'))
            ->toBe(REPLACEMENT_MODEL_ID);
    });

    it('is idempotent: a second run changes nothing', function (): void {
        $user = User::factory()->create();

        seedRetiredModelState();
        seedAgentWithModel('agt_idempotent_agent', $user->getKey(), RETIRED_MODEL_ID);
        seedAgentWithModel('agt_idempotent_other', $user->getKey(), UNRELATED_MODEL_ID);
        seedModelDefault('test-idempotent-orchestrator', RETIRED_MODEL_ID);

        runReplaceStealthOxAlphaMigration();

        $modelAfterFirstRun = DB::table('models')->where('id', REPLACEMENT_MODEL_ID)->first();
        $agentsAfterFirstRun = DB::table('agent_definitions')
            ->whereIn('id', ['agt_idempotent_agent', 'agt_idempotent_other'])
            ->pluck('model', 'id')
            ->all();
        $defaultAfterFirstRun = DB::table('models_defaults')
            ->where('role', 'test-idempotent-orchestrator')
            ->value('model_id');

        runReplaceStealthOxAlphaMigration();

        expect(DB::table('models')->where('id', RETIRED_MODEL_ID)->exists())->toBeFalse();
        expect(DB::table('models')->where('id', REPLACEMENT_MODEL_ID)->first())
            ->toEqual($modelAfterFirstRun);
        expect(DB::table('agent_definitions')
            ->whereIn('id', ['agt_idempotent_agent', 'agt_idempotent_other'])
            ->pluck('model', 'id')
            ->all())->toEqual($agentsAfterFirstRun);
        expect(DB::table('models_defaults')->where('role', 'test-idempotent-orchestrator')->value('model_id'))
            ->toBe($defaultAfterFirstRun);
    });
});
