<?php

declare(strict_types=1);

namespace App\Models;

use App\Enums\CompanyRole;
use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\Pivot;

class CompanyMembership extends Pivot
{
    use HasFactory, HasPrefixedUlid;

    protected $table = 'company_memberships';

    public static function prefix(): string
    {
        return 'cmb';
    }

    public function company(): BelongsTo
    {
        return $this->belongsTo(Company::class);
    }

    public function user(): BelongsTo
    {
        return $this->belongsTo(User::class);
    }

    protected function casts(): array
    {
        return [
            'role' => CompanyRole::class,
        ];
    }
}
