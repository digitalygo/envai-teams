<?php

declare(strict_types=1);

describe('Admin panel trusted proxy scheme', function (): void {
    it('renders https asset urls when the reverse proxy forwards https', function (): void {
        $response = $this->withServerVariables(['REMOTE_ADDR' => '10.0.0.5'])
            ->withHeaders([
                'Host' => 'api-alpha.envai.it',
                'X-Forwarded-Proto' => 'https',
                'X-Forwarded-Port' => '443',
            ])
            ->get('http://api-alpha.envai.it/admin/login');

        $response->assertOk();

        $html = (string) $response->getContent();

        expect($html)->toContain('https://api-alpha.envai.it/css/filament');
        expect($html)->toContain('https://api-alpha.envai.it/js/filament');
        expect($html)->toContain('https://api-alpha.envai.it/fonts/filament');
        expect($html)->toContain('https://api-alpha.envai.it/livewire');

        expect($html)->not->toContain('http://api-alpha.envai.it/');

        preg_match_all('#https?://api-alpha\.envai\.it/[^"\'\s>]*#', $html, $matches);

        expect($matches[0])->not->toBeEmpty();

        foreach ($matches[0] as $url) {
            expect($url)->toStartWith('https://api-alpha.envai.it/');
        }
    });

    it('keeps local http asset urls when no forwarded https headers are present', function (): void {
        $response = $this->withServerVariables(['REMOTE_ADDR' => '127.0.0.1'])
            ->get('http://api-alpha.envai.it/admin/login');

        $response->assertOk();

        $html = (string) $response->getContent();

        expect($html)->toContain('http://api-alpha.envai.it/css/filament');
        expect($html)->toContain('http://api-alpha.envai.it/js/filament');
        expect($html)->toContain('http://api-alpha.envai.it/livewire');

        expect($html)->not->toContain('https://api-alpha.envai.it/');
    });
});
