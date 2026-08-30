<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Support\Facades\DB;

/**
 * Replaces the retired stealth/ox-alpha model with z-ai/glm-5.3-flash in
 * databases seeded before the rename.
 *
 * The seed migrations are insert-if-missing, so any database seeded before the
 * rename still carries stealth/ox-alpha in models, agent_definitions.model and
 * possibly models_defaults.model_id. completions.model_orchestrator and the
 * image-generation history columns are plain strings without foreign keys:
 * they hold historical records and are intentionally left untouched.
 *
 * The models_defaults foreign key references models.id with ON DELETE RESTRICT
 * and ON UPDATE NO ACTION. Two consequences drive the ordering below: the
 * retired row can only be removed after models_defaults stops referencing it,
 * and models_defaults can only be repointed once a z-ai/glm-5.3-flash parent
 * row exists. The rename is therefore realized as: create the replacement row
 * (when missing), move the references, then drop the retired row.
 */
return new class extends Migration
{
    private const OLD_MODEL_ID = 'stealth/ox-alpha';

    private const NEW_MODEL_ID = 'z-ai/glm-5.3-flash';

    public function up(): void
    {
        DB::transaction(function (): void {
            // Plain string column without foreign keys: safe to move first.
            DB::table('agent_definitions')
                ->where('model', self::OLD_MODEL_ID)
                ->update(['model' => self::NEW_MODEL_ID]);

            $oldRow = DB::table('models')
                ->where('id', self::OLD_MODEL_ID)
                ->first();

            if ($oldRow === null) {
                // Already replaced, or the database was seeded after the
                // rename: nothing to do (idempotent).
                return;
            }

            // When a z-ai/glm-5.3-flash row already exists it pre-dates this
            // migration and is left untouched. Otherwise the replacement row
            // is created as a copy of the retired one, keeping released_at,
            // deprecated_at, sunset_at and created_at, bumping updated_at.
            if (! DB::table('models')->where('id', self::NEW_MODEL_ID)->exists()) {
                DB::table('models')->insert([
                    'id' => self::NEW_MODEL_ID,
                    'provider' => 'z-ai',
                    'display_name' => 'glm-5.3-flash',
                    'released_at' => $oldRow->released_at,
                    'deprecated_at' => $oldRow->deprecated_at,
                    'sunset_at' => $oldRow->sunset_at,
                    'created_at' => $oldRow->created_at,
                    'updated_at' => now(),
                ]);
            }

            // Must happen before the retired row disappears: the foreign key
            // from models_defaults restricts deleting a referenced parent.
            DB::table('models_defaults')
                ->where('model_id', self::OLD_MODEL_ID)
                ->update(['model_id' => self::NEW_MODEL_ID]);

            DB::table('models')
                ->where('id', self::OLD_MODEL_ID)
                ->delete();
        });
    }

    public function down(): void
    {
        // Best-effort reverse of the pure-rename case only.
        //
        // When up() ran in the both-exist case it deleted stealth/ox-alpha and
        // left the pre-existing z-ai/glm-5.3-flash row untouched; renaming
        // that row back would clobber it, and its original metadata is
        // unrecoverable. The two outcomes leave indistinguishable rows, so
        // down() only reverts when the surviving z-ai row still carries the
        // traces up() leaves behind in the pure-rename case: the metadata
        // written by up() and an updated_at bumped past the preserved
        // created_at. Otherwise it is a safe no-op. This is a documented
        // limitation, accepted in exchange for never clobbering a pre-existing
        // row.
        DB::transaction(function (): void {
            $newRow = DB::table('models')
                ->where('id', self::NEW_MODEL_ID)
                ->selectRaw('*, updated_at > created_at as touched_after_creation')
                ->first();

            if ($newRow === null || DB::table('models')->where('id', self::OLD_MODEL_ID)->exists()) {
                return;
            }

            $wasRenamedByUp = $newRow->provider === 'z-ai'
                && $newRow->display_name === 'glm-5.3-flash'
                && $newRow->touched_after_creation;

            if (! $wasRenamedByUp) {
                return;
            }

            // Recreate the retired row first: models_defaults can only be
            // repointed onto an existing parent, and the z-ai row can only be
            // removed once nothing references it anymore.
            DB::table('models')->insert([
                'id' => self::OLD_MODEL_ID,
                'provider' => 'stealth',
                'display_name' => 'Ox Alpha',
                'released_at' => $newRow->released_at,
                'deprecated_at' => $newRow->deprecated_at,
                'sunset_at' => $newRow->sunset_at,
                'created_at' => $newRow->created_at,
                'updated_at' => now(),
            ]);

            DB::table('agent_definitions')
                ->where('model', self::NEW_MODEL_ID)
                ->update(['model' => self::OLD_MODEL_ID]);

            DB::table('models_defaults')
                ->where('model_id', self::NEW_MODEL_ID)
                ->update(['model_id' => self::OLD_MODEL_ID]);

            DB::table('models')
                ->where('id', self::NEW_MODEL_ID)
                ->delete();
        });
    }
};
