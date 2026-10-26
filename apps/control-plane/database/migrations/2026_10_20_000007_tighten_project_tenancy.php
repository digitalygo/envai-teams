<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    private const array PROJECT_TABLES = [
        'api_keys',
        'workspaces',
        'agent_definitions',
        'teams',
        'team_agents',
        'chats',
        'project_tools',
        'completions',
        'execution_turn_journal',
        'ai_usage_scopes',
        'ai_invocations',
        'wiki_operations',
        'wiki_sources',
        'chat_message_inputs',
        'chat_contexts',
        'chat_events',
        'chat_attachments',
        'image_generation_requests',
        'image_uploads',
    ];

    private const array KEY_TABLES = [
        'completions',
        'execution_turn_journal',
        'ai_usage_scopes',
        'ai_invocations',
        'wiki_operations',
        'wiki_sources',
        'chat_message_inputs',
        'chat_events',
        'chat_attachments',
        'image_generation_requests',
        'image_uploads',
    ];

    public function up(): void
    {
        DB::transaction(function (): void {
            $this->assertTightenable();
            $this->addAgreementKeys();
            $this->replaceChatAgreements();
            $this->requireProjectAndKey();
        });
    }

    public function down(): void
    {
        DB::transaction(function (): void {
            $this->releaseProjectAndKey();
            $this->dropChatAgreements();
        });
    }

    private function assertTightenable(): void
    {
        $violations = [];

        foreach (self::PROJECT_TABLES as $table) {
            $count = DB::table($table)->whereNull('project_id')->count();

            if ($count > 0) {
                $violations[] = $table.'.project_id has '.$count.' null row(s)';
            }
        }

        foreach (self::KEY_TABLES as $table) {
            $count = DB::table($table)->whereNull('api_key_id')->count();

            if ($count > 0) {
                $violations[] = $table.'.api_key_id has '.$count.' null row(s)';
            }
        }

        foreach ($this->agreementQueries() as $label => $sql) {
            $count = (int) DB::selectOne($sql)->violations;

            if ($count > 0) {
                $violations[] = $label.' disagrees with its project in '.$count.' row(s)';
            }
        }

        if ($violations !== []) {
            throw new RuntimeException(
                'Final project tenancy tightening preflight failed and no schema was changed: '.implode('; ', $violations).'.',
            );
        }
    }

    private function agreementQueries(): array
    {
        return [
            'chats.workspace' => 'SELECT count(*) AS violations FROM chats c JOIN workspaces w ON w.id = c.workspace_id WHERE w.project_id IS DISTINCT FROM c.project_id',
            'chats.team' => 'SELECT count(*) AS violations FROM chats c JOIN teams t ON t.id = c.team_id WHERE t.project_id IS DISTINCT FROM c.project_id',
            'teams.orchestrator' => 'SELECT count(*) AS violations FROM teams t JOIN agent_definitions a ON a.id = t.orchestrator_id WHERE a.project_id IS DISTINCT FROM t.project_id',
            'team_agents.team' => 'SELECT count(*) AS violations FROM team_agents ta JOIN teams t ON t.id = ta.team_id WHERE t.project_id IS DISTINCT FROM ta.project_id',
            'team_agents.agent' => 'SELECT count(*) AS violations FROM team_agents ta JOIN agent_definitions a ON a.id = ta.agent_definition_id WHERE a.project_id IS DISTINCT FROM ta.project_id',
            'completions.workspace' => 'SELECT count(*) AS violations FROM completions c JOIN workspaces w ON w.id = c.workspace_id WHERE w.project_id IS DISTINCT FROM c.project_id',
            'completions.chat' => 'SELECT count(*) AS violations FROM completions c JOIN chats ch ON ch.id = c.chat_id WHERE ch.project_id IS DISTINCT FROM c.project_id OR ch.workspace_id IS DISTINCT FROM c.workspace_id',
            'completions.team' => 'SELECT count(*) AS violations FROM completions c JOIN teams t ON t.id = c.team_id WHERE t.project_id IS DISTINCT FROM c.project_id',
            'completions.key' => 'SELECT count(*) AS violations FROM completions c JOIN api_keys k ON k.id = c.api_key_id WHERE k.project_id IS DISTINCT FROM c.project_id',
            'journal.workspace' => 'SELECT count(*) AS violations FROM execution_turn_journal j JOIN workspaces w ON w.id = j.workspace_id WHERE w.project_id IS DISTINCT FROM j.project_id',
            'journal.chat' => 'SELECT count(*) AS violations FROM execution_turn_journal j JOIN chats ch ON ch.id = j.chat_id WHERE ch.project_id IS DISTINCT FROM j.project_id OR ch.workspace_id IS DISTINCT FROM j.workspace_id',
            'journal.team' => 'SELECT count(*) AS violations FROM execution_turn_journal j JOIN teams t ON t.id = j.team_id WHERE t.project_id IS DISTINCT FROM j.project_id',
            'journal.key' => 'SELECT count(*) AS violations FROM execution_turn_journal j JOIN api_keys k ON k.id = j.api_key_id WHERE k.project_id IS DISTINCT FROM j.project_id',
            'usage_scopes.workspace' => 'SELECT count(*) AS violations FROM ai_usage_scopes s JOIN workspaces w ON w.id = s.workspace_id WHERE w.project_id IS DISTINCT FROM s.project_id',
            'usage_scopes.chat' => 'SELECT count(*) AS violations FROM ai_usage_scopes s JOIN chats ch ON ch.id = s.chat_id WHERE ch.project_id IS DISTINCT FROM s.project_id OR ch.workspace_id IS DISTINCT FROM s.workspace_id',
            'usage_scopes.key' => 'SELECT count(*) AS violations FROM ai_usage_scopes s JOIN api_keys k ON k.id = s.api_key_id WHERE k.project_id IS DISTINCT FROM s.project_id',
            'invocations.workspace' => 'SELECT count(*) AS violations FROM ai_invocations i JOIN workspaces w ON w.id = i.workspace_id WHERE w.project_id IS DISTINCT FROM i.project_id',
            'invocations.key' => 'SELECT count(*) AS violations FROM ai_invocations i JOIN api_keys k ON k.id = i.api_key_id WHERE k.project_id IS DISTINCT FROM i.project_id',
            'wiki_operations.workspace' => 'SELECT count(*) AS violations FROM wiki_operations o JOIN workspaces w ON w.id = o.workspace_id WHERE w.project_id IS DISTINCT FROM o.project_id',
            'wiki_operations.key' => 'SELECT count(*) AS violations FROM wiki_operations o JOIN api_keys k ON k.id = o.api_key_id WHERE k.project_id IS DISTINCT FROM o.project_id',
            'wiki_sources.workspace' => 'SELECT count(*) AS violations FROM wiki_sources s JOIN workspaces w ON w.id = s.workspace_id WHERE w.project_id IS DISTINCT FROM s.project_id',
            'wiki_sources.key' => 'SELECT count(*) AS violations FROM wiki_sources s JOIN api_keys k ON k.id = s.api_key_id WHERE k.project_id IS DISTINCT FROM s.project_id',
            'chat_message_inputs.workspace' => 'SELECT count(*) AS violations FROM chat_message_inputs i JOIN workspaces w ON w.id = i.workspace_id WHERE w.project_id IS DISTINCT FROM i.project_id',
            'chat_message_inputs.chat' => 'SELECT count(*) AS violations FROM chat_message_inputs i JOIN chats ch ON ch.id = i.chat_id WHERE ch.project_id IS DISTINCT FROM i.project_id OR ch.workspace_id IS DISTINCT FROM i.workspace_id',
            'chat_message_inputs.key' => 'SELECT count(*) AS violations FROM chat_message_inputs i JOIN api_keys k ON k.id = i.api_key_id WHERE k.project_id IS DISTINCT FROM i.project_id',
            'chat_contexts.workspace' => 'SELECT count(*) AS violations FROM chat_contexts c JOIN workspaces w ON w.id = c.workspace_id WHERE w.project_id IS DISTINCT FROM c.project_id',
            'chat_contexts.chat' => 'SELECT count(*) AS violations FROM chat_contexts c JOIN chats ch ON ch.id = c.chat_id WHERE ch.project_id IS DISTINCT FROM c.project_id OR ch.workspace_id IS DISTINCT FROM c.workspace_id',
            'chat_events.workspace' => 'SELECT count(*) AS violations FROM chat_events e JOIN workspaces w ON w.id = e.workspace_id WHERE w.project_id IS DISTINCT FROM e.project_id',
            'chat_events.chat' => 'SELECT count(*) AS violations FROM chat_events e JOIN chats ch ON ch.id = e.chat_id WHERE ch.project_id IS DISTINCT FROM e.project_id OR ch.workspace_id IS DISTINCT FROM e.workspace_id',
            'chat_events.key' => 'SELECT count(*) AS violations FROM chat_events e JOIN api_keys k ON k.id = e.api_key_id WHERE k.project_id IS DISTINCT FROM e.project_id',
            'chat_events.actor_key' => 'SELECT count(*) AS violations FROM chat_events e JOIN api_keys k ON k.id = e.actor_api_key_id WHERE k.project_id IS DISTINCT FROM e.project_id',
            'chat_attachments.workspace' => 'SELECT count(*) AS violations FROM chat_attachments a JOIN workspaces w ON w.id = a.workspace_id WHERE w.project_id IS DISTINCT FROM a.project_id',
            'chat_attachments.chat' => 'SELECT count(*) AS violations FROM chat_attachments a JOIN chats ch ON ch.id = a.chat_id WHERE ch.project_id IS DISTINCT FROM a.project_id OR ch.workspace_id IS DISTINCT FROM a.workspace_id',
            'chat_attachments.key' => 'SELECT count(*) AS violations FROM chat_attachments a JOIN api_keys k ON k.id = a.api_key_id WHERE k.project_id IS DISTINCT FROM a.project_id',
            'image_generation_requests.key' => 'SELECT count(*) AS violations FROM image_generation_requests r JOIN api_keys k ON k.id = r.api_key_id WHERE k.project_id IS DISTINCT FROM r.project_id',
            'image_uploads.key' => 'SELECT count(*) AS violations FROM image_uploads u JOIN api_keys k ON k.id = u.api_key_id WHERE k.project_id IS DISTINCT FROM u.project_id',
            'image_uploads.request' => 'SELECT count(*) AS violations FROM image_uploads u JOIN image_generation_requests r ON r.id = u.request_id WHERE r.project_id IS DISTINCT FROM u.project_id',
            'media_billing_aggregates.key' => 'SELECT count(*) AS violations FROM media_billing_aggregates m JOIN api_keys k ON k.id = m.api_key_id WHERE k.project_id IS DISTINCT FROM m.project_id',
        ];
    }

    private function addAgreementKeys(): void
    {
        Schema::table('chats', function (Blueprint $table): void {
            $table->unique(['id', 'workspace_id', 'project_id'], 'chats_id_workspace_project_unique');
        });

        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->unique(['id', 'project_id'], 'image_generation_requests_id_project_id_unique');
        });
    }

    private function replaceChatAgreements(): void
    {
        $this->replaceChatForeign('completions', 'restrict');
        $this->replaceChatForeign('execution_turn_journal', 'restrict');
        $this->replaceChatForeign('ai_usage_scopes', 'restrict');
        $this->replaceChatForeign('chat_contexts', 'cascade');
        $this->replaceChatForeign('chat_events', 'cascade');
        $this->replaceChatForeign('chat_message_inputs', 'restrict');
        $this->replaceChatForeign('chat_attachments', 'restrict');

        foreach (['chat_events', 'chat_message_inputs'] as $table) {
            Schema::table($table, function (Blueprint $blueprint) use ($table): void {
                $blueprint->foreign(['workspace_id', 'project_id'], $table.'_workspace_project_foreign')
                    ->references(['id', 'project_id'])
                    ->on('workspaces')
                    ->restrictOnDelete();
            });
        }

        Schema::table('image_uploads', function (Blueprint $table): void {
            $table->dropForeign(['request_id']);
        });

        Schema::table('image_uploads', function (Blueprint $table): void {
            $table->foreign(['request_id', 'project_id'], 'image_uploads_request_project_foreign')
                ->references(['id', 'project_id'])
                ->on('image_generation_requests')
                ->cascadeOnDelete();
        });
    }

    private function replaceChatForeign(string $table, string $onDelete): void
    {
        Schema::table($table, function (Blueprint $blueprint): void {
            $blueprint->dropForeign(['chat_id', 'project_id']);
        });

        Schema::table($table, function (Blueprint $blueprint) use ($table, $onDelete): void {
            $blueprint->foreign(['chat_id', 'workspace_id', 'project_id'], $table.'_chat_workspace_project_foreign')
                ->references(['id', 'workspace_id', 'project_id'])
                ->on('chats')
                ->onDelete($onDelete);
        });
    }

    private function requireProjectAndKey(): void
    {
        foreach (self::PROJECT_TABLES as $table) {
            Schema::table($table, function (Blueprint $blueprint): void {
                $blueprint->string('project_id', 30)->nullable(false)->change();
            });
        }

        foreach (self::KEY_TABLES as $table) {
            Schema::table($table, function (Blueprint $blueprint): void {
                $blueprint->string('api_key_id', 30)->nullable(false)->change();
            });
        }
    }

    private function releaseProjectAndKey(): void
    {
        foreach (self::KEY_TABLES as $table) {
            Schema::table($table, function (Blueprint $blueprint): void {
                $blueprint->string('api_key_id', 30)->nullable()->change();
            });
        }

        foreach (self::PROJECT_TABLES as $table) {
            Schema::table($table, function (Blueprint $blueprint): void {
                $blueprint->string('project_id', 30)->nullable()->change();
            });
        }
    }

    private function dropChatAgreements(): void
    {
        Schema::table('image_uploads', function (Blueprint $table): void {
            $table->dropForeign('image_uploads_request_project_foreign');
        });

        Schema::table('image_uploads', function (Blueprint $table): void {
            $table->foreign('request_id')->references('id')->on('image_generation_requests')->cascadeOnDelete();
        });

        foreach (['chat_events', 'chat_message_inputs'] as $table) {
            Schema::table($table, function (Blueprint $blueprint) use ($table): void {
                $blueprint->dropForeign($table.'_workspace_project_foreign');
            });
        }

        $this->restoreChatForeign('chat_attachments', 'restrict');
        $this->restoreChatForeign('chat_message_inputs', 'restrict');
        $this->restoreChatForeign('chat_events', 'cascade');
        $this->restoreChatForeign('chat_contexts', 'cascade');
        $this->restoreChatForeign('ai_usage_scopes', 'restrict');
        $this->restoreChatForeign('execution_turn_journal', 'restrict');
        $this->restoreChatForeign('completions', 'restrict');

        Schema::table('image_generation_requests', function (Blueprint $table): void {
            $table->dropUnique('image_generation_requests_id_project_id_unique');
        });

        Schema::table('chats', function (Blueprint $table): void {
            $table->dropUnique('chats_id_workspace_project_unique');
        });
    }

    private function restoreChatForeign(string $table, string $onDelete): void
    {
        Schema::table($table, function (Blueprint $blueprint) use ($table): void {
            $blueprint->dropForeign($table.'_chat_workspace_project_foreign');
        });

        Schema::table($table, function (Blueprint $blueprint) use ($onDelete): void {
            $blueprint->foreign(['chat_id', 'project_id'])
                ->references(['id', 'project_id'])
                ->on('chats')
                ->onDelete($onDelete);
        });
    }
};
