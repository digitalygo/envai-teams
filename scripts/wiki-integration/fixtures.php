<?php

declare(strict_types=1);

use App\Console\Commands\RecoverWikiWork;
use App\Enums\PrincipalKind;
use App\Models\ApiKey;
use App\Models\Project;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use App\Services\Wiki\ArtifactService;
use App\Services\Wiki\OperationService;
use App\Services\Wiki\SourceStagingService;
use App\Services\Wiki\SourceUploadService;
use Database\Seeders\WikiSmokeSeeder;
use Illuminate\Contracts\Console\Kernel;
use Illuminate\Support\Facades\Storage;

$appPath = getenv('WIKI_SMOKE_APP_PATH');
$appPath = is_string($appPath) && $appPath !== ''
    ? $appPath
    : dirname(__DIR__, 2).'/apps/control-plane';
require $appPath.'/vendor/autoload.php';
$app = require $appPath.'/bootstrap/app.php';
$app->make(Kernel::class)->bootstrap();

if (! $app->environment('testing') || getenv('WIKI_SMOKE_DISPOSABLE_DATABASES') !== '1') {
    throw new RuntimeException('Only explicitly disposable testing databases are permitted.');
}
$statePath = getenv('WIKI_SMOKE_STATE');
if (! is_string($statePath) || $statePath === '') {
    throw new RuntimeException('WIKI_SMOKE_STATE is required.');
}
$command = $argv[1] ?? '';

if ($command === 'seed') {
    $seeder = new WikiSmokeSeeder;
    $seeder->run();
    echo $seeder->state['operation_id'];
    exit;
}

$state = json_decode(file_get_contents($statePath), true, 512, JSON_THROW_ON_ERROR);

if ($command === 'stage') {
    echo smokeStage($state);
    exit;
}

if ($command === 'references') {
    app(RecoverWikiWork::class)->handle(app(SourceUploadService::class), app(ArtifactService::class));
    exit;
}

if ($command === 'cleanup') {
    foreach (WikiSource::query()->where('workspace_id', $state['workspace_id'])->get() as $source) {
        Storage::disk($source->storage_disk)->delete($source->storage_key);
    }
    exit;
}

throw new RuntimeException('Unknown smoke command.');
function smokeProjectContext(Project $project, ApiKey $apiKey): ProjectContext
{
    $context = app(ProjectContext::class);
    $context->initialize(PrincipalKind::ProjectKey, (string) $project->getKey(), (string) $apiKey->getKey(), null);

    return $context;
}

function smokeStage(array $state): string
{
    $workspace = Workspace::query()->findOrFail($state['workspace_id']);
    app(SourceStagingService::class)->withdraw($workspace->id, $state['sources']['alpha']['file_id']);
    $project = Project::query()->findOrFail($state['project_id']);
    $apiKey = ApiKey::query()->findOrFail($state['api_key_id']);
    $context = smokeProjectContext($project, $apiKey);
    $operation = app(OperationService::class)->accept($workspace, 'sync', 'https://hooks.example.test/wiki', 'smoke-sync', $context);

    return (string) $operation->getKey();
}
