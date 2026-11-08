<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Chat;
use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Support\Str;

describe('HasPrefixedUlid', function (): void {
    it('generates usr_ prefixed string IDs for User', function (): void {
        $user = User::factory()->create();

        $id = $user->getKey();

        expect($id)->toBeString();
        expect($id)->toStartWith('usr_');
        expect($id)->toHaveLength(30);
        expect(strlen($id))->toBe(30);

        $ulidPart = substr($id, 4);
        expect(Str::isUlid($ulidPart))->toBeTrue();
    });

    it('generates igr_ prefixed string IDs for ImageGenerationRequestRecord', function (): void {
        $record = ImageGenerationRequestRecord::factory()->create();

        $id = $record->getKey();

        expect($id)->toBeString();
        expect($id)->toStartWith('igr_');
        expect($id)->toHaveLength(30);

        $ulidPart = substr($id, 4);
        expect(Str::isUlid($ulidPart))->toBeTrue();
    });

    it('generates ipe_ prefixed string IDs for ImageGenerationProviderEvent', function (): void {
        $id = (new ImageGenerationProviderEvent)->newUniqueId();

        expect($id)->toBeString();
        expect($id)->toStartWith('ipe_');
        expect($id)->toHaveLength(30);

        $ulidPart = substr($id, 4);
        expect(Str::isUlid($ulidPart))->toBeTrue();
    });

    it('generates ide_ prefixed string IDs for ImageGenerationDeliveryEvent', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();

        $event = new ImageGenerationDeliveryEvent;
        $event->request_id = $request->getKey();
        $event->save();

        $id = $event->getKey();

        expect($id)->toBeString();
        expect($id)->toStartWith('ide_');
        expect($id)->toHaveLength(30);

        $ulidPart = substr($id, 4);
        expect(Str::isUlid($ulidPart))->toBeTrue();
    });

    it('generates upl_ prefixed string IDs for ImageUploadRecord', function (): void {
        $upload = ImageUploadRecord::factory()->create([
            'disk' => 'local',
            'file_path' => 'uploads/test.png',
            'mime_type' => 'image/png',
            'size' => 100,
            'original_filename' => 'test.png',
            'expires_at' => now()->addDay(),
        ]);

        $id = $upload->getKey();

        expect($id)->toBeString();
        expect($id)->toStartWith('upl_');
        expect($id)->toHaveLength(30);

        $ulidPart = substr($id, 4);
        expect(Str::isUlid($ulidPart))->toBeTrue();
    });

    it('generates wsp_ prefixed string IDs for Workspace', function (): void {
        $workspace = Workspace::factory()->create();

        $id = $workspace->getKey();

        expect($id)->toBeString();
        expect($id)->toStartWith('wsp_');
        expect($id)->toHaveLength(30);

        $ulidPart = substr($id, 4);
        expect(Str::isUlid($ulidPart))->toBeTrue();
    });

    it('generates cht_ prefixed string IDs for Chat', function (): void {
        $chat = Chat::factory()->create();

        $id = $chat->getKey();

        expect($id)->toBeString();
        expect($id)->toStartWith('cht_');
        expect($id)->toHaveLength(30);

        $ulidPart = substr($id, 4);
        expect(Str::isUlid($ulidPart))->toBeTrue();
    });

    it('generates agt_ prefixed string IDs for AgentDefinition', function (): void {
        $agent = AgentDefinition::factory()->create();

        $id = $agent->getKey();

        expect($id)->toBeString();
        expect($id)->toStartWith('agt_');
        expect($id)->toHaveLength(30);

        $ulidPart = substr($id, 4);
        expect(Str::isUlid($ulidPart))->toBeTrue();
    });

    it('generates team_ prefixed string IDs for Team', function (): void {
        $team = Team::factory()->create();

        $id = $team->getKey();

        expect($id)->toBeString();
        expect($id)->toStartWith('team_');
        expect($id)->toHaveLength(31);

        $ulidPart = substr($id, 5);
        expect(Str::isUlid($ulidPart))->toBeTrue();
    });
});
