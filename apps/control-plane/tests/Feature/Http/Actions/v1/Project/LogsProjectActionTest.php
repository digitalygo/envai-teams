<?php

declare(strict_types=1);

use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class);

describe('Project logs endpoint', function (): void {
    it('returns only content free metadata and keeps origin and actor keys distinct', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [$key, $token] = $this->projectKey($project);
        [$actorKey] = $this->projectKey($project, null, 'control key');
        [$workspace, , $chat] = $this->conversation($project);
        $this->seedChatContent($project, $workspace, $chat, $key, 'sentinel-secret-content');

        DB::table('chat_events')->insert([
            'id' => 'evt_'.Str::ulid(),
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'actor_api_key_id' => $actorKey->getKey(),
            'chat_id' => $chat->getKey(),
            'workspace_id' => $workspace->getKey(),
            'seq' => 2,
            'turn_id' => 'cmpl_control',
            'type' => 'tool.result',
            'ts' => now(),
            'agent' => json_encode(['id' => 'agt_fixture', 'role' => 'subagent', 'name' => 'Leaky agent'], JSON_THROW_ON_ERROR),
            'data' => json_encode([
                'status' => 'ok',
                'usage' => ['prompt_tokens' => 9],
                'tool_name' => 'fixture',
                'text' => 'sentinel-tool-output',
                'output' => 'sentinel-output',
                'secret' => 'sk_live_leak',
                'signature' => 'signature-leak',
            ], JSON_THROW_ON_ERROR),
        ]);

        $response = $this->withToken($token)
            ->getJson('/api/v1/projects/'.$project->getKey().'/logs?from='.now()->toDateString().'&to='.now()->toDateString().'&type=tool.result');

        $response->assertOk();

        $row = $response->json('data.0');

        expect($row['api_key_id'])->toBe($key->getKey())
            ->and($row['actor_api_key_id'])->toBe($actorKey->getKey())
            ->and($row['data']['status'])->toBe('ok')
            ->and($row['data']['usage'])->toBe(['prompt_tokens' => 9])
            ->and($row['agent'])->toBe(['id' => 'agt_fixture', 'role' => 'subagent'])
            ->and(json_encode($response->json('data'), JSON_THROW_ON_ERROR))->not->toContain('sentinel-tool-output')
            ->and(json_encode($response->json('data'), JSON_THROW_ON_ERROR))->not->toContain('sk_live_leak')
            ->and(json_encode($response->json('data'), JSON_THROW_ON_ERROR))->not->toContain('Leaky agent');
    });

    it('filters by chat and by either origin or actor key', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [$key, $token] = $this->projectKey($project);
        [$actorKey] = $this->projectKey($project, null, 'control key');
        [$workspace, , $chat] = $this->conversation($project);
        $this->seedChatContent($project, $workspace, $chat, $key);

        DB::table('chat_events')->insert([
            'id' => 'evt_'.Str::ulid(),
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'actor_api_key_id' => $actorKey->getKey(),
            'chat_id' => $chat->getKey(),
            'workspace_id' => $workspace->getKey(),
            'seq' => 2,
            'turn_id' => 'cmpl_control',
            'type' => 'turn.control',
            'ts' => now(),
            'agent' => json_encode([], JSON_THROW_ON_ERROR),
            'data' => json_encode(['status' => 'ok'], JSON_THROW_ON_ERROR),
        ]);

        $this->withToken($token)
            ->getJson('/api/v1/projects/'.$project->getKey().'/logs?chat_id='.$chat->getKey().'&api_key_id='.$actorKey->getKey())
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.type', 'turn.control');

        $this->withToken($token)
            ->getJson('/api/v1/projects/'.$project->getKey().'/logs?chat_id=cht_01ARZ3NDEKTSV4RRFFQ69G5FAV')
            ->assertNotFound();
    });

    it('hides the logs from another project key and rejects bad ranges', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $other = $this->createProject($company);
        [, $token] = $this->projectKey($project);
        [, $otherToken] = $this->projectKey($other);

        $this->withToken($otherToken)
            ->getJson('/api/v1/projects/'.$project->getKey().'/logs')
            ->assertNotFound();

        $this->app['auth']->forgetGuards();

        $this->withToken($token)
            ->getJson('/api/v1/projects/'.$project->getKey().'/logs?from=2026-10-20&to=2026-10-01')
            ->assertStatus(422);
    });

    it('lets an assigned company user read the project logs', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $user = $this->companyUser($company);
        $this->assignProject($project, $user);
        [$workspace, , $chat] = $this->conversation($project);
        [$key] = $this->projectKey($project);
        $this->seedChatContent($project, $workspace, $chat, $key);

        $this->actingAs($user)
            ->getJson('/api/v1/projects/'.$project->getKey().'/logs')
            ->assertOk()
            ->assertJsonCount(1, 'data');
    });
});
