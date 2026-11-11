<?php

declare(strict_types=1);

use App\Models\Company;
use App\Models\Project;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Support\Facades\Event;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Tenancy access query scoping', function (): void {
    it('does not hydrate a company outside the actor membership scope', function (): void {
        $actorCompany = $this->createCompany('Actor company');
        $foreignCompany = $this->createCompany('Foreign company');
        $actor = $this->companyUser($actorCompany);
        $this->companyUser($actorCompany);
        $retrievedCompanyIds = [];

        Event::listen('eloquent.retrieved: '.Company::class, static function (Company $company) use (&$retrievedCompanyIds): void {
            $retrievedCompanyIds[] = $company->getKey();
        });

        $access = app(TenancyAccess::class);

        expect(fn () => $access->visibleCompany($actor, (string) $foreignCompany->getKey()))
            ->toThrow(NotFoundHttpException::class)
            ->and($retrievedCompanyIds)->toBe([]);

        $visibleCompany = $access->visibleCompany($actor, (string) $actorCompany->getKey());

        expect($visibleCompany->memberships)->toHaveCount(1)
            ->and($visibleCompany->memberships->sole()->user_id)->toBe($actor->getKey())
            ->and($retrievedCompanyIds)->toContain($actorCompany->getKey())
            ->and($retrievedCompanyIds)->not->toContain($foreignCompany->getKey());
    });

    it('does not hydrate an unassigned project or a project of an inaccessible or deleted company', function (): void {
        $actorCompany = $this->createCompany('Actor company');
        $foreignCompany = $this->createCompany('Foreign company');
        $deletedCompany = $this->createCompany('Deleted company');
        $actor = $this->companyUser($actorCompany);
        $assignedProject = $this->createProject($actorCompany, 'Assigned project');
        $unassignedProject = $this->createProject($actorCompany, 'Unassigned project');
        $foreignProject = $this->createProject($foreignCompany, 'Foreign project');
        $deletedProject = $this->createProject($deletedCompany, 'Deleted project');
        $this->assignProject($assignedProject, $actor);
        $deletedCompany->delete();
        $retrievedCompanyIds = [];
        $retrievedProjectIds = [];

        Event::listen('eloquent.retrieved: '.Company::class, static function (Company $company) use (&$retrievedCompanyIds): void {
            $retrievedCompanyIds[] = $company->getKey();
        });
        Event::listen('eloquent.retrieved: '.Project::class, static function (Project $project) use (&$retrievedProjectIds): void {
            $retrievedProjectIds[] = $project->getKey();
        });

        $access = app(TenancyAccess::class);

        expect(fn () => $access->visibleProject($actor, (string) $unassignedProject->getKey()))
            ->toThrow(NotFoundHttpException::class)
            ->and(fn () => $access->visibleProject($actor, (string) $foreignProject->getKey()))
            ->toThrow(NotFoundHttpException::class)
            ->and(fn () => $access->visibleProject($actor, (string) $deletedProject->getKey()))
            ->toThrow(NotFoundHttpException::class)
            ->and($retrievedProjectIds)->toBe([])
            ->and($retrievedCompanyIds)->toBe([]);

        $visibleProject = $access->visibleProject($actor, (string) $assignedProject->getKey());

        expect($visibleProject->getKey())->toBe($assignedProject->getKey())
            ->and($retrievedProjectIds)->toBe([$assignedProject->getKey()])
            ->and($retrievedCompanyIds)->toBe([$actorCompany->getKey()])
            ->and($retrievedProjectIds)->not->toContain($unassignedProject->getKey(), $foreignProject->getKey(), $deletedProject->getKey())
            ->and($retrievedCompanyIds)->not->toContain($foreignCompany->getKey(), $deletedCompany->getKey());
    });
});
