<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

class ChatCronGuard extends Model
{
    use HasFactory, HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'cgd';
    }

    protected $fillable = [
        'cron_id',
        'protected_chat_id',
    ];

    public function cron(): BelongsTo
    {
        return $this->belongsTo(ChatCron::class, 'cron_id');
    }

    public function protectedChat(): BelongsTo
    {
        return $this->belongsTo(Chat::class, 'protected_chat_id');
    }
}
