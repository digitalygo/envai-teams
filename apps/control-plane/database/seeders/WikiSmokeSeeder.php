<?php

declare(strict_types=1);

namespace Database\Seeders;

use App\Enums\PrincipalKind;
use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\FileConversionJob;
use App\Models\Project;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use App\Services\Wiki\OperationService;
use App\Services\Wiki\SourceUploadService;
use Illuminate\Database\Seeder;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Str;
use RuntimeException;

final class WikiSmokeSeeder extends Seeder
{
    public array $state = [];

    public function run(): void
    {
        if (! app()->environment('testing') || getenv('WIKI_SMOKE_DISPOSABLE_DATABASES') !== '1') {
            throw new RuntimeException('Only explicitly disposable testing databases are permitted.');
        }

        $statePath = getenv('WIKI_SMOKE_STATE');
        if (! is_string($statePath) || $statePath === '') {
            throw new RuntimeException('WIKI_SMOKE_STATE is required.');
        }

        Queue::fake();
        $this->state = $this->seed();
        $this->writeState($statePath);
    }

    private function seed(): array
    {
        $user = User::factory()->create();
        $company = Company::factory()->create(['created_by_user_id' => $user->id]);
        CompanyMembership::query()->create([
            'company_id' => $company->id,
            'user_id' => $user->id,
            'role' => 'admin',
        ]);
        $project = Project::factory()->create(['company_id' => $company->id]);
        $apiKey = ApiKey::factory()->create(['project_id' => $project->id, 'created_by_user_id' => $user->id]);
        $workspace = Workspace::factory()->create(['project_id' => $project->id, 'created_by_user_id' => $user->id]);
        $team = Team::factory()->create(['project_id' => $project->id]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->id,
            'project_id' => $project->id,
            'team_id' => $team->id,
            'created_by_user_id' => $user->id,
        ]);
        $context = $this->projectContext($project, $apiKey);

        $sources = [];
        foreach (['alpha' => "# Alpha\nAlpha fact: 17.\n", 'beta' => "# Beta\nBeta fact: 29.\n"] as $name => $content) {
            $temporary = tempnam(sys_get_temp_dir(), 'wiki-smoke-');
            file_put_contents($temporary, $content);
            try {
                $file = new UploadedFile($temporary, $name.'.md', 'text/markdown', null, true);
                $source = app(SourceUploadService::class)->accept($workspace, $file, 'smoke-'.$name, $context);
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

        $operation = app(OperationService::class)->accept($workspace, 'inbox', 'https://hooks.example.test/wiki', 'smoke-inbox', $context);

        return [
            'company_id' => (string) $company->getKey(),
            'project_id' => (string) $project->getKey(),
            'api_key_id' => (string) $apiKey->getKey(),
            'user_id' => (string) $user->getKey(),
            'workspace_id' => (string) $workspace->getKey(),
            'team_id' => (string) $team->getKey(),
            'chat_id' => (string) $chat->getKey(),
            'operation_id' => (string) $operation->getKey(),
            'turn_id' => 'turn_'.Str::ulid(),
            'sources' => $sources,
        ];
    }

    private function projectContext(Project $project, ApiKey $apiKey): ProjectContext
    {
        $context = app(ProjectContext::class);
        $context->initialize(PrincipalKind::ProjectKey, (string) $project->getKey(), (string) $apiKey->getKey(), null);

        return $context;
    }

    private function writeState(string $path): void
    {
        $directory = dirname($path);
        if (is_link($path) || ! is_dir($directory) || (fileperms($directory) & 0077) !== 0) {
            throw new RuntimeException('WIKI_SMOKE_STATE requires a private regular path.');
        }

        $encoded = json_encode($this->state, JSON_THROW_ON_ERROR);
        if (file_put_contents($path, $encoded, LOCK_EX) === false) {
            throw new RuntimeException('The smoke state file could not be written.');
        }
        chmod($path, 0600);
    }
}
