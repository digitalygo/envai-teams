<?php

declare(strict_types=1);

use App\Actions\v1\ChatCron\ToolChatCronAction;
use App\Actions\v1\ChatCronOccurrence\AdmitChatCronOccurrenceAction;
use App\Actions\v1\ChatCronOccurrence\ResolveChatCronOccurrenceAction;
use Illuminate\Support\Facades\Route;

Route::post('/v1/crons/tool', ToolChatCronAction::class);
Route::post('/v1/crons/occurrences/{occurrence}/resolve', ResolveChatCronOccurrenceAction::class);
Route::post('/v1/crons/occurrences/{occurrence}/admit', AdmitChatCronOccurrenceAction::class);
