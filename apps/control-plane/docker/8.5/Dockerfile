FROM ubuntu:24.04

LABEL maintainer="Taylor Otwell"

ARG WWWGROUP
ARG NODE_VERSION=24
ARG MYSQL_CLIENT="mysql-client"
ARG POSTGRES_VERSION=18
ARG PHP_APT_VERSION="8.5.12-1+ubuntu24.04.1+deb.sury.org+1"
ARG PHP_REDIS_APT_VERSION="6.3.0-2+ubuntu24.04.1+deb.sury.org+1"

WORKDIR /var/www/html

ENV DEBIAN_FRONTEND=noninteractive
ENV TZ=UTC
ENV SUPERVISOR_PHP_COMMAND="/usr/bin/php -d variables_order=EGPCS /var/www/html/artisan serve --host=0.0.0.0 --port=80"
ENV SUPERVISOR_PHP_USER="sail"
ENV PLAYWRIGHT_BROWSERS_PATH=0

RUN ln -snf /usr/share/zoneinfo/$TZ /etc/localtime && echo $TZ > /etc/timezone

RUN echo "Acquire::http::Pipeline-Depth 0;" > /etc/apt/apt.conf.d/99custom && \
    echo "Acquire::http::No-Cache true;" >> /etc/apt/apt.conf.d/99custom && \
    echo "Acquire::BrokenProxy    true;" >> /etc/apt/apt.conf.d/99custom

RUN apt-get update && apt-get upgrade -y \
    && mkdir -p /etc/apt/keyrings \
    && apt-get install -y gnupg gosu curl ca-certificates zip unzip git supervisor sqlite3 libcap2-bin libpng-dev python3 python3-reportlab fonts-dejavu-core dnsutils librsvg2-bin fswatch nano ffmpeg poppler-utils qpdf \
    && curl -sS 'https://keyserver.ubuntu.com/pks/lookup?op=get&search=0xb8dc7e53946656efbce4c1dd71daeaab4ad4cab6' | gpg --dearmor | tee /etc/apt/keyrings/ppa_ondrej_php.gpg > /dev/null \
    && echo "deb [signed-by=/etc/apt/keyrings/ppa_ondrej_php.gpg] https://ppa.launchpadcontent.net/ondrej/php/ubuntu noble main" > /etc/apt/sources.list.d/ppa_ondrej_php.list \
    && apt-get update \
    && apt-get install -y \
        libgd3 \
        php8.5-cli=${PHP_APT_VERSION} \
        php8.5-dev=${PHP_APT_VERSION} \
        php8.5-common=${PHP_APT_VERSION} \
        php8.5-pgsql=${PHP_APT_VERSION} \
        php8.5-sqlite3=${PHP_APT_VERSION} \
        php8.5-gd=${PHP_APT_VERSION} \
        php8.5-curl=${PHP_APT_VERSION} \
        php8.5-mongodb=2.5.5-1+ubuntu24.04.1+deb.sury.org+1 \
        php8.5-imap=3:1.0.3-2+ubuntu24.04.1+deb.sury.org+1 \
        php8.5-mysql=${PHP_APT_VERSION} \
        php8.5-mbstring=${PHP_APT_VERSION} \
        php8.5-xml=${PHP_APT_VERSION} \
        php8.5-zip=${PHP_APT_VERSION} \
        php8.5-bcmath=${PHP_APT_VERSION} \
        php8.5-soap=${PHP_APT_VERSION} \
        php8.5-intl=${PHP_APT_VERSION} \
        php8.5-readline=${PHP_APT_VERSION} \
        php8.5-ldap=${PHP_APT_VERSION} \
        php8.5-msgpack=1:3.0.0-2+ubuntu24.04.1+deb.sury.org+1 \
        php8.5-igbinary=3.2.16-6+ubuntu24.04.1+deb.sury.org+1 \
        php8.5-redis=${PHP_REDIS_APT_VERSION} \
        #php8.5-swoole \
        php8.5-memcached=3.4.0-1+ubuntu24.04.1+deb.sury.org+1 \
        php8.5-pcov=1.0.12-2+ubuntu24.04.1+deb.sury.org+1 \
        php8.5-imagick=3.8.1-1+ubuntu24.04.1+deb.sury.org+1 \
        php8.5-xdebug=3.5.3-1+ubuntu24.04.1+deb.sury.org+1 \
    && test "$(dpkg-query -W -f='${Version}' php8.5-cli)" = "${PHP_APT_VERSION}" \
    && php -r 'exit(PHP_VERSION === "8.5.12" ? 0 : 1);' \
    && [ "$(php -m | grep -cxE 'redis|intl|pcntl')" -eq 3 ] \
    && curl -sLS https://getcomposer.org/installer | php -- --install-dir=/usr/bin/ --filename=composer \
    && curl -fsSL https://deb.nodesource.com/gpgkey/nodesource-repo.gpg.key | gpg --dearmor -o /etc/apt/keyrings/nodesource.gpg \
    && echo "deb [signed-by=/etc/apt/keyrings/nodesource.gpg] https://deb.nodesource.com/node_$NODE_VERSION.x nodistro main" > /etc/apt/sources.list.d/nodesource.list \
    && apt-get update \
    && apt-get install -y nodejs \
    && npm install -g npm \
    && npm install -g --allow-scripts=pnpm pnpm \
    && npm install -g --allow-scripts=bun bun \
    && npx playwright install-deps \
    && curl -sS https://dl.yarnpkg.com/debian/pubkey.gpg | gpg --dearmor | tee /etc/apt/keyrings/yarn.gpg >/dev/null \
    && echo "deb [signed-by=/etc/apt/keyrings/yarn.gpg] https://dl.yarnpkg.com/debian/ stable main" > /etc/apt/sources.list.d/yarn.list \
    && curl -sS https://www.postgresql.org/media/keys/ACCC4CF8.asc | gpg --dearmor | tee /etc/apt/keyrings/pgdg.gpg >/dev/null \
    && echo "deb [signed-by=/etc/apt/keyrings/pgdg.gpg] http://apt.postgresql.org/pub/repos/apt noble-pgdg main" > /etc/apt/sources.list.d/pgdg.list \
    && apt-get update \
    && apt-get install -y yarn \
    && apt-get install -y $MYSQL_CLIENT \
    && apt-get install -y postgresql-client-$POSTGRES_VERSION \
    && apt-get -y autoremove \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/* /tmp/* /var/tmp/*

RUN setcap "cap_net_bind_service=+ep" /usr/bin/php8.5

RUN userdel -r ubuntu
RUN groupadd --force -g $WWWGROUP sail
RUN useradd -ms /bin/bash --no-user-group -g $WWWGROUP -u 1337 sail
RUN git config --global --add safe.directory /var/www/html

COPY start-container /usr/local/bin/start-container
COPY supervisord.conf /etc/supervisor/conf.d/supervisord.conf
COPY php.ini /etc/php/8.5/cli/conf.d/99-sail.ini
RUN chmod +x /usr/local/bin/start-container

EXPOSE 80/tcp

ENTRYPOINT ["start-container"]
