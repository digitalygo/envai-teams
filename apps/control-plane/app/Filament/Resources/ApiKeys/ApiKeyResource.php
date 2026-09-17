<?php

declare(strict_types=1);

namespace App\Filament\Resources\ApiKeys;

use App\Filament\Resources\ApiKeys\Pages\ManageApiKeys;
use App\Models\ApiKey;
use App\Models\User;
use App\Services\Auth\ApiKeyService;
use BackedEnum;
use Filament\Actions\Action;
use Filament\Facades\Filament;
use Filament\Resources\Resource;
use Filament\Schemas\Schema;
use Filament\Support\Icons\Heroicon;
use Filament\Tables\Columns\TextColumn;
use Filament\Tables\Table;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\Gate;

class ApiKeyResource extends Resource
{
    protected static ?string $model = ApiKey::class;

    protected static string|BackedEnum|null $navigationIcon = Heroicon::OutlinedKey;

    protected static ?string $modelLabel = 'api key';

    protected static ?string $navigationLabel = 'Api keys';

    public static function form(Schema $schema): Schema
    {
        return $schema->components([]);
    }

    public static function table(Table $table): Table
    {
        return $table
            ->recordTitleAttribute('name')
            ->columns([
                TextColumn::make('name')
                    ->label('Name')
                    ->searchable(),
                TextColumn::make('status')
                    ->label('Status')
                    ->badge()
                    ->color(fn (string $state): string => match ($state) {
                        'active' => 'success',
                        'expired' => 'warning',
                        'revoked' => 'danger',
                    }),
                TextColumn::make('scopes')
                    ->label('Scopes')
                    ->badge(),
                TextColumn::make('created_at')
                    ->label('Created at')
                    ->dateTime()
                    ->sortable(),
                TextColumn::make('expires_at')
                    ->label('Expires at')
                    ->dateTime()
                    ->placeholder('never expires'),
                TextColumn::make('revoked_at')
                    ->label('Revoked at')
                    ->dateTime()
                    ->placeholder('not revoked'),
            ])
            ->recordActions([
                Action::make('revoke')
                    ->label('Revoke')
                    ->icon(Heroicon::OutlinedXCircle)
                    ->color('danger')
                    ->requiresConfirmation()
                    ->modalHeading('Revoke api key')
                    ->modalDescription('The key stops working immediately. The record is kept for auditing.')
                    ->modalSubmitActionLabel('Revoke')
                    ->visible(fn (ApiKey $record): bool => $record->status === 'active')
                    ->action(function (ApiKey $record): void {
                        $user = Filament::auth()->user();

                        abort_unless($user instanceof User, 403);

                        $apiKey = ApiKey::query()
                            ->where('user_id', $user->getKey())
                            ->whereKey($record->getKey())
                            ->firstOrFail();

                        Gate::forUser($user)->authorize('delete', $apiKey);

                        app(ApiKeyService::class)->revoke($apiKey);
                    }),
            ])
            ->toolbarActions([]);
    }

    public static function getEloquentQuery(): Builder
    {
        return parent::getEloquentQuery()->where('user_id', Auth::guard('web')->id());
    }

    public static function getPages(): array
    {
        return [
            'index' => ManageApiKeys::route('/'),
        ];
    }
}
