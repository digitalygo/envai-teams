<?php

declare(strict_types=1);

use Illuminate\Support\Facades\Schema;

function tenancyColumn(string $table, string $column): ?array
{
    return collect(Schema::getColumns($table))->firstWhere('name', $column);
}

function tenancyForeignKey(string $table, array $columns): ?array
{
    return collect(Schema::getForeignKeys($table))->firstWhere('columns', $columns);
}

describe('company and project schema', function (): void {
    it('creates the company columns with a nullable audit creator and soft deletion', function (): void {
        $columns = collect(Schema::getColumns('companies'))->keyBy('name');

        expect($columns->keys()->all())->toContain('id', 'name', 'created_by_user_id', 'deleted_at', 'created_at', 'updated_at')
            ->and($columns['id']['type'])->toBe('character varying(30)')
            ->and($columns['id']['nullable'])->toBeFalse()
            ->and($columns['name']['nullable'])->toBeFalse()
            ->and($columns['created_by_user_id']['type'])->toBe('character varying(30)')
            ->and($columns['created_by_user_id']['nullable'])->toBeTrue()
            ->and($columns['deleted_at']['nullable'])->toBeTrue();
    });

    it('sets the company creator foreign key to null on user deletion', function (): void {
        $foreignKey = tenancyForeignKey('companies', ['created_by_user_id']);

        expect($foreignKey)->not->toBeNull()
            ->and($foreignKey['foreign_table'])->toBe('users')
            ->and($foreignKey['on_delete'])->toBe('set null');
    });

    it('creates company memberships with the exact role check and uniqueness', function (): void {
        expect(Schema::hasTable('company_memberships'))->toBeTrue()
            ->and(Schema::hasColumns('company_memberships', ['id', 'company_id', 'user_id', 'role', 'created_at', 'updated_at']))->toBeTrue()
            ->and(Schema::hasIndex('company_memberships', 'company_memberships_company_id_user_id_unique'))->toBeTrue();

        $role = tenancyColumn('company_memberships', 'role');

        expect($role['type'])->toBe('character varying(5)')
            ->and($role['nullable'])->toBeFalse();
    });

    it('restricts company deletion and cascades company memberships from users', function (): void {
        $company = tenancyForeignKey('company_memberships', ['company_id']);
        $user = tenancyForeignKey('company_memberships', ['user_id']);

        expect($company['foreign_table'])->toBe('companies')
            ->and($company['on_delete'])->toBe('restrict')
            ->and($user['foreign_table'])->toBe('users')
            ->and($user['on_delete'])->toBe('cascade');
    });

    it('creates projects with a required name, nullable description and soft deletion', function (): void {
        $columns = collect(Schema::getColumns('projects'))->keyBy('name');

        expect($columns->keys()->all())->toContain('id', 'company_id', 'name', 'description', 'deleted_at', 'created_at', 'updated_at')
            ->and($columns['id']['type'])->toBe('character varying(30)')
            ->and($columns['company_id']['type'])->toBe('character varying(30)')
            ->and($columns['name']['nullable'])->toBeFalse()
            ->and($columns['description']['type'])->toBe('text')
            ->and($columns['description']['nullable'])->toBeTrue()
            ->and($columns['deleted_at']['nullable'])->toBeTrue()
            ->and(Schema::hasIndex('projects', 'projects_id_company_id_unique'))->toBeTrue();
    });

    it('restricts project deletion from companies', function (): void {
        $company = tenancyForeignKey('projects', ['company_id']);

        expect($company['foreign_table'])->toBe('companies')
            ->and($company['on_delete'])->toBe('restrict');
    });

    it('creates project memberships with unique project and user pairs', function (): void {
        expect(Schema::hasTable('project_memberships'))->toBeTrue()
            ->and(Schema::hasColumns('project_memberships', ['id', 'company_id', 'project_id', 'user_id', 'created_at', 'updated_at']))->toBeTrue()
            ->and(Schema::hasIndex('project_memberships', 'project_memberships_project_id_user_id_unique'))->toBeTrue();
    });

    it('proves project and company membership agreement with composite foreign keys', function (): void {
        $project = tenancyForeignKey('project_memberships', ['project_id', 'company_id']);
        $membership = tenancyForeignKey('project_memberships', ['company_id', 'user_id']);

        expect($project)->not->toBeNull()
            ->and($project['foreign_table'])->toBe('projects')
            ->and($project['foreign_columns'])->toBe(['id', 'company_id'])
            ->and($project['on_delete'])->toBe('cascade')
            ->and($membership)->not->toBeNull()
            ->and($membership['foreign_table'])->toBe('company_memberships')
            ->and($membership['foreign_columns'])->toBe(['company_id', 'user_id'])
            ->and($membership['on_delete'])->toBe('cascade');
    });

    it('creates normalized company invitations with only pending company and email uniqueness', function (): void {
        $columns = collect(Schema::getColumns('company_invitations'))->keyBy('name');

        expect($columns->keys()->all())->toContain(
            'id',
            'company_id',
            'email',
            'role',
            'token_hash',
            'expires_at',
            'status',
            'accepted_user_id',
            'accepted_at',
            'invited_by_user_id',
            'created_at',
            'updated_at',
        )
            ->and($columns['id']['type'])->toBe('character varying(30)')
            ->and($columns['token_hash']['type'])->toBe('character varying(64)')
            ->and($columns['expires_at']['type'])->toContain('with time zone')
            ->and($columns['status']['default'])->toContain('pending');

        expect(Schema::hasIndex('company_invitations', 'company_invitations_token_hash_unique'))->toBeTrue()
            ->and(Schema::hasIndex('company_invitations', 'company_invitations_pending_company_email_unique'))->toBeTrue();
    });

    it('sets invitation audit users to null on deletion and cascades company invitations', function (): void {
        $company = tenancyForeignKey('company_invitations', ['company_id']);
        $accepted = tenancyForeignKey('company_invitations', ['accepted_user_id']);
        $inviter = tenancyForeignKey('company_invitations', ['invited_by_user_id']);

        expect($company['foreign_table'])->toBe('companies')
            ->and($company['on_delete'])->toBe('cascade')
            ->and($accepted['foreign_table'])->toBe('users')
            ->and($accepted['on_delete'])->toBe('set null')
            ->and($inviter['foreign_table'])->toBe('users')
            ->and($inviter['on_delete'])->toBe('set null');
    });
});
