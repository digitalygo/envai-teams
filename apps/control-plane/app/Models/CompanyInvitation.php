<?php

declare(strict_types=1);

namespace App\Models;

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Casts\Attribute;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

class CompanyInvitation extends Model
{
    use HasFactory, HasPrefixedUlid;

    protected $fillable = [
        'email',
        'role',
        'token_hash',
        'expires_at',
        'status',
        'accepted_user_id',
        'accepted_at',
        'invited_by_user_id',
    ];

    protected $hidden = [
        'token_hash',
    ];

    protected $attributes = [
        'status' => 'pending',
    ];

    public static function prefix(): string
    {
        return 'inv';
    }

    public function company(): BelongsTo
    {
        return $this->belongsTo(Company::class);
    }

    public function invitedBy(): BelongsTo
    {
        return $this->belongsTo(User::class, 'invited_by_user_id');
    }

    public function acceptedUser(): BelongsTo
    {
        return $this->belongsTo(User::class, 'accepted_user_id');
    }

    protected function casts(): array
    {
        return [
            'role' => CompanyRole::class,
            'status' => CompanyInvitationStatus::class,
            'expires_at' => 'datetime',
            'accepted_at' => 'datetime',
        ];
    }

    protected function email(): Attribute
    {
        return Attribute::make(
            set: static fn (string $value): string => mb_strtolower(trim($value)),
        );
    }
}
