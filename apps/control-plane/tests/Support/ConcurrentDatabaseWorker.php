<?php

declare(strict_types=1);

namespace Tests\Support;

use Illuminate\Support\Facades\DB;
use RuntimeException;
use Symfony\Component\Process\Process;

final class ConcurrentDatabaseWorker
{
    private function __construct(
        private readonly Process $process,
        private readonly string $directory,
        private readonly string $readyFile,
        private readonly string $resultFile,
    ) {}

    public static function start(array $payload): self
    {
        $directory = sys_get_temp_dir().'/envai-auth-concurrency-'.bin2hex(random_bytes(8));

        if (! mkdir($directory, 0700)) {
            throw new RuntimeException('Unable to create the isolated concurrency worker directory.');
        }

        $payloadFile = $directory.'/payload.json';
        $readyFile = $directory.'/ready';
        $resultFile = $directory.'/result';

        if (file_put_contents($payloadFile, json_encode($payload, JSON_THROW_ON_ERROR), LOCK_EX) === false) {
            throw new RuntimeException('Unable to write the isolated concurrency worker payload.');
        }

        chmod($payloadFile, 0600);

        $script = <<<'PHP'
require 'vendor/autoload.php';
$app = require 'bootstrap/app.php';
$app->make(\Illuminate\Contracts\Console\Kernel::class)->bootstrap();
$payload = json_decode((string) file_get_contents($argv[1]), true, flags: JSON_THROW_ON_ERROR);
$pid = \Illuminate\Support\Facades\DB::selectOne('SELECT pg_backend_pid() AS pid')->pid;
file_put_contents($argv[2], (string) $pid, LOCK_EX);
if (($payload['wait_for_user_creation'] ?? false) === true) {
    \App\Models\User::creating(static function () use ($payload): void {
        \Illuminate\Support\Facades\DB::selectOne(
            'SELECT pg_advisory_xact_lock(?, ?)',
            $payload['advisory_lock_key'],
        );
    });
}
try {
    if ($payload['operation'] === 'grant') {
        $status = \Illuminate\Support\Facades\Artisan::call('envai:grant-super-admin', ['email' => $payload['email']]);
        $result = $status === 0 ? 'success' : 'failure';
    } elseif ($payload['operation'] === 'platform-role') {
        $actor = \App\Models\User::query()->findOrFail($payload['actor_id']);
        app(\App\Actions\v1\User\UpdatePlatformRoleUserAction::class)->handle(
            collect(['is_super_admin' => $payload['is_super_admin']]),
            $actor,
            $payload['target_id'] ?? $payload['actor_id'],
        );
        $result = 'success';
    } elseif ($payload['operation'] === 'reset') {
        app(\App\Actions\v1\Auth\ResetPasswordAuthAction::class)->handle(collect($payload['data']), '127.0.0.1');
        $result = 'success';
    } elseif ($payload['operation'] === 'invitation') {
        app(\App\Actions\v1\Auth\RegisterFromInvitationAuthAction::class)->handle(collect($payload['data']), '127.0.0.1');
        $result = 'success';
    } elseif ($payload['operation'] === 'accept-invitation') {
        $user = \App\Models\User::query()->findOrFail($payload['user_id']);
        app(\App\Actions\v1\Invitation\AcceptInvitationAction::class)->handle(collect(['token' => $payload['token']]), $user);
        $result = 'success';
    } elseif ($payload['operation'] === 'company-member-update') {
        $actor = \App\Models\User::query()->findOrFail($payload['actor_id']);
        app(\App\Actions\v1\CompanyMember\UpdateCompanyMemberAction::class)->handle(
            collect(['role' => $payload['role']]),
            $actor,
            $payload['company_id'],
            $payload['user_id'],
        );
        $result = 'success';
    } elseif ($payload['operation'] === 'company-member-delete') {
        $actor = \App\Models\User::query()->findOrFail($payload['actor_id']);
        app(\App\Actions\v1\CompanyMember\DeleteCompanyMemberAction::class)->handle(
            $actor,
            $payload['company_id'],
            $payload['user_id'],
        );
        $result = 'success';
    } elseif ($payload['operation'] === 'workspace-writer') {
        $directory = dirname($argv[1]);
        \Illuminate\Support\Facades\DB::beginTransaction();
        app(\App\Services\Tenancy\TenantMutationGuard::class)->lockProject($payload['project_id']);
        app(\App\Services\Tenancy\TenantMutationGuard::class)->lockWorkspace($payload['project_id'], $payload['workspace_id']);
        app(\App\Services\Tenancy\TenantLocks::class)->lockWorkspaceContentShared($payload['workspace_id']);
        \Illuminate\Support\Facades\DB::table('chat_contexts')->insert([
            'chat_id' => $payload['chat_id'],
            'workspace_id' => $payload['workspace_id'],
            'project_id' => $payload['project_id'],
            'context' => json_encode(['messages' => [['role' => 'user', 'content' => $payload['sentinel']]]], JSON_THROW_ON_ERROR),
            'updated_at' => now(),
        ]);
        file_put_contents($directory.'/locked', '1', LOCK_EX);
        while (! is_file($directory.'/release')) {
            usleep(10000);
        }
        \Illuminate\Support\Facades\DB::commit();
        $result = 'success';
    } elseif ($payload['operation'] === 'workspace-cut') {
        $directory = dirname($argv[1]);
        \Illuminate\Support\Facades\DB::beginTransaction();
        app(\App\Services\Cleanup\ContentCutService::class)->deleteWorkspace($payload['project_id'], $payload['workspace_id']);
        file_put_contents($directory.'/locked', '1', LOCK_EX);
        while (! is_file($directory.'/release')) {
            usleep(10000);
        }
        \Illuminate\Support\Facades\DB::commit();
        $result = 'success';
    } elseif ($payload['operation'] === 'guard-writer') {
        $directory = dirname($argv[1]);
        $workspace = \App\Models\Workspace::query()->whereKey($payload['workspace_id'])->firstOrFail();
        $context = \App\Services\Tenancy\ProjectContext::forJob($payload['project_id'], null, null);
        app()->instance(\App\Services\Tenancy\ProjectContext::class, $context);
        file_put_contents($directory.'/resolved', '1', LOCK_EX);
        while (! is_file($directory.'/go')) {
            usleep(10000);
        }
        $teamId = (string) $payload['team_id'];
        $request = \Illuminate\Http\Request::create('/api/v1/workspaces/'.$workspace->getKey().'/chats', 'POST');
        $route = new \Illuminate\Routing\Route(['POST'], '/api/v1/workspaces/{workspace}/chats', []);
        $route->bind($request);
        $route->setParameter('workspace', $workspace);
        $request->setRouteResolver(static fn () => $route);
        $response = app(\App\Http\Middleware\GuardProjectContent::class)->handle($request, function () use ($directory, $workspace, $teamId, $context, $payload): \Illuminate\Http\Response {
            app(\App\Actions\v1\Chat\StoreChatAction::class)->handle(collect(['team_id' => $teamId]), $workspace, $context);
            app(\App\Actions\v1\Workspace\UpdateWorkspaceAction::class)->handle(collect(['name' => 'guard-resurrected', 'metadata' => ['guard' => 'resurrected']]), $workspace);
            file_put_contents($directory.'/next-ran', '1', LOCK_EX);
            \Illuminate\Support\Facades\Storage::disk('local')->put($payload['fs_probe'], 'guard-fs-write');

            return new \Illuminate\Http\Response('ok', 200);
        });
        $result = json_encode(['status' => $response->getStatusCode()], JSON_THROW_ON_ERROR);
    } elseif ($payload['operation'] === 'team-chat-writer') {
        $directory = dirname($argv[1]);
        $workspace = \App\Models\Workspace::query()->whereKey($payload['workspace_id'])->firstOrFail();
        $context = \App\Services\Tenancy\ProjectContext::forJob($payload['project_id'], null, null);
        \Illuminate\Support\Facades\DB::beginTransaction();
        app(\App\Actions\v1\Chat\StoreChatAction::class)->handle(collect(['team_id' => $payload['team_id']]), $workspace, $context);
        file_put_contents($directory.'/locked', '1', LOCK_EX);
        while (! is_file($directory.'/release')) {
            usleep(10000);
        }
        \Illuminate\Support\Facades\DB::commit();
        $result = 'success';
    } elseif ($payload['operation'] === 'media-reconcile') {
        $directory = dirname($argv[1]);
        $request = \App\Models\ImageGenerationRequestRecord::query()->findOrFail($payload['request_id']);
        file_put_contents($directory.'/loaded', '1', LOCK_EX);
        while (! is_file($directory.'/go')) {
            usleep(10000);
        }
        app(\App\Services\Media\MediaBillingAggregateService::class)->reconcile($request);
        $result = 'success';
    } elseif ($payload['operation'] === 'webhook-claim') {
        (new \App\Jobs\AI\ProcessProviderWebhookEvent((string) $payload['event_id']))->handle(app(\App\Services\AI\Lifecycle\ProviderWebhookProcessor::class));
        $result = 'success';
    } elseif ($payload['operation'] === 'team-delete') {
        $directory = dirname($argv[1]);
        $team = \App\Models\Team::query()->whereKey($payload['team_id'])->firstOrFail();
        \Illuminate\Support\Facades\DB::beginTransaction();
        app(\App\Actions\v1\Team\DeleteTeamAction::class)->handle($team);
        file_put_contents($directory.'/locked', '1', LOCK_EX);
        while (! is_file($directory.'/release')) {
            usleep(10000);
        }
        \Illuminate\Support\Facades\DB::commit();
        $result = 'success';
    } else {
        throw new \RuntimeException('Unsupported concurrency worker operation.');
    }
} catch (\Illuminate\Validation\ValidationException $exception) {
    $tokenError = $exception->errors()['token'][0] ?? null;
    $result = match ($tokenError) {
        'This password reset token is invalid.' => 'invalid-token',
        'The invitation is invalid or has expired.' => 'invalid-invitation',
        default => 'validation-error',
    };
} catch (\Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException $exception) {
    $result = json_encode([
        'status' => $exception->getStatusCode(),
        'type' => 'forbidden',
        'message' => $exception->getMessage(),
    ], JSON_THROW_ON_ERROR);
} catch (\Symfony\Component\HttpKernel\Exception\ConflictHttpException $exception) {
    $result = json_encode([
        'status' => $exception->getStatusCode(),
        'type' => 'conflict',
        'message' => $exception->getMessage(),
    ], JSON_THROW_ON_ERROR);
} catch (\Illuminate\Database\Eloquent\ModelNotFoundException) {
    $result = json_encode([
        'status' => 404,
        'type' => 'not_found',
        'message' => 'not found',
    ], JSON_THROW_ON_ERROR);
} catch (\Symfony\Component\HttpKernel\Exception\NotFoundHttpException $exception) {
    $result = json_encode([
        'status' => $exception->getStatusCode(),
        'type' => 'not_found',
        'message' => $exception->getMessage(),
    ], JSON_THROW_ON_ERROR);
}
file_put_contents($argv[3], $result, LOCK_EX);
PHP;

        $process = new Process(
            [PHP_BINARY, '-r', $script, $payloadFile, $readyFile, $resultFile],
            base_path(),
            [
                'APP_ENV' => 'testing',
                'DB_DATABASE' => 'testing',
                'CACHE_STORE' => 'array',
                'MAIL_MAILER' => 'array',
                'SESSION_DRIVER' => 'array',
            ],
            null,
            20,
        );
        $process->start();

        return new self($process, $directory, $readyFile, $resultFile);
    }

    public static function waitForLockWaiters(array $workers): void
    {
        $deadline = microtime(true) + 12;

        do {
            $pids = array_values(array_filter(array_map(
                static fn (self $worker): ?int => $worker->pid(),
                $workers,
            )));

            if (count($pids) === count($workers)) {
                $waiters = DB::table('pg_stat_activity')
                    ->whereIn('pid', $pids)
                    ->where('wait_event_type', 'Lock')
                    ->count();

                if ($waiters === count($workers)) {
                    return;
                }
            }

            foreach ($workers as $worker) {
                if (! $worker->isRunning()) {
                    throw new RuntimeException('A concurrency worker exited before reaching the database lock.');
                }
            }

            usleep(25000);
        } while (microtime(true) < $deadline);

        throw new RuntimeException('Concurrent workers did not reach the database lock.');
    }

    public function pid(): ?int
    {
        if (! is_file($this->readyFile)) {
            return null;
        }

        return (int) file_get_contents($this->readyFile);
    }

    public function waitForSignal(string $name): void
    {
        $path = $this->directory.'/'.$name;
        $deadline = microtime(true) + 12;

        while (microtime(true) < $deadline) {
            if (is_file($path)) {
                return;
            }

            if (! $this->process->isRunning()) {
                $this->process->wait();
                throw new RuntimeException('The concurrency worker exited before signaling the barrier: '.$this->process->getErrorOutput().$this->process->getOutput().' exit='.$this->process->getExitCode().' result='.$this->result());
            }

            usleep(10000);
        }

        throw new RuntimeException('The concurrency worker did not reach the barrier.');
    }

    public function releaseSignal(string $name): void
    {
        file_put_contents($this->directory.'/'.$name, '1', LOCK_EX);
    }

    public function isRunning(): bool
    {
        return $this->process->isRunning();
    }

    public function wait(): void
    {
        $this->process->wait();
    }

    public function exitCode(): ?int
    {
        return $this->process->getExitCode();
    }

    public function result(): ?string
    {
        if (! is_file($this->resultFile)) {
            return null;
        }

        return file_get_contents($this->resultFile) ?: null;
    }

    public function stop(): void
    {
        if ($this->process->isRunning()) {
            $this->process->stop();
        }
    }

    public function cleanup(): void
    {
        $this->stop();

        foreach ([$this->directory.'/payload.json', $this->directory.'/locked', $this->directory.'/release', $this->directory.'/resolved', $this->directory.'/loaded', $this->directory.'/go', $this->directory.'/next-ran', $this->readyFile, $this->resultFile] as $path) {
            if (is_file($path)) {
                unlink($path);
            }
        }

        if (is_dir($this->directory)) {
            rmdir($this->directory);
        }
    }
}
