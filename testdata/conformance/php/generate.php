<?php

declare(strict_types=1);

use Composer\InstalledVersions;
use Intervention\Image\ImageManager;
use Intervention\Image\Interfaces\ImageInterface;
use Intervention\Image\Interfaces\EncodedImageInterface;
use Intervention\Image\Drivers\Gd\Driver;
use Intervention\Image\Laravel\Facades\Image as ImageFacade;
use Intervention\Image\Laravel\ImageResponseFactory;

$group = $argv[1];
require __DIR__ . ($group === 'laravel' ? '/laravel' : '') . '/vendor/autoload.php';

function env(string $key, mixed $default): mixed
{
    return $default;
}

function source(string $pattern, string $format): string
{
    $output = dirname(__DIR__) . '/fixtures/' . $pattern . '-' . $format . '.bin';
    if ($format === 'animated') {
        $manager = new ImageManager(Driver::class);
        $bytes = (string) $manager->animate(static function ($animation) use ($manager): void {
            $animation->add($manager->create(24, 16)->fill('507896'), 0.1);
            $animation->add($manager->create(24, 16)->fill('e02040'), 0.3);
        })->toGif();
        file_put_contents($output, $bytes);
        return $bytes;
    }

    [$width, $height] = $pattern === 'textured' ? [40, 30] : [24, 16];
    $gd = imagecreatetruecolor($width, $height);
    imagealphablending($gd, false);
    imagesavealpha($gd, true);
    for ($y = 0; $y < $height; ++$y) {
        for ($x = 0; $x < $width; ++$x) {
            $value = match ($pattern) {
                'checker' => ((intdiv($x, 6) + intdiv($y, 4)) % 2 === 0 ? 48 : 192) * 0x010101,
                'gradient' => ($x * 7 << 16) | ($y * 9 << 8) | (($x + $y) * 5),
                'alpha' => 0x40507896,
                // A luma gradient plus high frequencies so lossy quality has measurable effects.
                'textured' => (40 + 2 * $x + 3 * $y + ($x * 17 + $y * 13 + $x * $y) % 40) * 0x010101,
                default => 0x507896,
            };
            imagesetpixel($gd, $x, $y, $value);
        }
    }

    ob_start();
    match ($format) {
        'png' => imagepng($gd),
        'jpeg', 'exif' => imagejpeg($gd, null, 98),
        'gif' => imagegif($gd),
        'webp' => imagewebp($gd, null, IMG_WEBP_LOSSLESS),
    };
    $bytes = ob_get_clean();
    if ($format === 'exif') {
        // A synthetic TIFF IFD with a single Orientation=6 tag.
        $exif = "Exif\0\0II" . pack('vVvvvVvV', 42, 8, 1, 0x112, 3, 1, 6, 0);
        // The inline SHORT has two bytes of padding before the next IFD pointer.
        $exif = substr($exif, 0, 26) . "\0\0" . substr($exif, 26);
        $bytes = substr($bytes, 0, 2) . "\xff\xe1" . pack('n', strlen($exif) + 2) . $exif . substr($bytes, 2);
    }

    file_put_contents($output, $bytes);
    return $bytes;
}

function facts(EncodedImageInterface $encoded): array
{
    return binaryFacts((string) $encoded, $encoded->mediaType());
}

function binaryFacts(string $bytes, string $mime): array
{
    $gd = imagecreatefromstring($bytes);
    $w = imagesx($gd);
    $h = imagesy($gd);
    $samples = [];
    foreach ([[0, 0], [$w-1, 0], [intdiv($w, 2), intdiv($h, 2)], [0, $h-1], [$w-1, $h-1]] as [$x, $y]) {
        $rgba = imagecolorsforindex($gd, imagecolorat($gd, $x, $y));
        $samples[] = [$rgba['red'], $rgba['green'], $rgba['blue'], (int) round((127 - $rgba['alpha']) * 255 / 127)];
    }
    return ['width' => $w, 'height' => $h, 'aspect' => $w / $h, 'mime' => $mime, 'samples' => $samples];
}

function runV3(array $case): array
{
    $manager = new ImageManager(Driver::class, autoOrientation: $case['auto_orientation'] ?? true, decodeAnimation: $case['decode_animation'] ?? true);
    if ($case['op'] === 'defaults') {
        $config = $manager->driver()->config();
        return [
            'auto_orientation' => $config->autoOrientation,
            'decode_animation' => $config->decodeAnimation,
            'blending_color' => $config->blendingColor,
            'strip' => $config->strip,
            'driver' => get_class($manager->driver()),
        ];
    }

    $image = $case['op'] === 'create'
        ? $manager->create(24, 16)
        : $manager->read(source($case['pattern'] ?? 'checker', $case['input'] ?? 'png'));
    $args = $case['args'] ?? [];
    match ($case['op']) {
        'create', 'read', 'encode' => null,
        'place' => $image->place($manager->create(6, 4)->fill('e02040'), ...$args),
        default => $image->{$case['op']}(...$args),
    };

    $format = $case['format'] ?? 'png';
    $encoded = match ($format) {
        'png' => $image->toPng(),
        'jpeg' => $image->toJpeg(quality: $case['quality']),
        'webp' => $image->toWebp(quality: $case['quality']),
        'gif' => $image->toGif(),
        'bmp' => $image->toBitmap(),
        'auto' => $image->encode(),
    };

    $result = facts($encoded);
    if ($case['op'] === 'read') {
        $result['input_mime'] = (string) $image->origin()->mediaType();
        $result['frame_count'] = count($image);
        $result['animated'] = $image->isAnimated();
    }
    if (($case['input'] ?? '') === 'animated') {
        $frames = iterator_to_array($manager->read((string) $encoded));
        $result['encoded_delays_ms'] = array_values(array_map(
            static fn ($frame) => (int) round($frame->delay() * 1000),
            $frames,
        ));
    }
    if ($case['op'] === 'encode') {
        $result['byte_size'] = $encoded->size();
        $result['data_uri_prefix'] = explode(',', $encoded->toDataUri(), 2)[0] . ',';
    }
    return $result;
}

function runLaravel(array $case): array
{
    $path = (new ReflectionClass(ImageFacade::class))->getFileName();
    $config = require dirname($path, 3) . '/config/intervention-image.php';
    $manager = new ImageManager($config['driver'], ...$config['options']);
    $bindings = new Illuminate\Container\Container();
    $bindings->instance(ImageFacade::BINDING, $manager);
    ImageFacade::setFacadeApplication($bindings);
    return match ($case['op']) {
        'defaults' => $config,
        'response' => (static function () use ($case): array {
            $source = source('flat', 'png');
            $file = dirname(__DIR__) . '/fixtures/flat-png.bin';
            $image = match ($case['args'][0]) {
                'source' => ImageFacade::decodeBinary($source),
                'path' => ImageFacade::decodePath($file),
                'stream' => ImageFacade::decodeStream(fopen($file, 'rb')),
                'base64' => ImageFacade::decodeBase64(base64_encode($source)),
                'data-uri' => ImageFacade::decodeDataUri('data:image/png;base64,' . base64_encode($source)),
                'file-info' => ImageFacade::decodeSplFileInfo(new SplFileInfo($file)),
                'created' => ImageFacade::createImage(24, 16)->fill('507896'),
            };
            $response = ImageResponseFactory::make($image, $case['args'][1]);
            return ['status' => $response->getStatusCode()] +
                binaryFacts($response->getContent(), $response->headers->get('Content-Type'));
        })(),
    };
}

$root = dirname(__DIR__);
$cases = json_decode(file_get_contents("$root/cases/$group.json"), true, flags: JSON_THROW_ON_ERROR);
$out = [];
foreach ($cases['cases'] as $case) {
    $out[] = ['id' => $case['id'], 'out' => $group === 'laravel' ? runLaravel($case) : runV3($case)];
}
$versions = [];
foreach (InstalledVersions::getInstalledPackages() as $package) {
    if (!str_starts_with($package, 'bowerbird-si/') && InstalledVersions::getPrettyVersion($package) !== null) {
        $versions[$package] = InstalledVersions::getPrettyVersion($package);
    }
}
ksort($versions);

$fixture = [
    'generated_by' => [
        'generator' => 'conformance/php/generate.php',
        'php' => PHP_VERSION,
        'extensions' => ['gd' => GD_VERSION, 'exif' => phpversion('exif')],
        'packages' => $versions,
    ],
    'group' => $group,
    'cases' => $out,
];
file_put_contents("$root/fixtures/$group.json", json_encode($fixture, JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_THROW_ON_ERROR) . "\n");
