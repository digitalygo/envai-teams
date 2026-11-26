<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Project;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\DB;

function fqcnMigrationFile(): string
{
    $files = glob(database_path('migrations/*_update_image_generation_fqcn_namespaces.php'));

    expect($files)->toHaveCount(1);

    return 'database/migrations/'.basename($files[0]);
}

function fqcnClearMigrationRecord(): void
{
    DB::table('migrations')
        ->where('migration', 'like', '%update_image_generation_fqcn_namespaces')
        ->delete();
}

function fqcnRunMigration(): void
{
    fqcnClearMigrationRecord();
    Artisan::call('migrate', ['--path' => fqcnMigrationFile()]);
}

function fqcnRollbackMigration(): void
{
    Artisan::call('migrate:rollback', ['--path' => fqcnMigrationFile()]);
}

function fqcnUniqueId(): string
{
    return 'fq_'.uniqid();
}

function fqcnRequest(): ImageGenerationRequestRecord
{
    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();
    $record = new ImageGenerationRequestRecord;
    $record->project_id = (string) $project->getKey();
    $record->api_key_id = (string) $apiKey->getKey();

    return $record;
}

describe('ImageGenerationFqcnNamespacesMigration', function (): void {
    it('rewrites provider_driver on image_generation_requests', function (): void {
        $rid = fqcnUniqueId();

        $record = fqcnRequest();
        $record->id = $rid;
        $record->provider_driver = 'App\\Services\\AI\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Replicate\\Images\\NanoBanana2';
        $record->save();

        fqcnRunMigration();

        $fresh = ImageGenerationRequestRecord::query()->find($rid);

        expect($fresh->provider_driver)->toBe('App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver');
        expect($fresh->model_driver)->toBe('App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2');

        $fresh->delete();
        fqcnClearMigrationRecord();
    });

    it('rewrites model_driver on image_generation_requests', function (): void {
        $rid = fqcnUniqueId();

        $record = fqcnRequest();
        $record->id = $rid;
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Fal\\Images\\NanoBanana2';
        $record->save();

        fqcnRunMigration();

        $fresh = ImageGenerationRequestRecord::query()->find($rid);

        expect($fresh->provider_driver)->toBe('App\\Services\\AI\\Providers\\Fal\\FalProviderDriver');
        expect($fresh->model_driver)->toBe('App\\Services\\AI\\Providers\\Fal\\Images\\NanoBanana2');

        $fresh->delete();
        fqcnClearMigrationRecord();
    });

    it('rewrites both columns on image_generation_attempts', function (): void {
        $rid = fqcnUniqueId();
        $aid = fqcnUniqueId();

        $req = fqcnRequest();
        $req->id = $rid;
        $req->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->id = $aid;
        $attempt->request_id = $rid;
        $attempt->provider_driver = 'App\\Services\\AI\\Vertex\\VertexProviderDriver';
        $attempt->model_driver = 'App\\Services\\AI\\Vertex\\Images\\NanoBananaPro';
        $attempt->save();

        fqcnRunMigration();

        $fresh = ImageGenerationAttemptRecord::query()->find($aid);

        expect($fresh->provider_driver)->toBe('App\\Services\\AI\\Providers\\Vertex\\VertexProviderDriver');
        expect($fresh->model_driver)->toBe('App\\Services\\AI\\Providers\\Vertex\\Images\\NanoBananaPro');

        $fresh->delete();
        $req->delete();
        fqcnClearMigrationRecord();
    });

    it('rewrites all seven provider prefixes across both tables and both columns', function (): void {
        $providers = [
            'BlackForestLabs' => 'BlackForestLabs\\BlackForestLabsProviderDriver',
            'BytePlus' => 'BytePlus\\BytePlusProviderDriver',
            'Fal' => 'Fal\\FalProviderDriver',
            'OpenAI' => 'OpenAI\\OpenAIProviderDriver',
            'Recraft' => 'Recraft\\RecraftProviderDriver',
            'Replicate' => 'Replicate\\ReplicateProviderDriver',
            'Vertex' => 'Vertex\\VertexProviderDriver',
        ];

        $recordIds = [];
        $attemptIds = [];
        $toDelete = [];

        foreach ($providers as $provider => $driverSuffix) {
            $rid = fqcnUniqueId();
            $aid = fqcnUniqueId();

            $record = fqcnRequest();
            $record->id = $rid;
            $record->provider_driver = "App\\Services\\AI\\{$driverSuffix}";
            $record->model_driver = "App\\Services\\AI\\{$provider}\\Images\\TestModel";
            $record->save();
            $recordIds[$provider] = $rid;
            $toDelete[] = $record;

            $attempt = new ImageGenerationAttemptRecord;
            $attempt->id = $aid;
            $attempt->request_id = $rid;
            $attempt->provider_driver = "App\\Services\\AI\\{$driverSuffix}";
            $attempt->model_driver = "App\\Services\\AI\\{$provider}\\Images\\TestModel";
            $attempt->save();
            $attemptIds[$provider] = $aid;
            $toDelete[] = $attempt;
        }

        fqcnRunMigration();

        foreach ($providers as $provider => $driverSuffix) {
            $record = ImageGenerationRequestRecord::query()->find($recordIds[$provider]);

            expect($record->provider_driver)->toBe("App\\Services\\AI\\Providers\\{$driverSuffix}");
            expect($record->model_driver)->toBe("App\\Services\\AI\\Providers\\{$provider}\\Images\\TestModel");

            $attempt = ImageGenerationAttemptRecord::query()->find($attemptIds[$provider]);

            expect($attempt->provider_driver)->toBe("App\\Services\\AI\\Providers\\{$driverSuffix}");
            expect($attempt->model_driver)->toBe("App\\Services\\AI\\Providers\\{$provider}\\Images\\TestModel");
        }

        foreach ($toDelete as $model) {
            $model->delete();
        }

        fqcnClearMigrationRecord();
    });

    it('preserves empty string values unchanged', function (): void {
        $rid = fqcnUniqueId();
        $aid = fqcnUniqueId();

        $record = fqcnRequest();
        $record->id = $rid;
        $record->provider_driver = '';
        $record->model_driver = '';
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->id = $aid;
        $attempt->request_id = $rid;
        $attempt->provider_driver = '';
        $attempt->model_driver = '';
        $attempt->save();

        fqcnRunMigration();

        $freshRecord = ImageGenerationRequestRecord::query()->find($rid);
        $freshAttempt = ImageGenerationAttemptRecord::query()->find($aid);

        expect($freshRecord->provider_driver)->toBe('');
        expect($freshRecord->model_driver)->toBe('');
        expect($freshAttempt->provider_driver)->toBe('');
        expect($freshAttempt->model_driver)->toBe('');

        $freshRecord->delete();
        $freshAttempt->delete();
        fqcnClearMigrationRecord();
    });

    it('preserves unrelated FQCN values unchanged', function (): void {
        $unrelated = 'App\\Services\\AI\\Lifecycle\\FallbackOrchestrator';
        $rid = fqcnUniqueId();
        $aid = fqcnUniqueId();

        $record = fqcnRequest();
        $record->id = $rid;
        $record->provider_driver = $unrelated;
        $record->model_driver = $unrelated;
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->id = $aid;
        $attempt->request_id = $rid;
        $attempt->provider_driver = $unrelated;
        $attempt->model_driver = $unrelated;
        $attempt->save();

        fqcnRunMigration();

        $freshRecord = ImageGenerationRequestRecord::query()->find($rid);
        $freshAttempt = ImageGenerationAttemptRecord::query()->find($aid);

        expect($freshRecord->provider_driver)->toBe($unrelated);
        expect($freshRecord->model_driver)->toBe($unrelated);
        expect($freshAttempt->provider_driver)->toBe($unrelated);
        expect($freshAttempt->model_driver)->toBe($unrelated);

        $freshRecord->delete();
        $freshAttempt->delete();
        fqcnClearMigrationRecord();
    });

    it('preserves already-new namespace values unchanged by up', function (): void {
        $newVal = 'App\\Services\\AI\\Providers\\Fal\\Images\\NanoBanana2';

        $record = fqcnRequest();
        $record->id = fqcnUniqueId();
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver';
        $record->model_driver = $newVal;
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->id = fqcnUniqueId();
        $attempt->request_id = $record->id;
        $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $attempt->model_driver = $newVal;
        $attempt->save();

        fqcnRunMigration();

        $freshRecord = ImageGenerationRequestRecord::query()->find($record->id);
        $freshAttempt = ImageGenerationAttemptRecord::query()->find($attempt->id);

        expect($freshRecord->provider_driver)->toBe('App\\Services\\AI\\Providers\\Fal\\FalProviderDriver');
        expect($freshRecord->model_driver)->toBe($newVal);
        expect($freshAttempt->provider_driver)->toBe('App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver');
        expect($freshAttempt->model_driver)->toBe($newVal);

        $freshRecord->delete();
        $freshAttempt->delete();
        fqcnClearMigrationRecord();
    });

    it('down reverses all seven provider prefixes back to original', function (): void {
        $providers = [
            'BlackForestLabs' => 'BlackForestLabs\\BlackForestLabsProviderDriver',
            'BytePlus' => 'BytePlus\\BytePlusProviderDriver',
            'Fal' => 'Fal\\FalProviderDriver',
            'OpenAI' => 'OpenAI\\OpenAIProviderDriver',
            'Recraft' => 'Recraft\\RecraftProviderDriver',
            'Replicate' => 'Replicate\\ReplicateProviderDriver',
            'Vertex' => 'Vertex\\VertexProviderDriver',
        ];

        $recordIds = [];
        $attemptIds = [];
        $toDelete = [];

        foreach ($providers as $provider => $driverSuffix) {
            $rid = fqcnUniqueId();
            $aid = fqcnUniqueId();

            $record = fqcnRequest();
            $record->id = $rid;
            $record->provider_driver = "App\\Services\\AI\\{$driverSuffix}";
            $record->model_driver = "App\\Services\\AI\\{$provider}\\Images\\TestModel";
            $record->save();
            $recordIds[$provider] = $rid;
            $toDelete[] = $record;

            $attempt = new ImageGenerationAttemptRecord;
            $attempt->id = $aid;
            $attempt->request_id = $rid;
            $attempt->provider_driver = "App\\Services\\AI\\{$driverSuffix}";
            $attempt->model_driver = "App\\Services\\AI\\{$provider}\\Images\\TestModel";
            $attempt->save();
            $attemptIds[$provider] = $aid;
            $toDelete[] = $attempt;
        }

        fqcnRunMigration();

        foreach ($providers as $provider => $driverSuffix) {
            $record = ImageGenerationRequestRecord::query()->find($recordIds[$provider]);

            expect($record->provider_driver)->toBe("App\\Services\\AI\\Providers\\{$driverSuffix}");
            expect($record->model_driver)->toBe("App\\Services\\AI\\Providers\\{$provider}\\Images\\TestModel");

            $attempt = ImageGenerationAttemptRecord::query()->find($attemptIds[$provider]);

            expect($attempt->provider_driver)->toBe("App\\Services\\AI\\Providers\\{$driverSuffix}");
            expect($attempt->model_driver)->toBe("App\\Services\\AI\\Providers\\{$provider}\\Images\\TestModel");
        }

        fqcnRollbackMigration();

        foreach ($providers as $provider => $driverSuffix) {
            $record = ImageGenerationRequestRecord::query()->find($recordIds[$provider]);

            expect($record->provider_driver)->toBe("App\\Services\\AI\\{$driverSuffix}");
            expect($record->model_driver)->toBe("App\\Services\\AI\\{$provider}\\Images\\TestModel");

            $attempt = ImageGenerationAttemptRecord::query()->find($attemptIds[$provider]);

            expect($attempt->provider_driver)->toBe("App\\Services\\AI\\{$driverSuffix}");
            expect($attempt->model_driver)->toBe("App\\Services\\AI\\{$provider}\\Images\\TestModel");
        }

        foreach ($toDelete as $model) {
            $model->delete();
        }
    });

    it('round-trips empty and unrelated values through up then down', function (): void {
        $unrelated = 'App\\Services\\AI\\Routing\\ImageRouter';
        $rid = fqcnUniqueId();
        $aid = fqcnUniqueId();

        $record = fqcnRequest();
        $record->id = $rid;
        $record->provider_driver = $unrelated;
        $record->model_driver = '';
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->id = $aid;
        $attempt->request_id = $rid;
        $attempt->provider_driver = '';
        $attempt->model_driver = $unrelated;
        $attempt->save();

        fqcnRunMigration();

        $afterUp = ImageGenerationRequestRecord::query()->find($rid);
        $afterUpAttempt = ImageGenerationAttemptRecord::query()->find($aid);

        expect($afterUp->provider_driver)->toBe($unrelated);
        expect($afterUp->model_driver)->toBe('');
        expect($afterUpAttempt->provider_driver)->toBe('');
        expect($afterUpAttempt->model_driver)->toBe($unrelated);

        fqcnRollbackMigration();

        $afterDown = ImageGenerationRequestRecord::query()->find($rid);
        $afterDownAttempt = ImageGenerationAttemptRecord::query()->find($aid);

        expect($afterDown->provider_driver)->toBe($unrelated);
        expect($afterDown->model_driver)->toBe('');
        expect($afterDownAttempt->provider_driver)->toBe('');
        expect($afterDownAttempt->model_driver)->toBe($unrelated);

        $afterDown->delete();
        $afterDownAttempt->delete();
    });
});
