<?php

declare(strict_types=1);

use App\Rules\CronPrompt;
use Illuminate\Support\Facades\Validator;

describe('Cron prompt validation', function (): void {
    it('rejects Unicode whitespace-only prompts', function (string $prompt): void {
        $errors = [];

        (new CronPrompt)->validate('prompt', $prompt, function (string $message) use (&$errors): void {
            $errors[] = $message;
        });

        expect($errors)->toBe(['The :attribute must not be blank.']);
    })->with([
        'non-breaking space' => "\u{00A0}",
        'em space' => "\u{2003}",
        'ideographic space' => "\u{3000}",
        'next line' => "\u{0085}",
        'mixed Unicode and ASCII whitespace' => "\u{00A0}\u{2003}\u{3000}\u{0085}\t\n ",
    ]);

    it('rejects invalid UTF-8', function (): void {
        $errors = [];

        (new CronPrompt)->validate('prompt', "\xC3\x28", function (string $message) use (&$errors): void {
            $errors[] = $message;
        });

        expect($errors)->toBe(['The :attribute must be a valid UTF-8 string.']);
    });

    it('preserves valid multiline Unicode prompts', function (): void {
        $prompt = "Résumé 東京\nMorning check";
        $validator = Validator::make(['prompt' => $prompt], ['prompt' => [new CronPrompt]]);

        expect($validator->passes())->toBeTrue()
            ->and($validator->validated()['prompt'])->toBe($prompt);
    });

    it('keeps the character and byte limits', function (): void {
        config([
            'envai.crons.prompt_max_characters' => 3,
            'envai.crons.prompt_max_bytes' => 100,
        ]);
        $characterErrors = [];

        (new CronPrompt)->validate('prompt', 'four', function (string $message) use (&$characterErrors): void {
            $characterErrors[] = $message;
        });

        config([
            'envai.crons.prompt_max_characters' => 10,
            'envai.crons.prompt_max_bytes' => 4,
        ]);
        $byteErrors = [];

        (new CronPrompt)->validate('prompt', 'ééé', function (string $message) use (&$byteErrors): void {
            $byteErrors[] = $message;
        });

        expect($characterErrors)->toBe(['The :attribute exceeds the maximum number of characters.'])
            ->and($byteErrors)->toBe(['The :attribute exceeds the maximum size.']);
    });
});
