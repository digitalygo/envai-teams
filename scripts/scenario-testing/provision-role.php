<?php

declare(strict_types=1);

function readScenarioDatabasePassword(string $path): string
{
    if (! is_file($path) || is_link($path) || (fileperms($path) & 0077) !== 0) {
        throw new RuntimeException('Scenario database passwords require private regular files.');
    }

    $password = file_get_contents($path);

    if ($password === false || preg_match('/^[a-f0-9]{64}$/D', trim($password)) !== 1) {
        throw new RuntimeException('The scenario database password must be a generated 32-byte secret.');
    }

    return trim($password);
}

function provisionScenarioRuntimeRole(PDO $connection, string $password): void
{
    if (preg_match('/^[a-f0-9]{64}$/D', $password) !== 1) {
        throw new RuntimeException('The scenario database password must be a generated 32-byte secret.');
    }

    try {
        $quotedPassword = $connection->quote($password);
        $database = str_replace('"', '""', $connection->query('SELECT current_database()')->fetchColumn());
        $exists = $connection->query("SELECT 1 FROM pg_roles WHERE rolname = 'scenario_gateway'")->fetchColumn();

        if ($exists === false) {
            $connection->exec('CREATE ROLE scenario_gateway LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '.$quotedPassword);
        }

        $connection->exec('GRANT CONNECT ON DATABASE "'.$database.'" TO scenario_gateway');
        $connection->exec('GRANT USAGE ON SCHEMA public TO scenario_gateway');
        $connection->exec('REVOKE CREATE ON SCHEMA public FROM PUBLIC, scenario_gateway');
        $connection->exec('GRANT SELECT ON chats, workspaces, teams, agent_definitions, team_agents, models_defaults, models, project_tools, project_skills, api_keys, projects, companies TO scenario_gateway');
        $connection->exec('GRANT SELECT (id, algorithm, public_key, execution_private_key_envelope, is_active, activated_at, created_at, updated_at) ON signing_keys TO scenario_gateway');
        $connection->exec('GRANT UPDATE (title, updated_at) ON chats TO scenario_gateway');
        $connection->exec('GRANT INSERT ON chat_events TO scenario_gateway');
        $connection->exec('GRANT SELECT (chat_id, seq) ON chat_events TO scenario_gateway');
        $connection->exec('GRANT SELECT, INSERT, UPDATE ON chat_contexts, completions, ai_invocations, ai_usage_scopes, execution_turn_journal, chat_message_inputs, chat_attachments, wiki_operations, wiki_sources, wiki_operation_files, wiki_file_attempts TO scenario_gateway');
        $connection->exec('GRANT SELECT, UPDATE ON wiki_workspace_state TO scenario_gateway');
        $connection->exec('GRANT SELECT, INSERT ON usage_cost_observations, wiki_classifications TO scenario_gateway');
    } catch (Throwable) {
        throw new RuntimeException('Unable to provision the restricted scenario database role.');
    }
}

if (realpath($argv[0] ?? '') === __FILE__) {
    try {
        $connection = new PDO('pgsql:host=pgsql;port=5432;dbname=scenario', 'scenario_owner', readScenarioDatabasePassword('/scenario/database-password'));
        provisionScenarioRuntimeRole($connection, readScenarioDatabasePassword('/scenario/runtime-database-password'));
    } catch (Throwable) {
        fwrite(STDERR, "Unable to provision the restricted scenario database role.\n");
        exit(1);
    }
}
