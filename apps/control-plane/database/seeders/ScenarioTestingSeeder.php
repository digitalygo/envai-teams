<?php

declare(strict_types=1);

namespace Database\Seeders;

use App\Auth\ApiKeyGuard;
use App\Models\AgentDefinition;
use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\LlmModel;
use App\Models\Project;
use App\Models\ProjectTool;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use App\Services\Auth\ApiKeyService;
use App\Services\Auth\SigningKeyEnvelope;
use App\Services\Auth\SigningKeyService;
use Illuminate\Database\Seeder;
use Illuminate\Support\Facades\DB;
use RuntimeException;

final class ScenarioTestingSeeder extends Seeder
{
    public const string MODEL = 'scenario/scripted';

    public const string EMAIL = 'scenario-client@example.invalid';

    public const string NAME = 'Scenario testing';

    public function run(): void
    {
        if (! app()->environment('local')) {
            return;
        }

        if (config('scenario-testing.enabled') !== true) {
            throw new RuntimeException('Scenario fixtures require SCENARIO_TESTING_ENABLED=true.');
        }

        $envelope = SigningKeyEnvelope::fromConfig();

        if ($envelope === null) {
            throw new RuntimeException('Scenario fixtures require an execution signing key encryption key.');
        }

        $path = (string) config('scenario-testing.manifest_path');
        $this->requirePrivateDirectory(dirname($path));
        $existing = is_file($path) ? $this->readManifest($path) : null;
        $controllerToken = $this->readPrivateFile((string) config('scenario-testing.controller_token_path'));

        if (strlen($controllerToken) < 32) {
            throw new RuntimeException('Scenario controller token must contain at least 32 characters.');
        }

        DB::transaction(function () use ($path, $existing, $controllerToken, $envelope): void {
            $user = User::query()->firstOrCreate(['email' => self::EMAIL], [
                'name' => 'Scenario client',
                'password' => bin2hex(random_bytes(32)),
            ]);
            LlmModel::query()->firstOrCreate(['id' => self::MODEL], [
                'provider' => 'scenario',
                'display_name' => 'Scripted scenario',
                'description' => 'Synthetic model for the isolated scenario gateway.',
                'released_at' => '2026-01-01 00:00:00',
                'context_length' => 128000,
                'max_completion_tokens' => 4096,
                'supported_parameters' => ['tools', 'tool_choice'],
                'pricing' => ['prompt' => '0', 'completion' => '0'],
                'upstream_available' => true,
            ]);
            $company = $this->company($user);
            $project = $this->project($company);
            $workspace = Workspace::query()
                ->where('project_id', $project->id)
                ->where('name', self::NAME)
                ->first();

            if ($workspace === null) {
                $workspace = new Workspace(['name' => self::NAME]);
                $workspace->forceFill([
                    'project_id' => $project->id,
                    'created_by_user_id' => $user->id,
                ])->save();
            }
            $parent = $this->agent($project, $user, 'coordinator', 'primary', []);
            $child = $this->agent($project, $user, 'researcher', 'subagent', [['name' => 'lookup_order']]);
            $team = Team::query()->firstOrNew(['project_id' => $project->id, 'name' => self::NAME]);

            if (! $team->exists) {
                $team->project_id = $project->id;
                $team->created_by_user_id = $user->id;
                $team->orchestrator_id = $parent->id;
                $team->description = 'Deterministic client-tool scenario team.';
                $team->save();
            }

            DB::table('team_agents')->insertOrIgnore([
                'team_id' => $team->id,
                'project_id' => $project->id,
                'agent_definition_id' => $child->id,
                'position' => 1,
                'role' => 'research',
                'created_at' => now(),
                'updated_at' => now(),
            ]);
            $chat = Chat::query()->firstOrNew(['workspace_id' => $workspace->id, 'project_id' => $project->id, 'team_id' => $team->id]);

            if (! $chat->exists) {
                $chat->workspace_id = $workspace->id;
                $chat->project_id = $project->id;
                $chat->created_by_user_id = $user->id;
                $chat->title = 'Scenario client-tool test';
                $chat->save();
            }
            $this->tool($project);
            $key = app(SigningKeyService::class)->ensureActive();

            if ($key->execution_private_key_envelope === null) {
                throw new RuntimeException('The active signing key has no execution envelope. Use a fresh scenario volume.');
            }

            $envelope->unwrap($key->id, $key->execution_private_key_envelope);
            $credentials = $this->credentials($project, $user, $existing);
            $this->writeManifest($path, [
                'version' => 1,
                ...$credentials,
                'company_id' => $company->id,
                'project_id' => $project->id,
                'user_id' => $user->id,
                'workspace_id' => $workspace->id,
                'team_id' => $team->id,
                'chat_id' => $chat->id,
                'parent_agent_id' => $parent->id,
                'child_agent_id' => $child->id,
                'model' => self::MODEL,
                'control_plane_url' => config('scenario-testing.control_plane_url'),
                'gateway_url' => config('scenario-testing.gateway_url'),
                'controller_url' => config('scenario-testing.controller_url'),
                'jwks_url' => config('scenario-testing.control_plane_url').'/.well-known/jwks.json',
                'controller_token' => $controllerToken,
            ]);
        });
    }

    private function company(User $user): Company
    {
        $company = Company::query()->where('name', self::NAME)->first();

        if ($company === null) {
            $company = new Company(['name' => self::NAME]);
            $company->forceFill(['created_by_user_id' => $user->id])->save();
        }

        CompanyMembership::query()->firstOrCreate(
            ['company_id' => $company->id, 'user_id' => $user->id],
            ['role' => 'admin'],
        );

        return $company;
    }

    private function project(Company $company): Project
    {
        $project = Project::query()
            ->where('company_id', $company->id)
            ->where('name', self::NAME)
            ->first();

        if ($project !== null) {
            return $project;
        }

        $project = new Project(['name' => self::NAME, 'description' => 'Deterministic scenario project.']);
        $project->forceFill(['company_id' => $company->id])->save();

        return $project;
    }

    private function agent(Project $project, User $user, string $name, string $mode, array $tools): AgentDefinition
    {
        $agent = AgentDefinition::query()->where('project_id', $project->id)->where('name', $name)->first();

        if ($agent !== null) {
            return $agent;
        }

        $agent = new AgentDefinition([
            'name' => $name,
            'description' => 'Synthetic '.$name.' for scenario testing.',
            'system_prompt' => 'Follow the registered scenario and use only the configured tools.',
            'model' => self::MODEL,
            'mode' => $mode,
            'tools_enabled' => [],
            'external_tools_enabled' => $tools,
            'permissions' => [],
            'can_write_knowledge' => false,
            'can_write_skills' => false,
            'config' => [],
        ]);
        $agent->forceFill([
            'project_id' => $project->id,
            'created_by_user_id' => $user->id,
        ])->save();

        return $agent;
    }

    private function tool(Project $project): ProjectTool
    {
        $tool = ProjectTool::query()
            ->where('project_id', $project->id)
            ->where('name', 'lookup_order')
            ->first();

        if ($tool !== null) {
            return $tool;
        }

        $tool = new ProjectTool([
            'name' => 'lookup_order',
            'kind' => 'client',
            'description' => 'Look up an order in the local consumer application.',
            'parameters' => [
                'type' => 'object',
                'properties' => ['order_id' => ['type' => 'string']],
                'required' => ['order_id'],
                'additionalProperties' => false,
            ],
            'timeout_seconds' => 120,
        ]);
        $tool->forceFill(['project_id' => $project->id])->save();

        return $tool;
    }

    private function credentials(Project $project, User $user, ?array $existing): array
    {
        if ($existing !== null) {
            $token = $existing['api_key'] ?? '';
            $keyId = $existing['api_key_id'] ?? '';
            $key = is_string($keyId) ? ApiKey::query()->find($keyId) : null;
            $principal = is_string($token) ? app(ApiKeyGuard::class)->verify($token) : null;

            if (! is_string($token) || $key === null || $key->project_id !== $project->id
                || $principal?->projectId() !== $project->id
                || ! hash_equals($key->token_hash, hash('sha256', substr($token, strlen((string) config('envai.api_keys.token_prefix')) + 26)))) {
                throw new RuntimeException('Saved scenario credentials are invalid. Reset the disposable scenario stack.');
            }

            return ['api_key' => $token, 'api_key_id' => $keyId];
        }

        [$key, $token] = app(ApiKeyService::class)->createForProject($project, $user, self::NAME, ['completions:write']);

        return ['api_key' => $token, 'api_key_id' => $key->id];
    }

    private function requirePrivateDirectory(string $directory): void
    {
        if (! is_dir($directory) || is_link($directory) || ! is_writable($directory)
            || (fileperms($directory) & 0077) !== 0) {
            throw new RuntimeException('The scenario manifest directory must exist, be writable, and have mode 0700.');
        }
    }

    private function readPrivateFile(string $path): string
    {
        if (! is_file($path) || is_link($path) || (fileperms($path) & 0077) !== 0) {
            throw new RuntimeException('Scenario credential files must be regular private files with mode 0600.');
        }

        $contents = file_get_contents($path);

        if ($contents === false) {
            throw new RuntimeException('Unable to read scenario credentials.');
        }

        return trim($contents);
    }

    private function readManifest(string $path): array
    {
        $manifest = json_decode($this->readPrivateFile($path), true, 32, JSON_THROW_ON_ERROR);

        if (! is_array($manifest) || ($manifest['version'] ?? null) !== 1) {
            throw new RuntimeException('Unsupported scenario fixture manifest.');
        }

        return $manifest;
    }

    private function writeManifest(string $path, array $manifest): void
    {
        $temporary = tempnam(dirname($path), '.fixtures-');

        if ($temporary === false) {
            throw new RuntimeException('Unable to create the scenario fixture manifest.');
        }

        try {
            if (! chmod($temporary, 0600)
                || file_put_contents($temporary, json_encode($manifest, JSON_PRETTY_PRINT | JSON_THROW_ON_ERROR)."\n") === false
                || ! rename($temporary, $path)) {
                throw new RuntimeException('Unable to save the scenario fixture manifest.');
            }
        } finally {
            if (is_file($temporary)) {
                unlink($temporary);
            }
        }
    }
}
