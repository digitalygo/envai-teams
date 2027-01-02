<?php

declare(strict_types=1);

use App\Services\Reporting\ProjectActivityReport;
use Illuminate\Database\QueryException;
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

    it('preserves valid requested reasoning metadata and excludes invalid or absent values', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [$key, $token] = $this->projectKey($project);
        [$workspace, , $chat] = $this->conversation($project);
        $expected = [];
        $sequence = 0;
        foreach ([
            ['turn.started', 'reasoning_effort', 'max', 'max'],
            ['agent.started', 'reasoning_effort', 'none', 'none'],
            ['agent.done', 'requested_reasoning_effort', 'high', 'high'],
            ['turn.completed', 'reasoning_effort', 'default', 'default'],
            ['turn.failed', 'reasoning_effort', ['secret' => 'private'], null],
            ['agent.done', 'requested_reasoning_effort', 'private-prompt', null],
            ['turn.cancelled', 'reasoning_effort', null, null],
            ['agent.started', 'reasoning_effort', 42, null],
        ] as [$type, $field, $value, $effort]) {
            insertActivityEvent($project, $workspace, $chat, $key, ++$sequence, $type, [$field => $value, 'text' => 'private']);
            $expected[$sequence] = $effort === null ? [] : [$field => $effort];
        }
        insertActivityEvent($project, $workspace, $chat, $key, ++$sequence, 'agent.done', []);
        $expected[$sequence] = [];
        $rows = $this->withToken($token)->getJson('/api/v1/projects/'.$project->getKey().'/logs?from=2026-10-10&to=2026-10-10')
            ->assertOk()->json('data');
        expect($rows)->toHaveCount(count($expected));
        foreach ($rows as $row) {
            expect($row['data'])->toBe($expected[$row['seq']]);
        }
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

function insertActivityEvent(object $project, object $workspace, object $chat, object $key, int $sequence, string $type, array $data = [], string $timestamp = '2026-10-10T12:00:00+00:00', ?string $actorKeyId = null): void
{
    DB::table('chat_events')->insert([
        'id' => 'evt_'.Str::ulid(),
        'project_id' => $project->getKey(),
        'api_key_id' => $key->getKey(),
        'actor_api_key_id' => $actorKeyId,
        'chat_id' => $chat->getKey(),
        'workspace_id' => $workspace->getKey(),
        'seq' => $sequence,
        'turn_id' => 'cmpl_activity_fixture',
        'type' => $type,
        'ts' => $timestamp,
        'agent' => json_encode(['instance_id' => 'instance_activity', 'name' => 'private-agent-name'], JSON_THROW_ON_ERROR),
        'data' => json_encode($data, JSON_THROW_ON_ERROR),
    ]);
}

describe('Project activity analytics representation', function (): void {
    beforeEach(function (): void {
        $this->activityProject = $this->projectFor($this->companyAdmin($this->createCompany()));
        [$this->activityKey, $this->activityToken] = $this->projectKey($this->activityProject);
        [$this->activityWorkspace, , $this->activityChat] = $this->conversation($this->activityProject);
        $this->activityUrl = '/api/v1/projects/'.$this->activityProject->getKey().'/logs?view=analytics&from=2026-10-10&to=2026-10-11';
        $this->appendActivity = function (int $sequence, string $type, array $data = [], string $timestamp = '2026-10-10T12:00:00+00:00', ?string $actorKeyId = null): void {
            insertActivityEvent($this->activityProject, $this->activityWorkspace, $this->activityChat, $this->activityKey, $sequence, $type, $data, $timestamp, $actorKeyId);
        };
    });

    it('aggregates every retained row beyond a log page and zero fills the UTC window', function (): void {
        for ($sequence = 1; $sequence <= 137; $sequence++) {
            ($this->appendActivity)($sequence, 'message.delta', ['text' => 'private-prompt', 'usage' => ['output' => 'private-output']]);
        }
        ($this->appendActivity)(138, 'turn.started', [], '2026-10-09T23:59:59+00:00');
        ($this->appendActivity)(139, 'turn.started', [], '2026-10-12T00:00:00+00:00');
        ($this->appendActivity)(140, 'turn.started', [], '2026-10-10T00:00:00+00:00');

        $response = $this->withToken($this->activityToken)->getJson($this->activityUrl)->assertOk();
        $response->assertJsonPath('data.coverage.observed_event_count', 138)
            ->assertJsonPath('data.coverage.aggregation', 'all_retained_matching_rows')
            ->assertJsonPath('data.coverage.execution_history_complete', false)
            ->assertJsonPath('data.coverage.configured_retention_days', 30)
            ->assertJsonPath('data.coverage.oldest_observed_at', '2026-10-10T00:00:00+00:00')
            ->assertJsonPath('data.coverage.newest_observed_at', '2026-10-10T12:00:00+00:00')
            ->assertJsonPath('data.window.timezone', 'UTC')
            ->assertJsonPath('data.window.api_key_id', null)
            ->assertJsonPath('data.daily.0.event_count', 138)
            ->assertJsonPath('data.daily.1.date', '2026-10-11')
            ->assertJsonPath('data.daily.1.event_count', 0)
            ->assertJsonPath('data.event_types.items.0.count', 137)
            ->assertJsonMissingPath('links')
            ->assertJsonMissingPath('meta');

        expect($response->getContent())->not->toContain('private-prompt', 'private-output', 'private-agent-name');
    });

    it('classifies exact tool openings and file knowledge reads without counting closing events twice', function (): void {
        $sequence = 0;
        foreach (['read', 'wiki_read', 'skill_read', 'wiki_read_source', 'wiki_read_artifact'] as $name) {
            ($this->appendActivity)(++$sequence, 'agent.tool.start', ['tool_name' => $name, 'kind' => 'knowledge', 'arguments' => ['path' => '/private/file']]);
            ($this->appendActivity)(++$sequence, 'agent.tool.complete', ['tool_name' => $name, 'is_error' => false, 'usage' => ['duration_ms' => 7, 'tool_calls' => 100]]);
        }
        ($this->appendActivity)(++$sequence, 'agent.tool.request', ['tool_name' => 'read', 'kind' => 'client']);
        ($this->appendActivity)(++$sequence, 'agent.tool.result', ['is_error' => false]);
        foreach (['wiki_ls', 'list', 'stat', 'search', 'skill_list', 'reader'] as $name) {
            ($this->appendActivity)(++$sequence, 'agent.tool.start', ['tool_name' => $name, 'kind' => 'knowledge']);
        }
        ($this->appendActivity)(++$sequence, 'agent.tool.start', ['tool_name' => 'read']);
        ($this->appendActivity)(++$sequence, 'agent.tool.start', ['tool_name' => ['read'], 'kind' => 'knowledge']);
        ($this->appendActivity)(++$sequence, 'agent.tool.start', ['tool_name' => '', 'kind' => 'knowledge']);
        ($this->appendActivity)(++$sequence, 'agent.tool.start', ['tool_name' => str_repeat('x', 129)]);
        ($this->appendActivity)(++$sequence, 'agent.tool.start', ['tool_name' => ' ', 'kind' => str_repeat('x', 81)]);

        $response = $this->withToken($this->activityToken)->getJson($this->activityUrl)->assertOk();
        $response->assertJsonPath('data.daily.0.tool_start_count', 17)
            ->assertJsonPath('data.daily.0.file_read_start_count', 5)
            ->assertJsonPath('data.tools.missing_name_count', 3)
            ->assertJsonPath('data.durations.tool_execution.sample_count', 5);

        expect(array_column($response->json('data.file_reads'), 'count'))->toBe([1, 1, 1, 1, 1])
            ->and(array_sum(array_column($response->json('data.tools.items'), 'count')))->toBe(14)
            ->and($response->getContent())->not->toContain('/private/file', 'arguments');
    });

    it('keeps failure levels distinct and treats malformed tool status as unknown', function (): void {
        $events = [
            ['turn.failed', []], ['agent.done', ['status' => 'failed']],
            ['agent.done', ['status' => 'completed']], ['agent.done', ['status' => 'cancelled']], ['agent.failed', []],
            ['agent.tool.complete', ['is_error' => true]], ['agent.tool.result', ['is_error' => true]],
            ['agent.tool.result', ['is_error' => false]], ['agent.tool.complete', ['is_error' => 'true']],
            ['agent.tool.result', ['is_error' => null]], ['agent.tool.result', []],
            ['other.error', ['is_error' => true]], ['turn.cancelled', []],
        ];
        foreach ($events as $index => [$type, $data]) {
            ($this->appendActivity)($index + 1, $type, $data);
        }

        $this->withToken($this->activityToken)->getJson($this->activityUrl)->assertOk()
            ->assertJsonPath('data.failures.turn_event_count', 1)
            ->assertJsonPath('data.failures.agent_event_count', 1)
            ->assertJsonPath('data.failures.tool_event_count', 2)
            ->assertJsonPath('data.failures.tool_result_unknown_status_count', 3)
            ->assertJsonPath('data.daily.0.turn_failure_count', 1)
            ->assertJsonPath('data.daily.0.agent_failure_count', 1)
            ->assertJsonPath('data.daily.0.tool_failure_count', 2);
    });

    it('uses strictly typed measured durations with exact fixed buckets and separate populations', function (): void {
        $sequence = 0;
        foreach ([0, 99, 100, 499, 500, 999, 1000, 1999, 2000, 4999, 5000, 9999, 10000, 29999, 30000] as $duration) {
            ($this->appendActivity)(++$sequence, 'agent.tool.complete', ['usage' => ['duration_ms' => $duration]]);
        }
        foreach ([-1, '10', true, [], ['value' => 10], 9007199254740992] as $duration) {
            ($this->appendActivity)(++$sequence, 'agent.tool.complete', ['usage' => ['duration_ms' => $duration]]);
        }
        ($this->appendActivity)(++$sequence, 'agent.tool.complete', ['usage' => ['duration_ms' => null]]);
        ($this->appendActivity)(++$sequence, 'agent.tool.complete', []);
        ($this->appendActivity)(++$sequence, 'agent.tool.complete', ['duration_ms' => 123]);
        foreach (['turn.completed', 'turn.failed', 'turn.cancelled'] as $index => $type) {
            ($this->appendActivity)(++$sequence, $type, ['usage' => ['duration_ms' => ($index + 1) * 1000]]);
        }
        ($this->appendActivity)(++$sequence, 'agent.tool.result', ['usage' => ['duration_ms' => 777]]);
        ($this->appendActivity)(++$sequence, 'agent.done', ['usage' => ['duration_ms' => 888]]);

        $response = $this->withToken($this->activityToken)->getJson($this->activityUrl)->assertOk();
        $tool = $response->json('data.durations.tool_execution');
        $turn = $response->json('data.durations.turn_execution');
        expect($tool['candidate_count'])->toBe(24)
            ->and($tool['sample_count'])->toBe(15)
            ->and($tool['missing_count'])->toBe(3)
            ->and($tool['invalid_count'])->toBe(6)
            ->and($tool['zero_count'])->toBe(1)
            ->and($tool['min_ms'])->toBe(0)
            ->and($tool['max_ms'])->toBe(30000)
            ->and((float) $tool['p50_ms'])->toBe(1999.0)
            ->and(abs($tool['p95_ms'] - 29999.3))->toBeLessThan(0.0001)
            ->and(array_column($tool['buckets'], 'count'))->toBe([2, 2, 2, 2, 2, 2, 2, 1])
            ->and($tool['buckets'][7]['upper_ms'])->toBeNull()
            ->and($turn['sample_count'])->toBe(3)
            ->and((float) $turn['avg_ms'])->toBe(2000.0)
            ->and((float) $turn['p95_ms'])->toBe(2900.0);
    });

    it('accepts fractional and maximum safe numeric durations without accepting scalar lookalikes', function (): void {
        ($this->appendActivity)(1, 'turn.completed', ['usage' => ['duration_ms' => 0.5]]);
        ($this->appendActivity)(2, 'turn.completed', ['usage' => ['duration_ms' => 9007199254740991]]);
        ($this->appendActivity)(3, 'turn.completed', ['usage' => false]);
        ($this->appendActivity)(4, 'turn.completed', ['usage' => ['duration_ms' => '9007199254740991']]);

        $this->withToken($this->activityToken)->getJson($this->activityUrl)->assertOk()
            ->assertJsonPath('data.durations.turn_execution.sample_count', 2)
            ->assertJsonPath('data.durations.turn_execution.missing_count', 1)
            ->assertJsonPath('data.durations.turn_execution.invalid_count', 1)
            ->assertJsonPath('data.durations.turn_execution.min_ms', 0.5)
            ->assertJsonPath('data.durations.turn_execution.max_ms', 9007199254740991);
    });

    it('returns null measurements and timestamps with zero-filled categories for an empty project', function (): void {
        $response = $this->withToken($this->activityToken)->getJson($this->activityUrl)->assertOk();
        $response->assertJsonPath('data.coverage.observed_event_count', 0)
            ->assertJsonPath('data.coverage.oldest_observed_at', null)
            ->assertJsonPath('data.coverage.newest_observed_at', null)
            ->assertJsonPath('data.event_types.items', [])
            ->assertJsonPath('data.tools.items', [])
            ->assertJsonPath('data.durations.tool_execution.avg_ms', null)
            ->assertJsonPath('data.durations.turn_execution.p95_ms', null);
        expect(array_column($response->json('data.file_reads'), 'count'))->toBe([0, 0, 0, 0, 0])
            ->and(array_column($response->json('data.durations.tool_execution.buckets'), 'count'))->toBe([0, 0, 0, 0, 0, 0, 0, 0]);
    });

    it('limits only displayed groups while accounting for every retained event and tool opening', function (): void {
        for ($index = 0; $index < 55; $index++) {
            ($this->appendActivity)($index + 1, 'custom.'.str_pad((string) $index, 2, '0', STR_PAD_LEFT));
            ($this->appendActivity)($index + 56, 'agent.tool.start', ['tool_name' => 'tool_'.str_pad((string) $index, 2, '0', STR_PAD_LEFT), 'kind' => 'client']);
        }
        $response = $this->withToken($this->activityToken)->getJson($this->activityUrl)->assertOk();
        $response->assertJsonPath('data.coverage.observed_event_count', 110)
            ->assertJsonCount(50, 'data.event_types.items')
            ->assertJsonPath('data.event_types.other_count', 6)
            ->assertJsonPath('data.event_types.omitted_group_count', 6)
            ->assertJsonCount(50, 'data.tools.items')
            ->assertJsonPath('data.tools.other_count', 5)
            ->assertJsonPath('data.tools.omitted_group_count', 5)
            ->assertJsonPath('data.tools.items.0.tool_name', 'tool_00')
            ->assertJsonPath('data.tools.items.49.tool_name', 'tool_49');
    });

    it('keeps key filters origin-or-actor scoped and cannot leak another project or chat', function (): void {
        [$actorKey] = $this->projectKey($this->activityProject, null, 'control key');
        ($this->appendActivity)(1, 'turn.failed', [], '2026-10-10T12:00:00+00:00', $actorKey->getKey());
        ($this->appendActivity)(2, 'turn.completed');
        [$otherWorkspace, , $otherChat] = $this->conversation($this->activityProject);
        insertActivityEvent($this->activityProject, $otherWorkspace, $otherChat, $this->activityKey, 1, 'turn.failed');
        $foreign = $this->createProject($this->createCompany());
        [$foreignKey, $foreignToken] = $this->projectKey($foreign);
        [$foreignWorkspace, , $foreignChat] = $this->conversation($foreign);
        insertActivityEvent($foreign, $foreignWorkspace, $foreignChat, $foreignKey, 1, 'turn.failed');

        $this->withToken($this->activityToken)->getJson($this->activityUrl.'&api_key_id='.$actorKey->getKey())
            ->assertOk()->assertJsonPath('data.coverage.observed_event_count', 1);
        $this->withToken($this->activityToken)->getJson($this->activityUrl.'&api_key_id='.$this->activityKey->getKey().'&chat_id='.$this->activityChat->getKey())
            ->assertOk()->assertJsonPath('data.coverage.observed_event_count', 2);
        $this->withToken($this->activityToken)->getJson($this->activityUrl.'&api_key_id='.$foreignKey->getKey())->assertNotFound();
        $this->withToken($this->activityToken)->getJson($this->activityUrl.'&chat_id='.$foreignChat->getKey())->assertNotFound();
        $this->app['auth']->forgetGuards();
        $this->withToken($foreignToken)->getJson($this->activityUrl)->assertNotFound();
    });

    it('keeps UTC day assignment independent of timestamp offsets and scopes empty key results', function (): void {
        ($this->appendActivity)(1, 'turn.started', [], '2026-10-11T01:30:00+02:00');
        ($this->appendActivity)(2, 'turn.started', [], '2026-10-11T23:59:59+00:00');
        [$unusedKey] = $this->projectKey($this->activityProject, null, 'unused key');

        $this->withToken($this->activityToken)->getJson($this->activityUrl)->assertOk()
            ->assertJsonPath('data.daily.0.event_count', 1)
            ->assertJsonPath('data.daily.1.event_count', 1)
            ->assertJsonPath('data.coverage.newest_observed_at', '2026-10-11T23:59:59+00:00');
        $this->withToken($this->activityToken)->getJson($this->activityUrl.'&api_key_id='.$unusedKey->getKey())->assertOk()
            ->assertJsonPath('data.coverage.observed_event_count', 0)
            ->assertJsonPath('data.window.api_key_id', $unusedKey->getKey());
    });

    it('denies unassigned human sessions and mismatched key headers without changing existing scope rules', function (): void {
        $this->getJson($this->activityUrl)->assertUnauthorized();
        $otherProject = $this->createProject($this->activityProject->company);
        $this->withToken($this->activityToken)->withHeader('X-Envai-Project-Id', $otherProject->getKey())
            ->getJson($this->activityUrl)->assertForbidden();
        $this->flushHeaders();
        $this->app['auth']->forgetGuards();
        $unassigned = $this->companyUser($this->activityProject->company);
        $this->actingAs($unassigned, 'web')->getJson($this->activityUrl)->assertNotFound();
    });

    it('reports the configured retention without claiming that it guarantees historical coverage', function (): void {
        config(['envai.chats.event_retention_days' => 7]);

        $this->withToken($this->activityToken)->getJson($this->activityUrl)->assertOk()
            ->assertJsonPath('data.coverage.configured_retention_days', 7)
            ->assertJsonPath('data.coverage.execution_history_complete', false)
            ->assertJsonPath('data.coverage.aggregation', 'all_retained_matching_rows');
    });

    it('fails the whole analytics response when the aggregate query times out', function (): void {
        $aggregateAttempts = 0;
        DB::connection()->beforeExecuting(function (string $sql, array $bindings) use (&$aggregateAttempts): void {
            if (str_contains($sql, 'WITH scoped AS (')) {
                $aggregateAttempts++;

                throw new QueryException(
                    'pgsql',
                    $sql,
                    $bindings,
                    new PDOException('canceling statement due to statement timeout'),
                );
            }
        });

        $this->withToken($this->activityToken)->getJson($this->activityUrl)->assertStatus(500)
            ->assertJsonMissingPath('data')
            ->assertJsonMissingPath('coverage')
            ->assertJsonMissingPath('daily');

        expect($aggregateAttempts)->toBe(1);
    });

    it('rejects incompatible pagination and event type filters rather than returning partial analytics', function (string $query): void {
        $this->withToken($this->activityToken)->getJson($this->activityUrl.$query)->assertStatus(422);
    })->with(['&page=1', '&per_page=100', '&type=agent.tool.start']);

    it('enforces a hard 365-day window even when the configured report limit is higher', function (): void {
        config(['envai.reporting.max_days' => 366]);
        $url = '/api/v1/projects/'.$this->activityProject->getKey().'/logs?view=analytics&from=2026-01-01&to=';
        $this->withToken($this->activityToken)->getJson($url.'2026-12-31')->assertOk()->assertJsonCount(365, 'data.daily');
        $this->withToken($this->activityToken)->getJson($url.'2027-01-01')->assertStatus(422);
        $this->withToken($this->activityToken)->getJson($url.'2025-12-31')->assertStatus(422);
        $this->withToken($this->activityToken)->getJson($url.'invalid')->assertStatus(422);
        $this->withToken($this->activityToken)->getJson(str_replace('view=analytics', 'view=other', $this->activityUrl))->assertStatus(422);
    });

    it('preserves events mode and permits an assigned human to request analytics', function (): void {
        ($this->appendActivity)(1, 'turn.started');
        $this->withToken($this->activityToken)->getJson(str_replace('view=analytics', 'view=events', $this->activityUrl))
            ->assertOk()->assertJsonCount(1, 'data')->assertJsonPath('data.0.type', 'turn.started')->assertJsonStructure(['meta', 'links']);
        $user = $this->companyUser($this->activityProject->company);
        $this->assignProject($this->activityProject, $user);
        $this->app['auth']->forgetGuards();
        $this->withHeaders(['Authorization' => 'Bearer invalid'])->actingAs($user, 'web')->getJson($this->activityUrl)->assertUnauthorized();
        $this->flushHeaders();
        $this->app['auth']->forgetGuards();
        $this->actingAs($user, 'web')->getJson($this->activityUrl)->assertOk()->assertJsonPath('data.coverage.observed_event_count', 1);
    });
});

it('rejects unsafe analytics numbers rather than silently rounding or truncating counts', function (): void {
    $report = app(ProjectActivityReport::class);
    $method = new ReflectionMethod($report, 'assertSafeNumbers');
    $method->invoke($report, ['count' => 9007199254740991, 'nested' => ['fraction' => 0.5]]);

    expect(fn () => $method->invoke($report, ['count' => 9007199254740992]))->toThrow(OverflowException::class);
});
