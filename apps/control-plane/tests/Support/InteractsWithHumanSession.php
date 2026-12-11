<?php

declare(strict_types=1);

namespace Tests\Support;

use Illuminate\Testing\TestResponse;

trait InteractsWithHumanSession
{
    private ?string $humanCsrfToken = null;

    private ?string $humanSessionId = null;

    protected function useDatabaseSessionsWithCsrf(): void
    {
        $this->useHumanSessionDriver('database');
    }

    protected function useHumanSessionDriver(string $driver): void
    {
        config(['session.driver' => $driver]);
        $this->app['env'] = 'local';
        $this->withCredentials();
    }

    protected function bootstrapHumanSession(): TestResponse
    {
        $response = $this->getJson('/api/v1/auth/csrf');
        $this->captureHumanSession($response);

        return $response;
    }

    protected function postWithHumanCsrf(string $uri, array $data = []): TestResponse
    {
        return $this->postWithHumanCsrfToken($uri, $data, $this->humanCsrfToken);
    }

    protected function postWithHumanCsrfToken(string $uri, array $data, ?string $csrfToken): TestResponse
    {
        $this->withoutHeader('X-CSRF-TOKEN');

        if ($csrfToken !== null) {
            $this->withHeader('X-CSRF-TOKEN', $csrfToken);
        }

        try {
            $response = $this->postJson($uri, $data);
        } finally {
            $this->withoutHeader('X-CSRF-TOKEN');
        }

        $this->captureHumanSession($response);

        return $response;
    }

    protected function deleteWithHumanCsrf(string $uri): TestResponse
    {
        return $this->deleteWithHumanCsrfToken($uri, $this->humanCsrfToken);
    }

    protected function deleteWithHumanCsrfToken(string $uri, ?string $csrfToken): TestResponse
    {
        $this->withoutHeader('X-CSRF-TOKEN');

        if ($csrfToken !== null) {
            $this->withHeader('X-CSRF-TOKEN', $csrfToken);
        }

        try {
            $response = $this->deleteJson($uri);
        } finally {
            $this->withoutHeader('X-CSRF-TOKEN');
        }

        $this->captureHumanSession($response);

        return $response;
    }

    protected function getWithHumanSession(string $uri): TestResponse
    {
        $this->app['auth']->forgetGuards();

        $response = $this->getJson($uri);
        $this->captureHumanSession($response);

        return $response;
    }

    protected function humanCsrfToken(): ?string
    {
        return $this->humanCsrfToken;
    }

    protected function humanSessionId(): ?string
    {
        return $this->humanSessionId;
    }

    private function captureHumanSession(TestResponse $response): void
    {
        $sessionCookie = $response->getCookie((string) config('session.cookie'));

        if ($sessionCookie !== null) {
            $this->humanSessionId = (string) $sessionCookie->getValue();
            $this->withCookie((string) config('session.cookie'), (string) $sessionCookie->getValue());
        }

        $csrfCookie = $response->getCookie('XSRF-TOKEN');

        if ($csrfCookie !== null) {
            $this->humanCsrfToken = (string) $csrfCookie->getValue();
        }
    }
}
