<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use Symfony\Component\Process\Process;

final class AudioPreparer
{
    public function prepare(string $inputPath, string $format, ?\Closure $heartbeat = null): ConvertedDocument
    {
        $probe = $this->probe($inputPath, $heartbeat);
        $streams = array_values(array_filter($probe['streams'] ?? [], fn (array $stream) => ($stream['codec_type'] ?? null) === 'audio'));
        if ($streams === []) {
            throw new ConversionException('audio_track_missing');
        }
        $startTimes = array_map(fn (array $stream) => (float) ($stream['start_time'] ?? 0), $streams);
        $origin = min($startTimes);
        $metadata = ['conversion_mode' => 'audio_only', 'visual_analysis' => false, 'audio_track_count' => count($streams), 'source_audio_codecs' => array_column($streams, 'codec_name'), 'source_audio_channels' => array_column($streams, 'channels'), 'source_audio_start_times' => $startTimes, 'timeline_offset_seconds' => (string) $origin, 'track_policy' => 'all_audio_tracks_mixed', 'duration_provenance' => 'local_probe'];
        $path = TemporaryDocument::create();
        try {
            if ($format === 'mp3') {
                if (count($streams) !== 1 || ($streams[0]['codec_name'] ?? null) !== 'mp3') {
                    throw new ConversionException('invalid_mp3_audio');
                }
                $input = fopen($inputPath, 'rb');
                $output = fopen($path, 'wb');
                try {
                    if (stream_copy_to_stream($input, $output) !== filesize($inputPath)) {
                        throw new ConversionException('audio_copy_failed', true);
                    }
                } finally {
                    fclose($input);
                    fclose($output);
                }
                $metadata['normalization'] = 'none';
                $metadata['media_type'] = 'audio/mpeg';
            } elseif ($format === 'mp4') {
                $arguments = [(string) config('wiki_conversion.ffmpeg', 'ffmpeg'), '-nostdin', '-v', 'error', '-protocol_whitelist', 'file,pipe', '-i', $inputPath, '-vn', '-sn', '-dn'];
                if (count($streams) > 1) {
                    $filters = [];
                    $inputs = '';
                    foreach ($startTimes as $index => $startTime) {
                        $delay = (int) round(($startTime - $origin) * 1000);
                        $filters[] = '[0:a:'.$index.']asetpts=PTS-STARTPTS,adelay=delays='.$delay.':all=1[track'.$index.']';
                        $inputs .= '[track'.$index.']';
                    }
                    $filters[] = $inputs.'amix=inputs='.count($streams).':duration=longest:dropout_transition=0:normalize=1[audio]';
                    $arguments = [...$arguments, '-filter_complex', implode(';', $filters), '-map', '[audio]'];
                } else {
                    $arguments = [...$arguments, '-map', '0:a:0'];
                }
                $process = new Process([...$arguments, '-map_metadata', '-1', '-ac', '1', '-ar', '16000', '-c:a', 'flac', '-f', 'flac', '-y', $path]);
                $process->setTimeout(null);
                $this->run($process, $heartbeat);
                if (! $process->isSuccessful()) {
                    throw new ConversionException('audio_extraction_failed');
                }
                $probe = $this->probe($path, $heartbeat);
                $metadata['normalization'] = 'flac_mono_16000hz';
                $metadata['media_type'] = 'audio/flac';
            } else {
                throw new ConversionException('unsupported_audio_format');
            }
            $duration = $probe['format']['duration'] ?? null;
            if (! is_numeric($duration) || ! is_finite((float) $duration) || (float) $duration < 0.1 || filesize($path) === 0) {
                throw new ConversionException('audio_duration_unusable');
            }
            $metadata['duration_seconds'] = (string) $duration;
            $metadata['prepared_bytes'] = filesize($path);
            $metadata['prepared_sha256'] = hash_file('sha256', $path);
        } catch (\Throwable $exception) {
            unlink($path);
            throw $exception;
        }

        return new ConvertedDocument($path, $metadata);
    }

    private function probe(string $path, ?\Closure $heartbeat): array
    {
        $process = new Process([(string) config('wiki_conversion.ffprobe', 'ffprobe'), '-v', 'error', '-protocol_whitelist', 'file,pipe', '-show_streams', '-show_format', '-of', 'json', $path]);
        $process->setTimeout(null);
        $this->run($process, $heartbeat);
        if (! $process->isSuccessful()) {
            throw new ConversionException('audio_probe_failed');
        }
        try {
            return json_decode($process->getOutput(), true, 32, JSON_THROW_ON_ERROR);
        } catch (\JsonException) {
            throw new ConversionException('audio_probe_invalid');
        }
    }

    private function run(Process $process, ?\Closure $heartbeat): void
    {
        $process->start();
        try {
            while ($process->isRunning()) {
                if ($heartbeat !== null) {
                    $heartbeat();
                }
                usleep(250000);
            }
        } catch (\Throwable $exception) {
            $process->stop(1);
            throw $exception;
        }
    }
}
