<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\AiUsageScope;
use App\Models\Chat;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Models\Project;
use App\Models\User;
use App\Models\Workspace;
use App\Services\Auth\ApiKeyService;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemException;
use App\Services\Media\MediaObjectJournal;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Tests\TestCase;

pest()->extend(TestCase::class);

pest()->beforeEach(function (): void {
    $this->withHeaders(['X-Envai-Contract-Version' => '3']);
})->in('Feature/Http/Actions/v1/Wiki');

function cronWorkspaceFor(User $user): Workspace
{
    $company = Company::factory()->create(['created_by_user_id' => $user->getKey()]);
    CompanyMembership::factory()->create([
        'company_id' => $company->getKey(),
        'user_id' => $user->getKey(),
        'role' => CompanyRole::Admin,
    ]);
    $project = Project::factory()->create(['company_id' => $company->getKey()]);

    return Workspace::factory()->create(['project_id' => $project->getKey()]);
}

function cronRunningTurn(Workspace $workspace, Chat $chat, string $apiKeyId, string $turnId): array
{
    $existing = DB::table('execution_turn_journal')
        ->where('turn_id', $turnId)
        ->where('project_id', $workspace->project_id)
        ->where('api_key_id', $apiKeyId)
        ->where('workspace_id', $workspace->getKey())
        ->where('chat_id', $chat->getKey())
        ->where('status', 'running')
        ->first(['claim_token', 'fence']);

    if ($existing !== null) {
        return ['claim_token' => $existing->claim_token, 'fence' => (int) $existing->fence];
    }

    $claimToken = 'claim_'.Str::ulid();
    $fence = 1;
    $leaseExpiresAt = now()->addMinutes(2);

    AiUsageScope::query()->create([
        'project_id' => $workspace->project_id,
        'api_key_id' => $apiKeyId,
        'actor_user_id' => null,
        'workspace_id' => $workspace->getKey(),
        'chat_id' => $chat->getKey(),
        'origin_type' => 'turn',
        'origin_id' => $turnId,
        'status' => 'open',
    ]);

    DB::table('execution_turn_journal')->insert([
        'turn_id' => $turnId,
        'project_id' => $workspace->project_id,
        'api_key_id' => $apiKeyId,
        'actor_user_id' => null,
        'chat_id' => $chat->getKey(),
        'workspace_id' => $workspace->getKey(),
        'team_id' => $chat->team_id,
        'status' => 'running',
        'claim_token' => $claimToken,
        'fence' => $fence,
        'lease_expires_at' => $leaseExpiresAt,
        'started_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    return ['claim_token' => $claimToken, 'fence' => $fence];
}

function projectToken(Project $project, ?User $creator = null, string $name = 'Test key'): string
{
    [, $token] = app(ApiKeyService::class)->createForProject($project, $creator, $name, null, 'never');

    return $token;
}

function assignGenerationDeadline(ImageGenerationRequestRecord $record, ?DateTimeInterface $expiresAt = null): void
{
    $expiresAt ??= now()->addHours(2);
    $record->created_at = $expiresAt->copy()->subHours(2);
    $record->expires_at = $expiresAt;
}

function stagedUploadJournal(ImageUploadRecord $upload, array $overrides = []): MediaStorageObject
{
    return MediaStorageObject::query()->create(array_merge([
        'object_kind' => 'staged_upload',
        'scope_id' => (string) $upload->getKey(),
        'request_id' => null,
        'disk' => $upload->disk,
        'object_key' => $upload->file_path,
        'delete_state' => MediaObjectJournal::STATE_WRITTEN,
        'write_token' => null,
        'write_expires_at' => null,
        'written_at' => now(),
    ], $overrides));
}

function expectFakeFilesystemFailure(callable $callback): FakeFilesystemException
{
    try {
        $callback();
    } catch (FakeFilesystemException $e) {
        return $e;
    }

    throw new RuntimeException('Expected a FakeFilesystemException to be thrown.');
}

function validPngBase64(): string
{
    return 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg==';
}

function validJpegBase64(): string
{
    $img = imagecreatetruecolor(1, 1);
    imagefill($img, 0, 0, imagecolorallocate($img, 255, 0, 0));
    ob_start();
    imagejpeg($img);
    $binary = ob_get_clean();
    imagedestroy($img);

    return base64_encode((string) $binary);
}

function validGifBase64(): string
{
    $img = imagecreatetruecolor(1, 1);
    imagefill($img, 0, 0, imagecolorallocate($img, 0, 255, 0));
    ob_start();
    imagegif($img);
    $binary = ob_get_clean();
    imagedestroy($img);

    return base64_encode((string) $binary);
}
