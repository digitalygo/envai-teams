FROM docker.io/library/composer:2.10.3@sha256:2cf275428757e5435a667bfc0d038b14520ca02be2b1b70d44a05c8c19e2de48 AS composer

FROM docker.io/library/php:8.5.13-cli@sha256:feab1da432e89e2de60c795400be1f4b00d6bc76f50c79c0692c186fa3cce0b1

COPY --from=composer /usr/bin/composer /usr/bin/composer

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        docker-cli \
        docker-compose \
        ffmpeg \
        fonts-dejavu-core \
        git \
        libfreetype6-dev \
        libicu-dev \
        libjpeg62-turbo-dev \
        libpng-dev \
        libpq-dev \
        libwebp-dev \
        libzip-dev \
        poppler-utils \
        python3 \
        python3-reportlab \
        qpdf \
        unzip \
    && docker-php-ext-configure gd --with-freetype --with-jpeg --with-webp \
    && docker-php-ext-install -j"$(nproc)" bcmath gd intl pcntl pdo_pgsql pgsql zip \
    && curl -fsSL https://pecl.php.net/get/redis-6.3.0.tgz -o /tmp/redis.tgz \
    && echo '0d5141f634bd1db6c1ddcda053d25ecf2c4fc1c395430d534fd3f8d51dd7f0b5  /tmp/redis.tgz' | sha256sum -c - \
    && mkdir -p /usr/src/php/ext/redis \
    && tar -xzf /tmp/redis.tgz -C /usr/src/php/ext/redis --strip-components=1 \
    && docker-php-ext-install -j"$(nproc)" redis \
    && printf 'memory_limit = 1G\n' > /usr/local/etc/php/conf.d/99-ci.ini \
    && php -r 'exit(PHP_VERSION === "8.5.13" && ini_get("memory_limit") === "1G" ? 0 : 1);' \
    && for extension in gd pdo_pgsql pgsql sqlite3 pdo_sqlite mbstring xml xmlreader dom zip bcmath sodium intl pcntl redis; do \
        if ! php -m | grep -qx "$extension"; then \
            printf 'Missing required PHP extension: %s\n' "$extension" >&2; \
            exit 1; \
        fi; \
    done \
    && rm -rf /var/lib/apt/lists/* /tmp/redis.tgz
