#!/usr/bin/env sh
# Run in the digest-pinned FrankenPHP image. The kit installs GD, EXIF and Composer first.
set -eu
cd "$(dirname "$0")/php"
mkdir -p ../fixtures
composer install --no-interaction --no-progress --quiet
composer install --working-dir=laravel --no-interaction --no-progress --quiet
php generate.php image
php generate.php laravel
