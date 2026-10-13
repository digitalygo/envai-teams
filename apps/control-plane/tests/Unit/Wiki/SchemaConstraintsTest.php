<?php

declare(strict_types=1);

use App\Models\WikiClassification;
use App\Models\Workspace;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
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
