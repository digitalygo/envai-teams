<?php

declare(strict_types=1);

namespace App\Filament\Resources\ApiKeys\Pages;

use App\Filament\Resources\ApiKeys\ApiKeyResource;
use App\Models\ApiKey;
use App\Models\User;
use App\Services\Auth\ApiKeyService;
use Filament\Actions\CreateAction;
use Filament\Facades\Filament;
use Filament\Forms\Components\Select;
use Filament\Forms\Components\TextInput;
use Filament\Resources\Pages\ManageRecords;
use Livewire\Component;

class ManageApiKeys extends ManageRecords
{
    protected static string $resource = ApiKeyResource::class;

    protected function getHeaderActions(): array
    {
        return [
            CreateAction::make()
                ->label('Create api key')
                ->modalHeading('Create api key')
                ->modalDescription('The token is shown only once, immediately after creation. Copy it before closing.')
                ->createAnother(false)
                ->form([
                    TextInput::make('name')
                        ->label('Name')
                        ->required()
                        ->maxLength(255),
                    Select::make('expires_in')
                        ->label('Expiration')
                        ->options([
                            '30d' => '30 days',
                            '90d' => '90 days',
                            '1y' => '1 year',
                            'never' => 'never expires',
                        ])
                        ->default('30d')
                        ->required(),
                ])
                ->using(function (array $data, Component $livewire): ApiKey {
                    $user = Filament::auth()->user();

                    abort_unless($user instanceof User, 403);

                    [$apiKey, $token] = app(ApiKeyService::class)->create(
                        $user,
                        (string) $data['name'],
                        ['completions:write'],
                        (string) $data['expires_in'],
                    );

                    $livewire->dispatch('api-key-created', token: $token);

                    return $apiKey;
                }),
        ];
    }
}
