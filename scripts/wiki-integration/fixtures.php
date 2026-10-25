<?php

declare(strict_types=1);

use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\Chat;
use App\Models\FileConversionJob;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\Wiki\OperationService;
use App\Services\Wiki\SourceStagingService;
use App\Services\Wiki\SourceUploadService;
use Illuminate\Contracts\Console\Kernel;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;

require __DIR__.'/../../apps/control-plane/vendor/autoload.php';
$app = require __DIR__.'/../../apps/control-plane/bootstrap/app.php';
$app->make(Kernel::class)->bootstrap();
if (! $app->environment('testing') || getenv('WIKI_SMOKE_DISPOSABLE_DATABASES') !== '1') {
    throw new RuntimeException('Only explicitly disposable testing databases are permitted.');
}
Queue::fake();
$statePath = getenv('WIKI_SMOKE_STATE');
if (! is_string($statePath) || $statePath === '') {
    throw new RuntimeException('WIKI_SMOKE_STATE is required.');
}
$command = $argv[1] ?? '';
if ($command === 'seed') {
    $workspace = Workspace::factory()->create();
    $sources = [];
    foreach (['alpha' => "# Alpha\nAlpha fact: 17.\n", 'beta' => "# Beta\nBeta fact: 29.\n"] as $name => $content) {
        $temporary = tempnam(sys_get_temp_dir(), 'wiki-smoke-');
        file_put_contents($temporary, $content);
        try {
            $file = new UploadedFile($temporary, $name.'.md', 'text/markdown', null, true);
            $source = app(SourceUploadService::class)->accept($workspace, $file, 'smoke-'.$name);
            if ($source->conversion_status !== 'queued') {
                throw new RuntimeException('Upload was not accepted before conversion.');
            }
            $job = FileConversionJob::query()->where('file_id', $source->id)->firstOrFail();
            app()->call([new ConvertWikiSource($job->id), 'handle']);
            $source->refresh();
            if ($source->conversion_status !== 'completed' || $source->lifecycle !== 'inbox') {
                throw new RuntimeException('Native conversion did not produce an inbox source: '.json_encode($job->fresh()->toArray()));
            }
            $sources[$name] = ['file_id' => $source->id, 'handle' => $source->ffs_handle, 'raw_path' => $source->canonical_raw_path, 'content' => $content];
        } finally {
            unlink($temporary);
        }
    }
    $operation = app(OperationService::class)->accept($workspace, 'inbox', 'https://hooks.example.test/wiki', 'smoke-inbox');
    $chat = Chat::factory()->create(['user_id' => $workspace->user_id, 'workspace_id' => $workspace->id]);
    $turn = 'turn_'.Str::ulid();
    $state = ['workspace_id' => $workspace->id, 'user_id' => $workspace->user_id, 'operation_id' => $operation->id, 'chat_id' => $chat->id, 'team_id' => $chat->team_id, 'turn_id' => $turn, 'sources' => $sources];
    file_put_contents($statePath, json_encode($state, JSON_THROW_ON_ERROR));
    echo $operation->id;
    exit;
}
$state = json_decode(file_get_contents($statePath), true, flags: JSON_THROW_ON_ERROR);
$workspace = Workspace::query()->findOrFail($state['workspace_id']);
if ($command === 'stage') {
    $source = app(SourceStagingService::class)->withdraw($workspace->id, $state['sources']['alpha']['file_id']);
    $operation = app(OperationService::class)->accept($workspace, 'sync', 'https://hooks.example.test/wiki', 'smoke-sync');
    echo $operation->id;
} elseif ($command === 'references') {
    app(\App\Console\Commands\RecoverWikiWork::class)->handle(app(SourceUploadService::class), app(\App\Services\Wiki\ArtifactService::class));
} elseif ($command === 'cleanup') {
    foreach (WikiSource::query()->where('workspace_id', $workspace->id)->get() as $source) {
        Storage::disk($source->storage_disk)->delete($source->storage_key);
    }
} else {
    throw new RuntimeException('Unknown smoke command.');
}
