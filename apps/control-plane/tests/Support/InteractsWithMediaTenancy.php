<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Models\ApiKey;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\Project;
use App\Models\User;
use App\Services\Tenancy\ProjectContext;
use DateTimeInterface;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Str;

trait InteractsWithMediaTenancy
{
    use InteractsWithTenancy;

    protected Project $mediaProject;

    protected ApiKey $mediaApiKey;

    protected string $mediaToken;

    protected function prepareMediaProject(?User $creator = null): void
    {
        $this->mediaProject = Project::factory()->create();
        [$this->mediaApiKey, $this->mediaToken] = $this->projectKey($this->mediaProject, $creator);
        Auth::forgetGuards();
        $this->withToken($this->mediaToken);
    }

    protected function useMediaProjectKey(Project $project, ?User $creator = null): ApiKey
    {
        [$apiKey, $token] = $this->projectKey($project, $creator);
        $this->useMediaToken($token);

        return $apiKey;
    }

    protected function useMediaToken(string $token): void
    {
        Auth::forgetGuards();
        $this->withToken($token);
    }

    protected function newMediaGenerationRecord(
        ?User $actor = null,
        ?DateTimeInterface $expiresAt = null,
    ): ImageGenerationRequestRecord {
        $record = new ImageGenerationRequestRecord;
        $this->assignMediaGenerationScope($record, $actor, $expiresAt);

        return $record;
    }

    protected function createMediaUpload(array $attributes = []): ImageUploadRecord
    {
        $upload = new ImageUploadRecord;
        $upload->forceFill(array_merge([
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'created_by_user_id' => null,
            'disk' => 'local',
            'file_path' => 'uploads/'.(string) Str::uuid().'.png',
            'mime_type' => 'image/png',
            'size' => 1,
            'original_filename' => 'upload.png',
            'expires_at' => now()->addDay(),
            'status' => ImageUploadRecord::STATUS_READY,
        ], $attributes));
        $upload->save();

        return $upload;
    }

    protected function assignMediaGenerationScope(
        ImageGenerationRequestRecord $record,
        ?User $actor = null,
        ?DateTimeInterface $expiresAt = null,
    ): void {
        $deadline = $expiresAt === null
            ? now()->startOfSecond()->addHours(2)
            : Carbon::instance($expiresAt);
        $createdAt = $deadline->copy()->subHours(2);

        $record->project_id = (string) $this->mediaProject->getKey();
        $record->api_key_id = (string) $this->mediaApiKey->getKey();
        $record->created_by_user_id = $actor?->getKey();
        $record->created_at = $createdAt;
        $record->expires_at = $createdAt->copy()->addHours(2);
    }

    protected function mediaProjectContext(?ApiKey $apiKey = null, ?User $actor = null): ProjectContext
    {
        $apiKey ??= $this->mediaApiKey;

        return ProjectContext::forJob(
            (string) $apiKey->project_id,
            (string) $apiKey->getKey(),
            $actor === null ? null : (string) $actor->getKey(),
        );
    }
}
