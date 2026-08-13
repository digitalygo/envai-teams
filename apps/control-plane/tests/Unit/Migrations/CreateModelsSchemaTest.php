<?php

declare(strict_types=1);

use App\Models\LlmModel;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;

describe('models catalog schema', function (): void {
    it('seeds the curated model catalog across lifecycle states', function (): void {
        $ids = DB::table('models')->orderBy('id')->pluck('id')->all();

        expect($ids)->toBe([
            'anthropic/claude-sonnet-4',
            'anthropic/claude-sonnet-4-5',
            'openai/gpt-4o',
            'openai/gpt-5-mini',
        ]);
    });

    it('seeds role defaults pointing at available models', function (): void {
        expect(DB::table('models_defaults')->where('role', 'orchestrator')->value('model_id'))
            ->toBe('anthropic/claude-sonnet-4-5');
        expect(DB::table('models_defaults')->where('role', 'subagent')->value('model_id'))
            ->toBe('openai/gpt-5-mini');
    });

    it('rejects a default referencing a missing model', function (): void {
        expect(fn () => DB::table('models_defaults')->insert([
            'role' => 'editor',
            'model_id' => 'nope/does-not-exist',
        ]))->toThrow(QueryException::class);
    });

    it('rejects a duplicate default role', function (): void {
        expect(fn () => DB::table('models_defaults')->insert([
            'role' => 'orchestrator',
            'model_id' => 'openai/gpt-5-mini',
        ]))->toThrow(QueryException::class);
    });

    it('restricts deletion of a model referenced by a default', function (): void {
        expect(fn () => LlmModel::query()->where('id', 'anthropic/claude-sonnet-4-5')->delete())
            ->toThrow(QueryException::class);
    });

    it('allows deletion of a model not referenced by a default', function (): void {
        LlmModel::query()->where('id', 'openai/gpt-4o')->delete();

        expect(DB::table('models')->where('id', 'openai/gpt-4o')->exists())->toBeFalse();
    });
});
