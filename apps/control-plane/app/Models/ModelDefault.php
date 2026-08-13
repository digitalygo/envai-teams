<?php

declare(strict_types=1);

namespace App\Models;

use Database\Factories\ModelDefaultFactory;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

class ModelDefault extends Model
{
    /** @use HasFactory<ModelDefaultFactory> */
    use HasFactory;

    protected $primaryKey = 'role';

    public $incrementing = false;

    protected $keyType = 'string';

    protected $table = 'models_defaults';

    /**
     * @var list<string>
     */
    protected $fillable = [
        'role',
        'model_id',
    ];

    public function model(): BelongsTo
    {
        return $this->belongsTo(LlmModel::class, 'model_id');
    }
}
