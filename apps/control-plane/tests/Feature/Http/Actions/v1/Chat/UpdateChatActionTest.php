<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Services\Audit\AuditLogger;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class);

describe('Update Chat endpoint', function (): void {
    it('updates only the title with a project key and records the actor key', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [$key, $token] = $this->projectKey($project);
        [$workspace, , $chat] = $this->conversation($project);

        $this->withToken($token)
            ->putJson('/api/v1/workspaces/'.$workspace->getKey().'/chats/'.$chat->getKey(), ['title' => 'Renamed conversation'])
            ->assertOk()
            ->assertJsonPath('data.title', 'Renamed conversation')
            ->assertJsonPath('data.team_id', $chat->team_id);

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_CHAT_UPDATED)->sole();

        expect($chat->fresh()->title)->toBe('Renamed conversation')
            ->and($chat->fresh()->team_id)->toBe($chat->team_id)
            ->and($event->actor_type)->toBe(AuditLogger::ACTOR_API_KEY)
            ->and($event->actor_id)->toBe($key->getKey())
            ->and($event->target_id)->toBe($chat->getKey());
    });

    it('lets an assigned company user rename a chat', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $user = $this->companyUser($company);
        $this->assignProject($project, $user);
        [$workspace, , $chat] = $this->conversation($project);

        $this->actingAs($user)
            ->putJson('/api/v1/workspaces/'.$workspace->getKey().'/chats/'.$chat->getKey(), ['title' => 'By human'])
            ->assertOk();

        expect($chat->fresh()->title)->toBe('By human');
    });

    it('rejects immutable parent fields and invalid titles', function (array $payload): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [, $token] = $this->projectKey($project);
        [$workspace, $team, $chat] = $this->conversation($project);

        $this->withToken($token)
            ->putJson('/api/v1/workspaces/'.$workspace->getKey().'/chats/'.$chat->getKey(), $payload)
            ->assertStatus(422);

        expect($chat->fresh()->team_id)->toBe($team->getKey());
    })->with([
        'team' => [['team_id' => 'team_01ARZ3NDEKTSV4RRFFQ69G5FAV']],
        'workspace' => [['workspace_id' => 'wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV']],
        'project' => [['project_id' => 'prj_01ARZ3NDEKTSV4RRFFQ69G5FAV']],
        'creator' => [['created_by_user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV']],
        'long title' => [['title' => str_repeat('a', 256)]],
    ]);

    it('hides a chat from another project and a deleted chat from the same project', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $other = $this->createProject($company);
        [, $token] = $this->projectKey($project);
        [, $otherToken] = $this->projectKey($other);
        [$workspace, , $chat] = $this->conversation($project);

        $this->withToken($otherToken)
            ->putJson('/api/v1/workspaces/'.$workspace->getKey().'/chats/'.$chat->getKey(), ['title' => 'Nope'])
            ->assertNotFound();

        $chat->delete();

        $this->withToken($token)
            ->putJson('/api/v1/workspaces/'.$workspace->getKey().'/chats/'.$chat->getKey(), ['title' => 'Nope'])
            ->assertNotFound();
    });
});
