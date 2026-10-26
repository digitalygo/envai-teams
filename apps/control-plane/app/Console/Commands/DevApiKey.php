<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\Project;
use App\Models\User;
use App\Services\Auth\ApiKeyService;
use Illuminate\Console\Command;
use Illuminate\Support\Facades\App;
use Illuminate\Support\Str;

final class DevApiKey extends Command
{
    protected $signature = 'dev:api-key
                            {--expires-in=30d : Key expiry: 30d, 90d, 1y or never}
                            {--name=dev test key : Api key name}
                            {--email= : Issue the key for an existing user with this email}';

    protected $description = 'Create a local test user and api key. Local and testing environments only.';

    public function __construct(
        private readonly ApiKeyService $apiKeys,
    ) {
        parent::__construct();
    }

    public function handle(): int
    {
        if (! App::environment(['local', 'testing'])) {
            $this->error('This command can only run in the local or testing environment.');

            return self::FAILURE;
        }

        $email = $this->option('email');

        if ($email !== null) {
            $user = User::query()->whereRaw('lower(email) = lower(?)', [$email])->first();

            if ($user === null) {
                $this->error('No user found with email '.$email.'.');

                return self::FAILURE;
            }
        } else {
            $user = User::factory()->create([
                'name' => 'Dev test user',
                'email' => 'dev+'.(string) Str::ulid().'@example.com',
            ]);
        }

        $company = Company::query()
            ->whereHas('memberships', fn ($query) => $query->where('user_id', $user->getKey())->where('role', 'admin'))
            ->orderBy('created_at')
            ->first();

        if ($company === null) {
            $company = new Company(['name' => 'Dev workspace']);
            $company->forceFill(['created_by_user_id' => $user->getKey()])->save();
            CompanyMembership::query()->create([
                'company_id' => $company->getKey(),
                'user_id' => $user->getKey(),
                'role' => 'admin',
            ]);
        }

        $project = Project::query()
            ->where('company_id', $company->getKey())
            ->where('name', 'Dev project')
            ->first();

        if ($project === null) {
            $project = new Project(['name' => 'Dev project', 'description' => 'Local development project.']);
            $project->forceFill(['company_id' => $company->getKey()])->save();
        }

        [$apiKey, $token] = $this->apiKeys->createForProject(
            $project,
            $user,
            (string) $this->option('name'),
            null,
            (string) $this->option('expires-in'),
        );

        $rows = [
            ['user id', $user->getKey()],
            ['email', $user->email],
            ['project id', $project->getKey()],
        ];

        if ($email === null) {
            $rows[] = ['password', 'password'];
        }

        $rows[] = ['api key id', $apiKey->id];
        $rows[] = ['key name', $apiKey->name];
        $rows[] = ['expires_at', $apiKey->expires_at?->toIso8601String() ?? 'never'];

        $this->table(['field', 'value'], $rows);

        $this->info('curl -H "Authorization: Bearer '.$token.'" http://localhost:8081/health');

        return self::SUCCESS;
    }
}
