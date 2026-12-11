<?php

declare(strict_types=1);

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Models\Company;
use App\Models\CompanyInvitation;
use App\Models\User;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

describe('company invitation model', function (): void {
    it('normalizes the email, casts role and status, and hides the token hash', function (): void {
        $invitation = CompanyInvitation::factory()->create([
            'email' => '  Invited.User@Example.COM ',
        ]);

        expect($invitation->getKey())->toStartWith('inv_')
            ->and(strlen($invitation->getKey()))->toBe(30)
            ->and($invitation->email)->toBe('invited.user@example.com')
            ->and($invitation->role)->toBe(CompanyRole::User)
            ->and($invitation->status)->toBe(CompanyInvitationStatus::Pending)
            ->and($invitation->expires_at)->toBeInstanceOf(DateTimeInterface::class)
            ->and(array_key_exists('token_hash', $invitation->toArray()))->toBeFalse()
            ->and($invitation->company)->toBeInstanceOf(Company::class);
    });

    it('enforces pending company and email uniqueness without blocking revoked invitations', function (): void {
        $company = Company::factory()->create();
        $invitation = CompanyInvitation::factory()->create([
            'company_id' => $company->getKey(),
            'email' => 'person@example.com',
        ]);

        expect(fn () => DB::transaction(fn () => CompanyInvitation::factory()->create([
            'company_id' => $company->getKey(),
            'email' => 'PERSON@example.com',
        ])))->toThrow(QueryException::class);

        $invitation->update([
            'status' => CompanyInvitationStatus::Revoked,
        ]);

        $replacement = CompanyInvitation::factory()->create([
            'company_id' => $company->getKey(),
            'email' => 'person@example.com',
        ]);

        expect($replacement->status)->toBe(CompanyInvitationStatus::Pending)
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Revoked);
    });

    it('allows the same email in different companies', function (): void {
        CompanyInvitation::factory()->create(['email' => 'shared@example.com']);
        $other = CompanyInvitation::factory()->create(['email' => 'shared@example.com']);

        expect($other->fresh()->email)->toBe('shared@example.com');
    });

    it('enforces a unique token hash', function (): void {
        $hash = hash('sha256', 'same-token');
        CompanyInvitation::factory()->create(['token_hash' => $hash]);

        expect(fn () => DB::transaction(fn () => CompanyInvitation::factory()->create(['token_hash' => $hash])))
            ->toThrow(QueryException::class);
    });

    it('rejects role and status values outside the domain', function (string $column, string $value): void {
        $company = Company::factory()->create();

        expect(fn () => DB::transaction(fn () => DB::table('company_invitations')->insert([
            'id' => 'inv_'.(string) Str::ulid(),
            'company_id' => $company->getKey(),
            'email' => 'person@example.com',
            'role' => $column === 'role' ? $value : 'user',
            'token_hash' => hash('sha256', (string) Str::ulid()),
            'expires_at' => now()->addDay(),
            'status' => $column === 'status' ? $value : 'pending',
            'created_at' => now(),
            'updated_at' => now(),
        ])))->toThrow(QueryException::class);
    })->with([
        'role' => ['role', 'owner'],
        'status' => ['status', 'waiting'],
    ]);

    it('rejects non-normalized direct email writes', function (): void {
        $company = Company::factory()->create();

        expect(fn () => DB::transaction(fn () => DB::table('company_invitations')->insert([
            'id' => 'inv_'.(string) Str::ulid(),
            'company_id' => $company->getKey(),
            'email' => 'NotNormalized@Example.com',
            'role' => 'user',
            'token_hash' => hash('sha256', (string) Str::ulid()),
            'expires_at' => now()->addDay(),
            'status' => 'pending',
            'created_at' => now(),
            'updated_at' => now(),
        ])))->toThrow(QueryException::class);
    });

    it('exposes sent and accepted invitation relationships from users', function (): void {
        $inviter = User::factory()->create();
        $accepted = User::factory()->create();
        $invitation = CompanyInvitation::factory()
            ->accepted($accepted)
            ->create([
                'invited_by_user_id' => $inviter->getKey(),
            ]);

        expect($inviter->sentCompanyInvitations()->sole()->getKey())->toBe($invitation->getKey())
            ->and($accepted->acceptedCompanyInvitations()->sole()->getKey())->toBe($invitation->getKey())
            ->and($invitation->invitedBy->getKey())->toBe($inviter->getKey())
            ->and($invitation->acceptedUser->getKey())->toBe($accepted->getKey())
            ->and($invitation->company->invitations()->sole()->getKey())->toBe($invitation->getKey());
    });

    it('provides revoked and expired factory states', function (): void {
        $revoked = CompanyInvitation::factory()->revoked()->create();
        $expired = CompanyInvitation::factory()->expired()->create();

        expect($revoked->status)->toBe(CompanyInvitationStatus::Revoked)
            ->and($expired->status)->toBe(CompanyInvitationStatus::Expired)
            ->and($expired->expires_at->isPast())->toBeTrue();
    });

    it('nulls audit users on deletion and cascades invitations from companies', function (): void {
        $inviter = User::factory()->create();
        $accepted = User::factory()->create();
        $company = Company::factory()->create();
        $invitation = CompanyInvitation::factory()
            ->accepted($accepted)
            ->create([
                'company_id' => $company->getKey(),
                'invited_by_user_id' => $inviter->getKey(),
            ]);

        $inviter->delete();
        $accepted->delete();

        expect($invitation->fresh()->invited_by_user_id)->toBeNull()
            ->and($invitation->fresh()->accepted_user_id)->toBeNull()
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Accepted);

        DB::table('companies')->where('id', $company->getKey())->delete();

        expect(CompanyInvitation::query()->find($invitation->getKey()))->toBeNull();
    });
});
