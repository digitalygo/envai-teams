<?php

declare(strict_types=1);

use App\Actions\v1\System\UpSystemAction;

describe('Health Check Endpoint', function (): void {
    it('returns health status via action handle method', function (): void {
        $action = new UpSystemAction;
        $result = $action->handle();

        expect($result)
            ->toBeArray()
            ->toHaveKey('status')
            ->toHaveKey('timestamp')
            ->toHaveKey('app')
            ->toHaveKey('env');

        expect($result['status'])->toBe('up');
        expect($result['app'])->toBeString();
        expect($result['env'])->toBeString();
    });

    it('returns health status via API endpoint', function (): void {
        $response = $this->getJson('/api/v1/up');

        $response
            ->assertSuccessful()
            ->assertJsonStructure([
                'data' => [
                    'status',
                    'timestamp',
                    'app',
                    'env',
                ],
            ])
            ->assertJsonPath('data.status', 'up');
    });

    it('returns consistent JSON envelope structure', function (): void {
        $response = $this->getJson('/api/v1/up');

        $response
            ->assertSuccessful()
            ->assertJsonStructure([
                'data',
            ]);
    });
});

describe('API Error Handling', function (): void {
    it('returns standardized not found error for API routes', function (): void {
        $response = $this->getJson('/api/v1/nonexistent-endpoint');

        $response
            ->assertNotFound()
            ->assertJsonStructure([
                'error' => [
                    'type',
                    'message',
                ],
            ])
            ->assertJsonPath('error.type', 'not_found');
    });
});
