<?php

declare(strict_types=1);

use App\Models\Chat;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class);

describe('Chat compaction threshold', function (): void {
    it('sets only this chat, returns the value on read, preserves it on title update and supports null reset', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [, $token] = $this->projectKey($project);
        [$workspace, $team, $existing] = $this->conversation($project);
        $url = '/api/v1/workspaces/'.$workspace->getKey().'/chats';

        $this->withToken($token)->getJson($url.'/'.$existing->getKey())
            ->assertOk()->assertJsonPath('data.compaction_threshold', null);
        $this->withToken($token)->postJson($url, ['team_id' => $team->getKey(), 'compaction_threshold' => null])
            ->assertCreated()->assertJsonPath('data.compaction_threshold', null);
        $id = $this->withToken($token)->postJson($url, [
            'team_id' => $team->getKey(),
            'compaction_threshold' => 0.95,
        ])->assertCreated()->assertJsonPath('data.compaction_threshold', 0.95)->json('data.id');
        $this->withToken($token)->getJson($url.'/'.$id)
            ->assertOk()->assertJsonPath('data.compaction_threshold', 0.95);
        expect(Chat::query()->findOrFail($id)->compaction_threshold)->toBe(0.95)
            ->and($existing->fresh()->compaction_threshold)->toBeNull();

        $this->withToken($token)->putJson($url.'/'.$id, ['title' => 'Keep settings'])
            ->assertOk()->assertJsonPath('data.compaction_threshold', 0.95)
            ->assertJsonPath('data.title', 'Keep settings');
        $this->withToken($token)->putJson($url.'/'.$id, ['compaction_threshold' => 1])
            ->assertOk()->assertJsonPath('data.compaction_threshold', 1)
            ->assertJsonPath('data.title', 'Keep settings');
        $this->withToken($token)->putJson($url.'/'.$id, ['compaction_threshold' => null])
            ->assertOk()->assertJsonPath('data.compaction_threshold', null);
        expect(Chat::query()->findOrFail($id)->compaction_threshold)->toBeNull();

        $this->withToken($token)->getJson($url)
            ->assertOk()->assertJsonFragment(['id' => $id, 'compaction_threshold' => null]);
    });

    it('rejects invalid numeric or nonnumeric overrides at creation and update', function (mixed $value): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [, $token] = $this->projectKey($project);
        [$workspace, $team, $chat] = $this->conversation($project);
        $url = '/api/v1/workspaces/'.$workspace->getKey().'/chats';

        $this->withToken($token)->postJson($url, ['team_id' => $team->getKey(), 'compaction_threshold' => $value])
            ->assertUnprocessable()->assertJsonValidationErrors('compaction_threshold', 'error.details');
        $this->withToken($token)->putJson($url.'/'.$chat->getKey(), ['compaction_threshold' => $value])
            ->assertUnprocessable()->assertJsonValidationErrors('compaction_threshold', 'error.details');
        expect($chat->fresh()->compaction_threshold)->toBeNull();
    })->with([
        'zero' => [0],
        'negative' => [-0.01],
        'above one' => [1.01],
        'string' => ['0.95'],
        'boolean' => [true],
        'array' => [[0.95]],
    ]);

    it('enforces finite positive thresholds at the database boundary', function (mixed $value): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [, , $chat] = $this->conversation($project);

        expect(fn () => DB::transaction(fn () => DB::table('chats')->where('id', $chat->getKey())->update([
            'compaction_threshold' => $value,
        ])))->toThrow(QueryException::class);
        expect($chat->fresh()->compaction_threshold)->toBeNull();
    })->with([
        'zero' => [0],
        'negative' => [-1],
        'above one' => [1.5],
        'not a number' => ['NaN'],
        'positive infinity' => ['Infinity'],
        'negative infinity' => ['-Infinity'],
    ]);
});
