<?php

declare(strict_types=1);

namespace App\Actions\v1\ChatAttachment;

use App\Http\Requests\v1\ChatAttachment\DownloadChatAttachmentRequest;
use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\Workspace;
use App\Services\ChatAttachments\AttachmentService;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpFoundation\StreamedResponse;

final class DownloadChatAttachmentAction
{
    use AsAction;

    public function handle(Collection $data, ChatAttachment $source): array
    {
        return app(AttachmentService::class)->read($source, $data['kind']);
    }

    public function asController(DownloadChatAttachmentRequest $request, Workspace $workspace, Chat $chat): StreamedResponse
    {
        $source = $request->attachment();
        $download = $this->handle(collect($request->validated()), $source);

        return response()->streamDownload(function () use ($download, $source): void {
            try {
                while (! feof($download['stream'])) {
                    abort_if($source->fresh()->withdrawn_at !== null, 404);
                    abort_if(! $source->newQuery()->whereKey($source->id)->where('project_id', $source->project_id)->whereHas('chat', fn ($query) => $query->where('project_id', $source->project_id)->whereHas('workspace', fn ($workspace) => $workspace->where('project_id', $source->project_id)->whereHas('project', fn ($project) => $project->whereNull('deleted_at')->whereHas('company', fn ($company) => $company->whereNull('deleted_at')))))->exists(), 404);
                    $bytes = fread($download['stream'], 65536);
                    if ($bytes === false) {
                        throw new \RuntimeException('attachment_read_failed');
                    }
                    echo $bytes;
                }
            } finally {
                fclose($download['stream']);
            }
        }, $request->validated('kind') === 'original' ? $source->original_name : $source->id.'.md', ['Content-Type' => $request->validated('kind') === 'original' ? $source->mime_type : 'text/markdown; charset=utf-8', 'Content-Length' => (string) $download['bytes'], 'Cache-Control' => 'private, no-store', 'X-Content-Type-Options' => 'nosniff', 'Content-Security-Policy' => "default-src 'none'; sandbox"]);
    }
}
