<?php

declare(strict_types=1);

namespace Database\Seeders;

use App\Models\AgentDefinition;
use App\Models\Chat;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\LlmModel;
use App\Models\Project;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Database\Seeder;
use Illuminate\Support\Facades\DB;
use RuntimeException;

final class ChatTitlePreviewSeeder extends Seeder
{
    public const string WORKSPACE_NAME = 'Prova titoli chat';

    public const string TEAM_NAME = 'Prova titoli chat';

    public const string AGENT_NAME = 'chat_title_preview';

    public const string COMPANY_NAME = 'Chat title preview company';

    public const string PROJECT_NAME = 'Chat title preview project';

    private const array MODEL_CANDIDATES = [
        'openai/gpt-4.1-mini',
        'openai/gpt-5.4-mini',
        'openai/gpt-oss-20b',
        'openai/gpt-oss-120b',
        'openai/gpt-5.4-nano',
        'z-ai/glm-4.6',
        'qwen/qwen3-30b-a3b-instruct-2507',
        'qwen/qwen3-32b',
    ];

    private const string ORCHESTRATOR_PROMPT = <<<'PROMPT'
    Sei l'orchestratore di una conversazione di prova.
    Rispondi sempre in italiano e in poche parole.
    Se l'utente chiede di rinominare la chat, chiama subito set_chat_title con il titolo richiesto.
    Non delegare task ad altri agenti e non usare tool esterni.
    PROMPT;

    public function run(): void
    {
        if (! app()->environment('local')) {
            return;
        }

        DB::transaction(function (): void {
            $user = $this->soleUser();
            $model = $this->availableModel();
            $company = $this->previewCompany($user);
            $project = $this->previewProject($company);

            $workspace = $this->previewWorkspace($project, $user);
            $orchestrator = $this->previewOrchestrator($project, $user, $model);
            $team = $this->previewTeam($project, $user, $orchestrator);
            $this->previewChat($project, $user, $workspace, $team);
        });
    }

    private function soleUser(): User
    {
        $users = User::query()->orderBy('id')->get();

        if ($users->count() !== 1) {
            throw new RuntimeException('ChatTitlePreviewSeeder requires exactly one local user, found '.$users->count().'.');
        }

        return $users->firstOrFail();
    }

    private function availableModel(): string
    {
        $available = LlmModel::query()
            ->upstreamAvailable()
            ->whereJsonContains('supported_parameters', 'tools')
            ->whereIn('id', self::MODEL_CANDIDATES)
            ->pluck('id')
            ->all();

        foreach (self::MODEL_CANDIDATES as $candidate) {
            if (in_array($candidate, $available, true)) {
                return $candidate;
            }
        }

        $fallback = LlmModel::query()
            ->upstreamAvailable()
            ->whereJsonContains('supported_parameters', 'tools')
            ->whereRaw("pricing->>'prompt' ~ '^[0-9]+(\\.[0-9]+)?$'")
            ->orderByRaw("(pricing->>'prompt')::numeric asc")
            ->orderBy('id')
            ->value('id');

        if ($fallback === null) {
            throw new RuntimeException('ChatTitlePreviewSeeder found no available tools-capable model in the catalog.');
        }

        return $fallback;
    }

    private function previewCompany(User $user): Company
    {
        $company = Company::query()
            ->where('name', self::COMPANY_NAME)
            ->first();

        if ($company === null) {
            $company = new Company(['name' => self::COMPANY_NAME]);
            $company->forceFill(['created_by_user_id' => $user->getKey()])->save();
        }

        CompanyMembership::query()->firstOrCreate(
            ['company_id' => $company->getKey(), 'user_id' => $user->getKey()],
            ['role' => 'admin'],
        );

        return $company;
    }

    private function previewProject(Company $company): Project
    {
        $project = Project::query()
            ->where('company_id', $company->getKey())
            ->where('name', self::PROJECT_NAME)
            ->first();

        if ($project !== null) {
            return $project;
        }

        $project = new Project(['name' => self::PROJECT_NAME]);
        $project->forceFill(['company_id' => $company->getKey()])->save();

        return $project;
    }

    private function previewWorkspace(Project $project, User $user): Workspace
    {
        $workspace = Workspace::query()
            ->where('project_id', $project->getKey())
            ->where('name', self::WORKSPACE_NAME)
            ->first();

        if ($workspace !== null) {
            return $workspace;
        }

        $workspace = new Workspace(['name' => self::WORKSPACE_NAME]);
        $workspace->forceFill([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
        ])->save();

        return $workspace;
    }

    private function previewOrchestrator(Project $project, User $user, string $model): AgentDefinition
    {
        $orchestrator = AgentDefinition::query()
            ->where('project_id', $project->getKey())
            ->where('name', self::AGENT_NAME)
            ->first();

        if ($orchestrator !== null) {
            return $orchestrator;
        }

        $orchestrator = new AgentDefinition([
            'name' => self::AGENT_NAME,
            'description' => 'Orchestratore locale per la prova manuale del titolo chat.',
            'system_prompt' => self::ORCHESTRATOR_PROMPT,
            'model' => $model,
            'mode' => 'primary',
            'tools_enabled' => [],
            'external_tools_enabled' => [],
            'permissions' => [],
            'can_write_knowledge' => false,
            'can_write_skills' => false,
            'config' => [],
        ]);
        $orchestrator->forceFill([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
        ])->save();

        return $orchestrator;
    }

    private function previewTeam(Project $project, User $user, AgentDefinition $orchestrator): Team
    {
        $team = Team::query()
            ->where('project_id', $project->getKey())
            ->where('name', self::TEAM_NAME)
            ->first();

        if ($team !== null) {
            return $team;
        }

        $team = new Team([
            'name' => self::TEAM_NAME,
            'description' => 'Team locale senza membri per la prova manuale del titolo chat.',
        ]);
        $team->forceFill([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ])->save();

        return $team;
    }

    private function previewChat(Project $project, User $user, Workspace $workspace, Team $team): Chat
    {
        $chat = Chat::query()
            ->where('workspace_id', $workspace->getKey())
            ->where('project_id', $project->getKey())
            ->where('team_id', $team->getKey())
            ->first();

        if ($chat !== null) {
            return $chat;
        }

        $chat = new Chat(['team_id' => $team->getKey()]);
        $chat->forceFill([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
        ]);
        $chat->title = null;
        $chat->save();

        return $chat;
    }
}
