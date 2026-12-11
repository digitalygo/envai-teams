<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\ProjectSkill;

use Illuminate\Http\Resources\Json\ResourceCollection;

final class ProjectSkillCollection extends ResourceCollection
{
    public $collects = ProjectSkillResource::class;
}
