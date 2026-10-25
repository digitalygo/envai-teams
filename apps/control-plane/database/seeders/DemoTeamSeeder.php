<?php

declare(strict_types=1);

namespace Database\Seeders;

use Illuminate\Database\Seeder;

final class DemoTeamSeeder extends Seeder
{
    public const string USER_ID = 'usr_01M0SEED000000000000000001';

    public const string ORCHESTRATOR_ID = 'agt_01M0SEED000000000000000001';

    public const string WIKI_AGENT_ID = 'agt_01M0SEED000000000000000002';

    public const string SKILLS_AGENT_ID = 'agt_01M0SEED000000000000000003';

    public const string RESEARCHER_ID = 'agt_01M0SEED000000000000000004';

    public const string TEAM_ID = 'team_01M0SEED000000000000000001';

    public function run(): void
    {
        if (! app()->environment('local')) {
            return;
        }

        $this->call(DemoFixtureSeeder::class);
    }
}
