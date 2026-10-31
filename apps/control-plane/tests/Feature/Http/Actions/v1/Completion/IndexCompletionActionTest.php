<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\Completion;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Support\Carbon;

describe('Index Completion endpoint', function (): void {
    it('lists only the completions of the requested chat', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);
        $otherChat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);
        $completion = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'user_id' => $user->getKey(),
            'started_at' => '2026-08-18 10:00:00',
        ]);
        Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $otherChat->getKey(),
            'user_id' => $user->getKey(),
            'started_at' => '2026-08-18 09:00:00',
        ]);

        $response = $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions");

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $completion->getKey())
            ->assertJsonPath('data.0.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.0.chat_id', $chat->getKey())
            ->assertJsonPath('data.0.user_id', $user->getKey());
    });

    it('selects numeric pages while preserving pagination defaults', function (string $version): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);
        $records = collect(range(1, 3))->map(fn (int $day) => Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'user_id' => $user->getKey(),
            'started_at' => "2026-08-0{$day} 10:00:00",
        ]));
        $url = "/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions";
        $this->actingAs($user)->withHeader('X-Envai-Contract-Version', $version);

        $this->getJson($url)
            ->assertOk()
            ->assertJsonCount(3, 'data')
            ->assertJsonPath('meta.current_page', 1)
            ->assertJsonPath('meta.per_page', 15);

        foreach (['', '&page=1', '&page=0', '&page=-1', '&page=invalid'] as $selector) {
            $this->getJson($url.'?per_page=2'.$selector)
                ->assertOk()
                ->assertJsonPath('meta.current_page', 1)
                ->assertJsonPath('data.0.id', $records[2]->getKey())
                ->assertJsonPath('data.1.id', $records[1]->getKey());
        }

        $this->getJson($url.'?per_page=2&page=2')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $records[0]->getKey())
            ->assertJsonPath('meta.current_page', 2)
            ->assertJsonPath('meta.per_page', 2)
            ->assertJsonPath('meta.last_page', 2)
            ->assertJsonPath('meta.total', 3);

        $this->getJson($url.'?per_page=2&page=3')
            ->assertOk()
            ->assertJsonCount(0, 'data')
            ->assertJsonPath('meta.current_page', 3)
            ->assertJsonPath('meta.total', 3);
    })->with(['2', '3']);

    it('isolates completions across users and workspaces', function (): void {
        $user = User::factory()->create();
        $otherUser = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['user_id' => $otherUser->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);
        $otherChat = Chat::factory()->create([
            'workspace_id' => $otherWorkspace->getKey(),
            'user_id' => $otherUser->getKey(),
        ]);
        $completion = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'user_id' => $user->getKey(),
            'started_at' => '2026-08-18 10:00:00',
        ]);
        Completion::factory()->create([
            'workspace_id' => $otherWorkspace->getKey(),
            'chat_id' => $otherChat->getKey(),
            'user_id' => $otherUser->getKey(),
            'started_at' => '2026-08-18 09:00:00',
        ]);

        $response = $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions");

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $completion->getKey());
    });

    it('returns completions ordered by started_at desc and id asc with pagination meta', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);
        $first = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'user_id' => $user->getKey(),
            'started_at' => '2026-08-18 08:00:00',
        ]);
        $second = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'user_id' => $user->getKey(),
            'started_at' => '2026-08-18 09:00:00',
        ]);
        $third = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'user_id' => $user->getKey(),
            'started_at' => '2026-08-18 10:00:00',
        ]);

        $response = $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions");

        $response
            ->assertOk()
            ->assertJsonPath('data.0.id', $third->getKey())
            ->assertJsonPath('data.1.id', $second->getKey())
            ->assertJsonPath('data.2.id', $first->getKey())
            ->assertJsonPath('meta.total', 3)
            ->assertJsonPath('meta.per_page', 15)
            ->assertJsonPath('meta.current_page', 1);
    });

    it('paginates with the requested per_page', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);

        foreach (range(1, 16) as $i) {
            Completion::factory()->create([
                'workspace_id' => $workspace->getKey(),
                'chat_id' => $chat->getKey(),
                'user_id' => $user->getKey(),
                'started_at' => Carbon::create(2026, 8, 1, 0, 0, 0, 'UTC')->addMinutes($i),
            ]);
        }

        $response = $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions?per_page=5");

        $response
            ->assertOk()
            ->assertJsonCount(5, 'data')
            ->assertJsonPath('meta.total', 16)
            ->assertJsonPath('meta.per_page', 5)
            ->assertJsonPath('meta.last_page', 4);
    });

    it('filters by status', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);
        $running = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'user_id' => $user->getKey(),
            'status' => 'running',
            'started_at' => '2026-08-18 10:00:00',
        ]);
        Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'user_id' => $user->getKey(),
            'status' => 'failed',
            'started_at' => '2026-08-18 09:00:00',
        ]);

        $response = $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions?status=running");

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $running->getKey());
    });

    it('rejects an unknown status filter', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);

        $response = $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions?status=bogus");

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('filters by model_orchestrator', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);
        $matching = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'user_id' => $user->getKey(),
            'model_orchestrator' => 'anthropic/claude-sonnet-4',
            'started_at' => '2026-08-18 10:00:00',
        ]);
        Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'user_id' => $user->getKey(),
            'model_orchestrator' => 'openai/gpt-4o',
            'started_at' => '2026-08-18 09:00:00',
        ]);

        $response = $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions?model_orchestrator=anthropic%2Fclaude-sonnet-4");

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $matching->getKey());
    });

    it('filters by started_at from and to', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);
        Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'user_id' => $user->getKey(),
            'started_at' => '2026-08-17 00:00:00',
        ]);
        $inRange = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'user_id' => $user->getKey(),
            'started_at' => '2026-08-18 12:00:00',
        ]);
        Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'user_id' => $user->getKey(),
            'started_at' => '2026-08-19 00:00:00',
        ]);

        $response = $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions?started_at[from]=2026-08-18T00%3A00%3A00Z&started_at[to]=2026-08-18T23%3A59%3A59Z");

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $inRange->getKey());
    });

    it('rejects a per_page outside the allowed range', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);

        $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions?per_page=101")
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions?per_page=0")
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('never exposes content-like fields in the payload', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);
        Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'user_id' => $user->getKey(),
        ]);

        $response = $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions");

        $keys = function (array $value) use (&$keys): array {
            $found = array_keys($value);

            foreach ($value as $item) {
                if (is_array($item)) {
                    $found = array_merge($found, $keys($item));
                }
            }

            return $found;
        };

        expect($keys($response->json()))
            ->not->toContain('content')
            ->not->toContain('messages')
            ->not->toContain('delta')
            ->not->toContain('tool_output');
    });

    it('returns 403 when the workspace is owned by another user', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $owner->getKey(),
        ]);

        $response = $this->actingAs($intruder)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions");

        $response
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'access_denied');
    });

    it('returns 404 for a non-existent workspace', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)
            ->getJson('/api/v1/workspaces/wsp_doesnotexist/chats/cht_doesnotexist/completions');

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);

        $response = $this->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}/completions");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
