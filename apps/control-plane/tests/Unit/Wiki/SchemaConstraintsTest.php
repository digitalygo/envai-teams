<?php

declare(strict_types=1);

use App\Models\WikiClassification;
use App\Models\Workspace;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Tests\Support\WikiFixtures;

it('enforces source lifecycle owner retention and exclusive active workspace operations in PostgreSQL', function (): void {
    expect(DB::getDriverName())->toBe('pgsql');
    $workspace = Workspace::factory()->create();
    $source = WikiFixtures::source($workspace);
    expect(fn () => DB::transaction(fn () => DB::table('wiki_sources')->where('id', $source->id)->update(['lifecycle' => 'resurrected'])))->toThrow(QueryException::class);
    expect(fn () => DB::transaction(fn () => DB::table('workspaces')->where('id', $workspace->id)->delete()))->toThrow(QueryException::class);
    WikiFixtures::operation($workspace);
    expect(fn () => DB::transaction(fn () => WikiFixtures::operation($workspace)))->toThrow(QueryException::class);
    expect($source->fresh()->lifecycle)->toBe('inbox');
    expect((new WikiClassification)->is_new_category)->toBeFalse();
});

it('adds the nullable per-file source summary checkpoint column', function (): void {
    expect(Schema::hasColumn('wiki_operation_files', 'source_summary'))->toBeTrue();
    $workspace = Workspace::factory()->create();
    $source = WikiFixtures::source($workspace);
    $operation = WikiFixtures::operation($workspace);
    $assignment = WikiFixtures::assign($operation, $source);
    expect($assignment->fresh()->source_summary)->toBeNull();
    $assignment->update(['source_summary' => ['status' => 'submitting']]);
    expect($assignment->fresh()->source_summary)->toBe(['status' => 'submitting']);
});

it('adds nullable text report messages with a 2000-character schema bound', function (): void {
    expect(Schema::hasColumn('wiki_operation_files', 'error_message'))->toBeTrue();

    $column = DB::selectOne("SELECT data_type, is_nullable FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'wiki_operation_files' AND column_name = 'error_message'");
    $constraint = DB::selectOne("SELECT pg_get_constraintdef(oid) AS definition FROM pg_constraint WHERE conname = 'wiki_operation_files_error_message_length_check'");

    expect($column?->data_type)->toBe('text')
        ->and($column?->is_nullable)->toBe('YES')
        ->and($constraint?->definition)->toContain('char_length(error_message) <= 2000');

    $workspace = Workspace::factory()->create();
    $source = WikiFixtures::source($workspace);
    $operation = WikiFixtures::operation($workspace);
    $assignment = WikiFixtures::assign($operation, $source);
    expect($assignment->fresh()->error_message)->toBeNull();

    $message = str_repeat('é', 2000);
    $assignment->update(['error_message' => $message]);
    expect($assignment->fresh()->error_message)->toBe($message);
});

it('round trips only the report message column on the synthetic testing database', function (): void {
    expect(app()->environment())->toBe('testing')
        ->and(DB::getDriverName())->toBe('pgsql')
        ->and(DB::connection()->getDatabaseName())->toBe('testing');

    $workspace = Workspace::factory()->create();
    $source = WikiFixtures::source($workspace);
    $operation = WikiFixtures::operation($workspace);
    $assignment = WikiFixtures::assign($operation, $source);
    $assignment->update([
        'status' => 'failed',
        'error_code' => 'managed_inbox_reported_problem',
        'source_summary' => ['status' => 'submitting'],
        'error_message' => 'Removed by the test rollback.',
    ]);

    $migration = require database_path('migrations/2026_10_25_000001_add_error_message_to_wiki_operation_files.php');
    $outerTransactionLevel = DB::transactionLevel();
    expect($outerTransactionLevel)->toBeGreaterThan(0);
    $preservedColumns = array_values(array_diff(Schema::getColumnListing('wiki_operation_files'), ['error_message']));
    $assignmentBeforeRollback = (array) DB::table('wiki_operation_files')->where('id', $assignment->id)->first($preservedColumns);

    $migration->down();

    expect(DB::transactionLevel())->toBe($outerTransactionLevel)
        ->and(Schema::hasColumn('wiki_operation_files', 'error_message'))->toBeFalse()
        ->and(Schema::getColumnListing('wiki_operation_files'))->toBe($preservedColumns)
        ->and((array) DB::table('wiki_operation_files')->where('id', $assignment->id)->first($preservedColumns))->toBe($assignmentBeforeRollback);

    $migration->up();

    $constraint = DB::selectOne("SELECT pg_get_constraintdef(oid) AS definition FROM pg_constraint WHERE conname = 'wiki_operation_files_error_message_length_check' AND conrelid = 'wiki_operation_files'::regclass");
    $assignmentAfterRoundTrip = (array) DB::table('wiki_operation_files')->where('id', $assignment->id)->first($preservedColumns);

    expect(DB::transactionLevel())->toBe($outerTransactionLevel)
        ->and(Schema::hasColumn('wiki_operation_files', 'error_message'))->toBeTrue()
        ->and($assignmentAfterRoundTrip)->toBe($assignmentBeforeRollback)
        ->and($constraint?->definition)->toContain('char_length(error_message) <= 2000');

    $maximumLengthMessage = str_repeat('é', 2000);
    DB::table('wiki_operation_files')->where('id', $assignment->id)->update(['error_message' => $maximumLengthMessage]);

    expect(DB::table('wiki_operation_files')->where('id', $assignment->id)->value('error_message'))->toBe($maximumLengthMessage);

    $tooLongMessage = str_repeat('é', 2001);
    expect(fn () => DB::transaction(function () use ($assignment, $tooLongMessage): void {
        DB::table('wiki_operation_files')->where('id', $assignment->id)->update(['error_message' => $tooLongMessage]);
    }))->toThrow(QueryException::class);

    expect(DB::transactionLevel())->toBe($outerTransactionLevel)
        ->and(DB::table('wiki_operation_files')->where('id', $assignment->id)->value('error_message'))->toBe($maximumLengthMessage);
});
