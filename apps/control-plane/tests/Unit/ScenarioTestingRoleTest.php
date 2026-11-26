<?php

declare(strict_types=1);

use Illuminate\Support\Facades\DB;

require_once __DIR__.'/../../../../scripts/scenario-testing/provision-role.php';

it('provisions an idempotent runtime role with only required privileges', function (): void {
    $connection = DB::connection()->getPdo();
    $password = bin2hex(random_bytes(32));
    provisionScenarioRuntimeRole($connection, $password);
    provisionScenarioRuntimeRole($connection, $password);
    $privileges = DB::selectOne(<<<'SQL'
        SELECT
            has_table_privilege('scenario_gateway', 'teams', 'SELECT') AS can_read_teams,
            has_table_privilege('scenario_gateway', 'project_skills', 'SELECT') AS can_read_project_skills,
            has_table_privilege('scenario_gateway', 'project_skills', 'INSERT') AS can_insert_project_skills,
            has_table_privilege('scenario_gateway', 'project_skills', 'UPDATE') AS can_update_project_skills,
            has_table_privilege('scenario_gateway', 'project_skills', 'DELETE') AS can_delete_project_skills,
            has_table_privilege('scenario_gateway', 'completions', 'INSERT') AS can_insert_completions,
            has_table_privilege('scenario_gateway', 'chat_contexts', 'UPDATE') AS can_update_context,
            has_table_privilege('scenario_gateway', 'chat_events', 'INSERT') AS can_insert_events,
            has_table_privilege('scenario_gateway', 'wiki_operation_files', 'SELECT') AS can_read_operation_files,
            has_table_privilege('scenario_gateway', 'wiki_operation_files', 'INSERT') AS can_insert_operation_files,
            has_table_privilege('scenario_gateway', 'wiki_operation_files', 'UPDATE') AS can_update_operation_files,
            has_table_privilege('scenario_gateway', 'wiki_operation_files', 'DELETE') AS can_delete_operation_files,
            has_table_privilege('scenario_gateway', 'wiki_file_attempts', 'SELECT') AS can_read_file_attempts,
            has_table_privilege('scenario_gateway', 'wiki_file_attempts', 'INSERT') AS can_insert_file_attempts,
            has_table_privilege('scenario_gateway', 'wiki_file_attempts', 'UPDATE') AS can_update_file_attempts,
            has_table_privilege('scenario_gateway', 'wiki_file_attempts', 'DELETE') AS can_delete_file_attempts,
            has_table_privilege('scenario_gateway', 'wiki_workspace_state', 'SELECT') AS can_read_workspace_state,
            has_table_privilege('scenario_gateway', 'wiki_workspace_state', 'INSERT') AS can_insert_workspace_state,
            has_table_privilege('scenario_gateway', 'wiki_workspace_state', 'UPDATE') AS can_update_workspace_state,
            has_table_privilege('scenario_gateway', 'wiki_workspace_state', 'DELETE') AS can_delete_workspace_state,
            has_table_privilege('scenario_gateway', 'wiki_classifications', 'SELECT') AS can_read_classifications,
            has_table_privilege('scenario_gateway', 'wiki_classifications', 'INSERT') AS can_insert_classifications,
            has_table_privilege('scenario_gateway', 'wiki_classifications', 'UPDATE') AS can_update_classifications,
            has_table_privilege('scenario_gateway', 'wiki_classifications', 'DELETE') AS can_delete_classifications,
            has_table_privilege('scenario_gateway', 'workspaces', 'UPDATE') AS can_update_workspaces,
            has_table_privilege('scenario_gateway', 'chats', 'UPDATE') AS can_update_chats,
            has_column_privilege('scenario_gateway', 'signing_keys', 'execution_private_key_envelope', 'SELECT') AS can_read_envelope,
            has_column_privilege('scenario_gateway', 'signing_keys', 'private_key', 'SELECT') AS can_read_laravel_key,
            has_column_privilege('scenario_gateway', 'chats', 'title', 'UPDATE') AS can_update_title,
            has_column_privilege('scenario_gateway', 'chats', 'team_id', 'UPDATE') AS can_change_team,
            has_table_privilege('scenario_gateway', 'users', 'SELECT') AS can_read_users,
            has_table_privilege('scenario_gateway', 'completions', 'DELETE') AS can_delete_completions,
            has_schema_privilege('scenario_gateway', 'public', 'CREATE') AS can_create_tables
        SQL);
    $role = DB::selectOne("SELECT rolsuper, rolcreatedb, rolcreaterole, rolcanlogin FROM pg_roles WHERE rolname = 'scenario_gateway'");

    expect($privileges->can_read_teams)->toBeTrue()
        ->and($privileges->can_read_project_skills)->toBeTrue()
        ->and($privileges->can_insert_project_skills)->toBeFalse()
        ->and($privileges->can_update_project_skills)->toBeFalse()
        ->and($privileges->can_delete_project_skills)->toBeFalse()
        ->and($privileges->can_insert_completions)->toBeTrue()
        ->and($privileges->can_update_context)->toBeTrue()
        ->and($privileges->can_insert_events)->toBeTrue()
        ->and($privileges->can_read_operation_files)->toBeTrue()
        ->and($privileges->can_insert_operation_files)->toBeTrue()
        ->and($privileges->can_update_operation_files)->toBeTrue()
        ->and($privileges->can_delete_operation_files)->toBeFalse()
        ->and($privileges->can_read_file_attempts)->toBeTrue()
        ->and($privileges->can_insert_file_attempts)->toBeTrue()
        ->and($privileges->can_update_file_attempts)->toBeTrue()
        ->and($privileges->can_delete_file_attempts)->toBeFalse()
        ->and($privileges->can_read_workspace_state)->toBeTrue()
        ->and($privileges->can_update_workspace_state)->toBeTrue()
        ->and($privileges->can_insert_workspace_state)->toBeFalse()
        ->and($privileges->can_delete_workspace_state)->toBeFalse()
        ->and($privileges->can_read_classifications)->toBeTrue()
        ->and($privileges->can_insert_classifications)->toBeTrue()
        ->and($privileges->can_update_classifications)->toBeFalse()
        ->and($privileges->can_delete_classifications)->toBeFalse()
        ->and($privileges->can_update_workspaces)->toBeFalse()
        ->and($privileges->can_update_chats)->toBeFalse()
        ->and($privileges->can_read_envelope)->toBeTrue()
        ->and($privileges->can_read_laravel_key)->toBeFalse()
        ->and($privileges->can_update_title)->toBeTrue()
        ->and($privileges->can_change_team)->toBeFalse()
        ->and($privileges->can_read_users)->toBeFalse()
        ->and($privileges->can_delete_completions)->toBeFalse()
        ->and($privileges->can_create_tables)->toBeFalse()
        ->and($role->rolsuper)->toBeFalse()
        ->and($role->rolcreatedb)->toBeFalse()
        ->and($role->rolcreaterole)->toBeFalse()
        ->and($role->rolcanlogin)->toBeTrue();
});

it('rejects ungenerated database passwords', function (string $password): void {
    expect(fn () => provisionScenarioRuntimeRole(DB::connection()->getPdo(), $password))
        ->toThrow(RuntimeException::class, 'generated 32-byte secret');
})->with(['', 'password', str_repeat('z', 64)]);

it('reads only private generated database passwords', function (): void {
    $path = tempnam(sys_get_temp_dir(), 'envai-role-');
    $secret = bin2hex(random_bytes(32));

    try {
        file_put_contents($path, $secret."\n");
        chmod($path, 0600);
        expect(readScenarioDatabasePassword($path))->toBe($secret);
        chmod($path, 0644);
        clearstatcache(true, $path);
        expect(fn () => readScenarioDatabasePassword($path))->toThrow(RuntimeException::class, 'private regular files');
        chmod($path, 0600);
        file_put_contents($path, 'short');
        clearstatcache(true, $path);
        expect(fn () => readScenarioDatabasePassword($path))->toThrow(RuntimeException::class, 'generated 32-byte');
    } finally {
        unlink($path);
    }
});

it('does not expose database query errors containing passwords', function (): void {
    $connection = Mockery::mock(PDO::class);
    $connection->shouldReceive('quote')->andThrow(new PDOException('credential details must stay private'));

    expect(fn () => provisionScenarioRuntimeRole($connection, bin2hex(random_bytes(32))))
        ->toThrow(RuntimeException::class, 'Unable to provision the restricted scenario database role.');
});
