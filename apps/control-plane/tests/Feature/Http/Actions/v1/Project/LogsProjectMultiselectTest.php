<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\Project;
use App\Models\Workspace;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class);

function logEventRow(Project $project, Workspace $workspace, Chat $chat, ?ApiKey $key, int $sequence, string $type, string $timestamp = '2026-10-10T12:00:00+00:00', ?ApiKey $actorKey = null, array $data = []): array
{
    return [
        'id' => 'evt_'.Str::ulid(),
        'project_id' => $project->getKey(),
        'api_key_id' => $key?->getKey(),
        'actor_api_key_id' => $actorKey?->getKey(),
        'chat_id' => $chat->getKey(),
        'workspace_id' => $workspace->getKey(),
        'seq' => $sequence,
        'turn_id' => 'cmpl_multiselect_fixture',
        'type' => $type,
        'ts' => $timestamp,
        'agent' => json_encode(['id' => 'agt_fixture', 'name' => 'private-agent-name'], JSON_THROW_ON_ERROR),
        'data' => json_encode($data, JSON_THROW_ON_ERROR),
    ];
}

function insertLogEvent(Project $project, Workspace $workspace, Chat $chat, ?ApiKey $key, int $sequence, string $type, string $timestamp = '2026-10-10T12:00:00+00:00', ?ApiKey $actorKey = null, array $data = []): void
{
    DB::table('chat_events')->insert(logEventRow($project, $workspace, $chat, $key, $sequence, $type, $timestamp, $actorKey, $data));
}

function logFilterQuery(array $filters): string
{
    return http_build_query($filters);
}

describe('Project log multiselect filters', function (): void {
    beforeEach(function (): void {
        $this->logProject = $this->projectFor($this->companyAdmin($this->createCompany()));
        [$this->logKey, $this->logToken] = $this->projectKey($this->logProject);
        [$this->logWorkspace, , $this->logChat] = $this->conversation($this->logProject);
        $this->logUrl = '/api/v1/projects/'.$this->logProject->getKey().'/logs';
        $this->logWindow = 'from=2026-10-10&to=2026-10-11';
        $this->appendLog = function (int $sequence, string $type, string $timestamp = '2026-10-10T12:00:00+00:00', ?ApiKey $key = null, ?Workspace $workspace = null, ?Chat $chat = null, ?ApiKey $actorKey = null, array $data = []): void {
            insertLogEvent($this->logProject, $workspace ?? $this->logWorkspace, $chat ?? $this->logChat, $key ?? $this->logKey, $sequence, $type, $timestamp, $actorKey, $data);
        };
    });

    it('ORs choices within each dimension and ANDs dimensions with grouped origin or actor keys', function (): void {
        [$workspaceB, , $chatB] = $this->conversation($this->logProject);
        [$otherKey] = $this->projectKey($this->logProject, null, 'second key');

        ($this->appendLog)(1, 'alpha');
        insertLogEvent($this->logProject, $workspaceB, $chatB, $this->logKey, 1, 'beta');
        ($this->appendLog)(3, 'alpha', '2026-10-10T12:00:00+00:00', $otherKey, null, null, $this->logKey);
        insertLogEvent($this->logProject, $workspaceB, $chatB, $otherKey, 2, 'gamma');
        ($this->appendLog)(5, 'delta');

        $combined = $this->logUrl.'?'.$this->logWindow.'&'.logFilterQuery([
            'types' => ['alpha', 'beta'],
            'workspace_ids' => [$this->logWorkspace->getKey(), $workspaceB->getKey()],
            'api_key_ids' => [$this->logKey->getKey()],
        ]);
        $response = $this->withToken($this->logToken)->getJson($combined)->assertOk()->assertJsonPath('meta.total', 3);
        $returnedTypes = array_column($response->json('data'), 'type');
        sort($returnedTypes);
        expect($returnedTypes)->toBe(['alpha', 'alpha', 'beta']);

        $this->withToken($this->logToken)->getJson($this->logUrl.'?'.$this->logWindow.'&'.logFilterQuery([
            'types' => ['gamma', 'delta'],
            'workspace_ids' => [$this->logWorkspace->getKey(), $workspaceB->getKey()],
        ]))->assertOk()->assertJsonCount(2, 'data');

        $keyGrouped = $this->withToken($this->logToken)->getJson($this->logUrl.'?'.$this->logWindow.'&'.logFilterQuery([
            'types' => ['alpha'],
            'workspace_ids' => [$this->logWorkspace->getKey()],
            'api_key_ids' => [$this->logKey->getKey(), $otherKey->getKey()],
        ]))->assertOk()->assertJsonPath('meta.total', 2);
        expect(array_column($keyGrouped->json('data'), 'actor_api_key_id'))->toContain($this->logKey->getKey());
    });

    it('answers 404 for unknown, foreign, mixed and deleted workspace or key ids', function (): void {
        $foreignProject = $this->createProject($this->createCompany());
        [$foreignKey] = $this->projectKey($foreignProject);
        [$foreignWorkspace, , $foreignChat] = $this->conversation($foreignProject);
        insertLogEvent($foreignProject, $foreignWorkspace, $foreignChat, $foreignKey, 1, 'foreign.event');

        $deletedWorkspace = Workspace::factory()->create(['project_id' => $this->logProject->getKey()]);
        $deletedWorkspace->delete();

        $unknownKey = 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV';
        $unknownWorkspace = 'wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV';

        $requests = [
            ['api_key_ids' => [$unknownKey]],
            ['api_key_ids' => [$foreignKey->getKey()]],
            ['api_key_ids' => [$this->logKey->getKey(), $foreignKey->getKey()]],
            ['workspace_ids' => [$unknownWorkspace]],
            ['workspace_ids' => [$foreignWorkspace->getKey()]],
            ['workspace_ids' => [$this->logWorkspace->getKey(), $foreignWorkspace->getKey()]],
            ['workspace_ids' => [$deletedWorkspace->getKey()]],
        ];

        foreach ($requests as $filters) {
            $this->withToken($this->logToken)
                ->getJson($this->logUrl.'?'.$this->logWindow.'&'.logFilterQuery($filters))
                ->assertNotFound();
        }
    });

    it('keeps revoked project keys filterable as origin or actor keys', function (): void {
        [$revokedKey] = $this->projectKey($this->logProject, null, 'revoked key');
        [$revokedActor] = $this->projectKey($this->logProject, null, 'revoked actor');
        $revokedKey->forceFill(['revoked_at' => now()])->save();
        $revokedActor->forceFill(['revoked_at' => now()])->save();

        ($this->appendLog)(1, 'revoked.origin', '2026-10-10T12:00:00+00:00', $revokedKey);
        ($this->appendLog)(2, 'revoked.actor', '2026-10-10T12:00:00+00:00', $revokedActor, null, null, $revokedActor);

        $this->withToken($this->logToken)->getJson($this->logUrl.'?'.$this->logWindow.'&'.logFilterQuery([
            'api_key_ids' => [$revokedKey->getKey(), $revokedActor->getKey()],
        ]))->assertOk()->assertJsonPath('meta.total', 2);
    });

    it('keeps scalar filters backward compatible and treats chat_id as an additional AND', function (): void {
        [$workspaceB, , $chatB] = $this->conversation($this->logProject);
        [$actorKey] = $this->projectKey($this->logProject, null, 'control key');

        ($this->appendLog)(1, 'alpha');
        insertLogEvent($this->logProject, $workspaceB, $chatB, $this->logKey, 1, 'alpha');
        ($this->appendLog)(3, 'beta', '2026-10-10T12:00:00+00:00', $this->logKey, null, null, $actorKey);

        $this->withToken($this->logToken)->getJson($this->logUrl.'?'.$this->logWindow.'&type=alpha&api_key_id='.$this->logKey->getKey().'&chat_id='.$this->logChat->getKey())
            ->assertOk()->assertJsonCount(1, 'data')->assertJsonPath('data.0.type', 'alpha');
        $this->withToken($this->logToken)->getJson($this->logUrl.'?'.$this->logWindow.'&types[]=alpha')
            ->assertOk()->assertJsonPath('meta.total', 2);
        $this->withToken($this->logToken)->getJson($this->logUrl.'?'.$this->logWindow.'&api_key_id='.$actorKey->getKey())
            ->assertOk()->assertJsonCount(1, 'data')->assertJsonPath('data.0.actor_api_key_id', $actorKey->getKey());
        $this->withToken($this->logToken)->getJson($this->logUrl.'?'.$this->logWindow)
            ->assertOk()->assertJsonPath('meta.total', 3);
    });

    it('filters the full dataset before pagination', function (): void {
        for ($sequence = 1; $sequence <= 3; $sequence++) {
            ($this->appendLog)($sequence, 'alpha');
        }
        for ($sequence = 4; $sequence <= 5; $sequence++) {
            ($this->appendLog)($sequence, 'beta');
        }
        for ($sequence = 6; $sequence <= 15; $sequence++) {
            ($this->appendLog)($sequence, 'gamma');
        }

        $response = $this->withToken($this->logToken)->getJson($this->logUrl.'?'.$this->logWindow.'&'.logFilterQuery([
            'types' => ['alpha', 'beta'],
            'per_page' => 2,
            'page' => 2,
        ]))->assertOk()->assertJsonPath('meta.total', 5)->assertJsonPath('meta.last_page', 3)->assertJsonCount(2, 'data');

        expect(array_diff(array_column($response->json('data'), 'type'), ['alpha', 'beta']))->toBe([]);
    });

    it('applies the UTC window boundaries before array filters', function (): void {
        ($this->appendLog)(1, 'boundary', '2026-10-09T23:59:59+00:00');
        ($this->appendLog)(2, 'boundary', '2026-10-10T00:00:00+00:00');
        ($this->appendLog)(3, 'boundary', '2026-10-11T23:59:59+00:00');
        ($this->appendLog)(4, 'boundary', '2026-10-12T00:00:00+00:00');
        ($this->appendLog)(5, 'boundary', '2026-10-12T01:00:00+02:00');

        $this->withToken($this->logToken)->getJson($this->logUrl.'?'.$this->logWindow.'&types[]=boundary')
            ->assertOk()->assertJsonPath('meta.total', 3);
    });

    it('accepts the maximum of fifty distinct type filters', function (): void {
        $types = array_map(fn (int $index): string => 'type.'.$index, range(0, 49));

        $this->withToken($this->logToken)->getJson($this->logUrl.'?'.$this->logWindow.'&'.logFilterQuery(['types' => $types]))
            ->assertOk()->assertJsonPath('meta.total', 0);
    });

    it('rejects malformed arrays, duplicates, overlimits and scalar conflicts', function (string $query): void {
        $this->withToken($this->logToken)->getJson($this->logUrl.'?'.$this->logWindow.'&'.$query)->assertStatus(422);
    })->with([
        'scalar types' => 'types=alpha',
        'associative types' => 'types[first]=alpha',
        'empty type item' => 'types[]=',
        'nested type item' => 'types[0][]=alpha',
        'duplicate types' => 'types[]=alpha&types[]=alpha',
        'over fifty types' => logFilterQuery(['types' => array_map(fn (int $index): string => 'type.'.$index, range(0, 50))]),
        'oversized type item' => 'types[]='.str_repeat('a', 81),
        'scalar and array type' => 'type=alpha&types[]=beta',
        'scalar workspace ids' => 'workspace_ids=wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'associative workspace ids' => 'workspace_ids[first]=wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'empty workspace item' => 'workspace_ids[]=',
        'nested workspace item' => 'workspace_ids[0][]=wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'duplicate workspace ids' => 'workspace_ids[]=wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV&workspace_ids[]=wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'over fifty workspaces' => logFilterQuery(['workspace_ids' => array_map(fn (int $index): string => 'wsp_'.$index, range(0, 50))]),
        'oversized workspace item' => 'workspace_ids[]='.str_repeat('w', 31),
        'scalar api key ids' => 'api_key_ids=key_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'associative api key ids' => 'api_key_ids[first]=key_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'empty api key item' => 'api_key_ids[]=',
        'nested api key item' => 'api_key_ids[0][]=key_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'duplicate api key ids' => 'api_key_ids[]=key_01ARZ3NDEKTSV4RRFFQ69G5FAV&api_key_ids[]=key_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'over fifty api keys' => logFilterQuery(['api_key_ids' => array_map(fn (int $index): string => 'key_'.$index, range(0, 50))]),
        'oversized api key item' => 'api_key_ids[]='.str_repeat('k', 31),
        'scalar and array api key' => 'api_key_id=key_01ARZ3NDEKTSV4RRFFQ69G5FAV&api_key_ids[]=key_01ARZ3NDEKTSV4RRFFQ69G5FAV',
    ]);

    it('prohibits every filter array on analytics', function (string $query): void {
        $this->withToken($this->logToken)->getJson($this->logUrl.'?view=analytics&'.$this->logWindow.'&'.$query)->assertStatus(422);
    })->with([
        'types' => 'types[]=alpha',
        'workspaces' => 'workspace_ids[]=wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'api keys' => 'api_key_ids[]=key_01ARZ3NDEKTSV4RRFFQ69G5FAV',
    ]);

    it('prohibits type, keys, chats, arrays and pagination on the filters catalog', function (string $query): void {
        $this->withToken($this->logToken)->getJson($this->logUrl.'?view=filters&'.$this->logWindow.'&'.$query)->assertStatus(422);
    })->with([
        'type' => 'type=alpha',
        'empty type' => 'type=',
        'api key' => 'api_key_id=key_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'empty api key' => 'api_key_id=',
        'chat' => 'chat_id=cht_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'empty chat' => 'chat_id=',
        'page' => 'page=1',
        'per page' => 'per_page=5',
        'types' => 'types[]=alpha',
        'workspaces' => 'workspace_ids[]=wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        'api keys' => 'api_key_ids[]=key_01ARZ3NDEKTSV4RRFFQ69G5FAV',
    ]);

    it('lists every distinct sorted event type of the project and UTC window without extra data', function (): void {
        $expected = [];
        $rows = [];

        for ($index = 0; $index < 75; $index++) {
            $type = 'catalog.'.str_pad((string) $index, 2, '0', STR_PAD_LEFT);
            $expected[] = $type;
            $rows[] = logEventRow($this->logProject, $this->logWorkspace, $this->logChat, $this->logKey, $index + 1, $type, '2026-10-10T12:00:00+00:00', null, ['secret' => 'sentinel-secret-content']);
            $rows[] = logEventRow($this->logProject, $this->logWorkspace, $this->logChat, $this->logKey, $index + 1000, $type, '2026-10-11T01:00:00+02:00');
        }

        $rows[] = logEventRow($this->logProject, $this->logWorkspace, $this->logChat, $this->logKey, 2000, 'catalog.before', '2026-10-09T23:59:59+00:00');
        $rows[] = logEventRow($this->logProject, $this->logWorkspace, $this->logChat, $this->logKey, 2001, 'catalog.after', '2026-10-12T00:00:00+00:00');

        $foreignProject = $this->createProject($this->createCompany());
        [$foreignKey] = $this->projectKey($foreignProject);
        [$foreignWorkspace, , $foreignChat] = $this->conversation($foreignProject);
        $rows[] = logEventRow($foreignProject, $foreignWorkspace, $foreignChat, $foreignKey, 1, 'catalog.foreign', '2026-10-10T12:00:00+00:00');

        DB::table('chat_events')->insert($rows);
        sort($expected, SORT_STRING);

        $response = $this->withToken($this->logToken)->getJson($this->logUrl.'?view=filters&'.$this->logWindow)->assertOk();

        expect($response->json())->toBe(['data' => ['types' => $expected]])
            ->and($response->getContent())->not->toContain('sentinel-secret-content', $this->logKey->getKey(), $this->logWorkspace->getKey(), 'private-agent-name');
    });

    it('returns an empty catalog for a project without events in the window', function (): void {
        $this->withToken($this->logToken)->getJson($this->logUrl.'?view=filters&'.$this->logWindow)
            ->assertOk()->assertExactJson(['data' => ['types' => []]]);
    });

    it('enforces the hard ninety-day catalog window even when the configured limit is higher', function (): void {
        config(['envai.reporting.max_days' => 365]);
        $url = $this->logUrl.'?view=filters&from=2026-01-01&to=';

        $this->withToken($this->logToken)->getJson($url.'2026-03-31')->assertOk();
        $this->withToken($this->logToken)->getJson($url.'2026-04-01')->assertStatus(422);
        $this->withToken($this->logToken)->getJson($url.'2025-12-31')->assertStatus(422);
        $this->withToken($this->logToken)->getJson($this->logUrl.'?view=filters&from=2026-10-11&to=2026-10-10')->assertStatus(422);
    });

    it('fails closed above one thousand types and for event types that cannot be filtered', function (): void {
        $rows = [];
        for ($sequence = 1; $sequence <= 1001; $sequence++) {
            $rows[] = logEventRow($this->logProject, $this->logWorkspace, $this->logChat, $this->logKey, $sequence, 'catalog.'.str_pad((string) $sequence, 4, '0', STR_PAD_LEFT));
        }
        DB::table('chat_events')->insert($rows);

        $this->withToken($this->logToken)->getJson($this->logUrl.'?view=filters&'.$this->logWindow)
            ->assertStatus(422)->assertJsonMissingPath('data.types');

        foreach (['', str_repeat('a', 81), '   '] as $invalidType) {
            $project = $this->createProject($this->logProject->company);
            [$key, $token] = $this->projectKey($project);
            [$workspace, , $chat] = $this->conversation($project);
            insertLogEvent($project, $workspace, $chat, $key, 1, $invalidType);

            $this->app['auth']->forgetGuards();
            $this->withToken($token)->getJson('/api/v1/projects/'.$project->getKey().'/logs?view=filters&'.$this->logWindow)
                ->assertStatus(422)->assertJsonMissingPath('data.types');
        }
    });

    it('fails the whole catalog response when the bounded query errors', function (): void {
        $shouldFail = true;
        $attempts = 0;

        DB::connection()->beforeExecuting(function (string $sql, array $bindings) use (&$shouldFail, &$attempts): void {
            if ($shouldFail && str_contains($sql, 'distinct "type"')) {
                $attempts++;

                throw new QueryException('pgsql', $sql, $bindings, new PDOException('canceling statement due to statement timeout'));
            }
        });

        $response = $this->withToken($this->logToken)->getJson($this->logUrl.'?view=filters&'.$this->logWindow);
        $shouldFail = false;

        $response->assertStatus(500)->assertJsonMissingPath('data')->assertJsonMissingPath('data.types');

        expect($attempts)->toBe(1);
    });

    it('lets project keys and assigned humans read the catalog while isolating other projects', function (): void {
        ($this->appendLog)(1, 'catalog.event');

        $this->withToken($this->logToken)->getJson($this->logUrl.'?view=filters&'.$this->logWindow)
            ->assertOk()->assertJsonPath('data.types', ['catalog.event']);

        $otherProject = $this->createProject($this->logProject->company);
        [, $otherToken] = $this->projectKey($otherProject);

        $this->app['auth']->forgetGuards();
        $this->withToken($otherToken)
            ->withHeader('X-Envai-Project-Id', $this->logProject->getKey())
            ->getJson($this->logUrl.'?view=filters&'.$this->logWindow)
            ->assertForbidden();

        $this->flushHeaders();
        $this->app['auth']->forgetGuards();
        $user = $this->companyUser($this->logProject->company);
        $this->assignProject($this->logProject, $user);
        $this->actingAs($user, 'web')->getJson($this->logUrl.'?view=filters&'.$this->logWindow)
            ->assertOk()->assertJsonPath('data.types', ['catalog.event']);

        $this->flushHeaders();
        $this->app['auth']->forgetGuards();
        $unassigned = $this->companyUser($this->logProject->company);
        $this->actingAs($unassigned, 'web')->getJson($this->logUrl.'?view=filters&'.$this->logWindow)->assertNotFound();

        $this->flushHeaders();
        $this->app['auth']->forgetGuards();
        $this->getJson($this->logUrl.'?view=filters&'.$this->logWindow)->assertUnauthorized();
    });
});
