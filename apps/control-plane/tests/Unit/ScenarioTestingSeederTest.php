<?php

declare(strict_types=1);

use App\Auth\ApiKeyGuard;
use App\Models\AgentDefinition;
use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\LlmModel;
use App\Models\ProjectTool;
use App\Models\SigningKey;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use App\Services\Auth\SigningKeyEnvelope;
use App\Services\Auth\SigningKeyService;
use Database\Seeders\ScenarioTestingSeeder;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\File;

beforeEach(function (): void {
    $this->scenarioDirectory = sys_get_temp_dir().'/envai-seeder-'.bin2hex(random_bytes(8));
    mkdir($this->scenarioDirectory, 0700);
    $this->manifestPath = $this->scenarioDirectory.'/fixtures.json';
    $this->controllerTokenPath = $this->scenarioDirectory.'/controller-token';
    file_put_contents($this->controllerTokenPath, bin2hex(random_bytes(32)));
    chmod($this->controllerTokenPath, 0600);
    config([
        'scenario-testing.enabled' => true,
        'scenario-testing.manifest_path' => $this->manifestPath,
        'scenario-testing.controller_token_path' => $this->controllerTokenPath,
        'services.execution_kek' => base64_encode(random_bytes(32)),
    ]);
});

afterEach(function (): void {
    File::deleteDirectory($this->scenarioDirectory);
});

function seedScenarioFixtures(): array
{
    app()->detectEnvironment(fn (): string => 'local');
    app(ScenarioTestingSeeder::class)->run();

    return json_decode(file_get_contents((string) config('scenario-testing.manifest_path')), true, 32, JSON_THROW_ON_ERROR);
}

it('does not provision credentials outside local', function (string $environment): void {
    app()->detectEnvironment(fn (): string => $environment);
    config(['scenario-testing.enabled' => false]);
    $before = DB::table('models')->count();

    app(ScenarioTestingSeeder::class)->run();

    expect(User::query()->where('email', ScenarioTestingSeeder::EMAIL)->exists())->toBeFalse()
        ->and(ApiKey::query()->count())->toBe(0)
        ->and(SigningKey::query()->count())->toBe(0)
        ->and(DB::table('models')->count())->toBe($before)
        ->and(is_file($this->manifestPath))->toBeFalse();
})->with(['production', 'testing', 'staging']);

it('requires explicit scenario setup before provisioning', function (): void {
    config(['scenario-testing.enabled' => false]);

    expect(fn () => seedScenarioFixtures())->toThrow(RuntimeException::class, 'SCENARIO_TESTING_ENABLED')
        ->and(User::query()->count())->toBe(0);
});

it('requires an execution key before provisioning', function (): void {
    config(['services.execution_kek' => '']);

    expect(fn () => seedScenarioFixtures())->toThrow(RuntimeException::class, 'execution signing key')
        ->and(User::query()->count())->toBe(0);
});

it('creates private synthetic fixtures with real API credentials and signing envelopes', function (): void {
    $defaults = DB::table('models_defaults')->get()->toJson();
    $manifest = seedScenarioFixtures();
    $user = User::query()->findOrFail($manifest['user_id']);
    $parent = AgentDefinition::query()->findOrFail($manifest['parent_agent_id']);
    $child = AgentDefinition::query()->findOrFail($manifest['child_agent_id']);
    $team = Team::query()->findOrFail($manifest['team_id']);
    $chat = Chat::query()->findOrFail($manifest['chat_id']);
    $model = LlmModel::query()->findOrFail(ScenarioTestingSeeder::MODEL);
    $tool = ProjectTool::query()->where('project_id', $manifest['project_id'])->sole();
    $signingKey = SigningKey::query()->sole();
    $envelope = SigningKeyEnvelope::fromConfig();
    $apiKey = ApiKey::query()->findOrFail($manifest['api_key_id']);

    expect($manifest['version'])->toBe(1)
        ->and($manifest['controller_token'])->toBe(file_get_contents($this->controllerTokenPath))
        ->and($manifest['api_key'])->toStartWith('envai_sk_')
        ->and($manifest['model'])->toBe('scenario/scripted')
        ->and(fileperms($this->manifestPath) & 0777)->toBe(0600)
        ->and($user->email)->toBe('scenario-client@example.invalid')
        ->and(app(ApiKeyGuard::class)->verify($manifest['api_key'])?->projectId())->toBe($manifest['project_id'])
        ->and($apiKey->scopes)->toBe(['completions:write'])
        ->and($apiKey->kid)->toBe($signingKey->id)
        ->and($envelope->unwrap($signingKey->id, $signingKey->execution_private_key_envelope))->toBe(app('encrypter')->decryptString($signingKey->private_key))
        ->and($parent->name)->toBe('coordinator')
        ->and($parent->mode)->toBe('primary')
        ->and($parent->external_tools_enabled)->toBe([])
        ->and($child->name)->toBe('researcher')
        ->and($child->mode)->toBe('subagent')
        ->and($child->external_tools_enabled)->toBe([['name' => 'lookup_order']])
        ->and($child->permissions)->toBe([])
        ->and($child->tools_enabled)->toBe([])
        ->and($child->can_write_knowledge)->toBeFalse()
        ->and($child->can_write_skills)->toBeFalse()
        ->and($team->project_id)->toBe($manifest['project_id'])
        ->and($team->orchestrator_id)->toBe($parent->id)
        ->and($team->members->pluck('id')->all())->toBe([$child->id])
        ->and($chat->project_id)->toBe($manifest['project_id'])
        ->and($chat->created_by_user_id)->toBe($user->id)
        ->and($chat->workspace_id)->toBe($manifest['workspace_id'])
        ->and($chat->team_id)->toBe($team->id)
        ->and($chat->title)->not->toBeEmpty()
        ->and($model->isAvailable())->toBeTrue()
        ->and($model->supported_parameters)->toContain('tools')
        ->and($model->context_length)->toBe(128000)
        ->and($tool->kind)->toBe('client')
        ->and($tool->name)->toBe('lookup_order')
        ->and($tool->parameters['required'])->toBe(['order_id'])
        ->and(DB::table('models_defaults')->get()->toJson())->toBe($defaults);

    $this->getJson('/.well-known/jwks.json')->assertOk()->assertJsonPath('keys.0.kid', $signingKey->id);
    $this->withToken($manifest['api_key'])
        ->postJson('/api/v1/workspaces/'.$manifest['workspace_id'].'/chats', ['team_id' => $team->id])
        ->assertCreated();
});

it('is idempotent and preserves existing chat history and unrelated records', function (): void {
    $unrelated = User::factory()->create();
    $manifest = seedScenarioFixtures();
    Chat::query()->whereKey($manifest['chat_id'])->update(['title' => 'Keep this title']);
    DB::table('chat_contexts')->insert([
        'chat_id' => $manifest['chat_id'],
        'project_id' => $manifest['project_id'],
        'workspace_id' => $manifest['workspace_id'],
        'context' => '[{"role":"user","content":"keep"}]',
        'updated_at' => now(),
    ]);
    $again = seedScenarioFixtures();

    expect($again)->toBe($manifest)
        ->and(User::query()->count())->toBe(2)
        ->and(User::query()->find($unrelated->id)?->email)->toBe($unrelated->email)
        ->and(Workspace::query()->count())->toBe(1)
        ->and(Team::query()->count())->toBe(1)
        ->and(AgentDefinition::query()->count())->toBe(2)
        ->and(Chat::query()->count())->toBe(1)
        ->and(Chat::query()->sole()->title)->toBe('Keep this title')
        ->and(DB::table('chat_contexts')->count())->toBe(1)
        ->and(ProjectTool::query()->count())->toBe(1)
        ->and(ApiKey::query()->count())->toBe(1)
        ->and(SigningKey::query()->count())->toBe(1);
});

it('rejects a missing private manifest directory', function (): void {
    config(['scenario-testing.manifest_path' => $this->scenarioDirectory.'/missing/fixtures.json']);

    expect(fn () => seedScenarioFixtures())->toThrow(RuntimeException::class, 'directory');
});

it('rejects a group readable manifest directory', function (): void {
    chmod($this->scenarioDirectory, 0750);

    expect(fn () => seedScenarioFixtures())->toThrow(RuntimeException::class, '0700');
});

it('rejects missing or public controller token files', function (bool $missing): void {
    if ($missing) {
        unlink($this->controllerTokenPath);
    } else {
        chmod($this->controllerTokenPath, 0644);
    }

    expect(fn () => seedScenarioFixtures())->toThrow(RuntimeException::class, '0600');
})->with([true, false]);

it('rejects a symbolic link for a controller token', function (): void {
    rename($this->controllerTokenPath, $this->controllerTokenPath.'.real');
    symlink($this->controllerTokenPath.'.real', $this->controllerTokenPath);

    expect(fn () => seedScenarioFixtures())->toThrow(RuntimeException::class, '0600');
});

it('rejects a short controller token', function (): void {
    file_put_contents($this->controllerTokenPath, 'short');

    expect(fn () => seedScenarioFixtures())->toThrow(RuntimeException::class, '32 characters');
});

it('rejects an unsupported manifest', function (): void {
    file_put_contents($this->manifestPath, '{"version":2}');
    chmod($this->manifestPath, 0600);

    expect(fn () => seedScenarioFixtures())->toThrow(RuntimeException::class, 'Unsupported');
});

it('rejects a malformed manifest', function (): void {
    file_put_contents($this->manifestPath, '{');
    chmod($this->manifestPath, 0600);

    expect(fn () => seedScenarioFixtures())->toThrow(JsonException::class);
});

it('fails atomically when an active signing key has no execution envelope', function (): void {
    $kek = config('services.execution_kek');
    config(['services.execution_kek' => '']);
    app(SigningKeyService::class)->ensureActive();
    config(['services.execution_kek' => $kek]);

    expect(fn () => seedScenarioFixtures())->toThrow(RuntimeException::class, 'no execution envelope')
        ->and(User::query()->count())->toBe(0)
        ->and(is_file($this->manifestPath))->toBeFalse();
});

it('fails closed for revoked saved credentials without issuing another token', function (): void {
    $manifest = seedScenarioFixtures();
    ApiKey::query()->whereKey($manifest['api_key_id'])->update(['revoked_at' => now()]);

    expect(fn () => seedScenarioFixtures())->toThrow(RuntimeException::class, 'credentials are invalid')
        ->and(ApiKey::query()->count())->toBe(1);
});

it('fails closed for a mismatched saved token hash', function (): void {
    $manifest = seedScenarioFixtures();
    ApiKey::query()->whereKey($manifest['api_key_id'])->update(['token_hash' => hash('sha256', 'different')]);

    expect(fn () => seedScenarioFixtures())->toThrow(RuntimeException::class, 'credentials are invalid');
});
