import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const sandboxDir = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(sandboxDir, '..', '..');
const baseFile = 'compose.yaml';
const overlayFile = 'compose.resendbox.yaml';
const nodeDigest = 'sha256:1681862882da07ee5476fee047bcf34138833f1df42633bb25bcb0f438d5bf3d';
const goBuilderImage = 'golang:1.26.12-alpine3.24@sha256:331a6c8bb44067c328e5bf9b1dece056b1583432ece8f14fd160166c12fc98ef';
const alpineImage = 'alpine:3.24@sha256:28bd5fe8b56d1bd048e5babf5b10710ebe0bae67db86916198a6eec434943f8b';
const mailApps = ['control-plane', 'scheduler', 'queue-worker'];

function resolveComposeCommand() {
    if (process.env.COMPOSE) {
        return process.env.COMPOSE.trim().split(/\s+/);
    }
    for (const runtime of ['podman', 'docker']) {
        if (spawnSync(runtime, ['--version'], { stdio: 'ignore' }).status === 0) {
            return [runtime, 'compose'];
        }
    }
    return ['docker', 'compose'];
}

const composeCommand = resolveComposeCommand();

function composeConfig(files) {
    const args = [
        ...composeCommand.slice(1),
        '--env-file',
        os.devNull,
        ...files.flatMap((file) => ['-f', file]),
        'config',
    ];
    const result = spawnSync(composeCommand[0], args, {
        cwd: repoRoot,
        encoding: 'utf8',
        maxBuffer: 32 * 1024 * 1024,
        env: {
            PATH: process.env.PATH ?? '/usr/local/bin:/usr/bin:/bin',
            HOME: '/tmp',
            MAIL_MAILER: 'log',
            MAIL_HOST: 'fake-inherited-smtp.example',
            MAIL_PORT: '29999',
            MAIL_URL: 'https://fake-inherited-mail.example/api',
            MAIL_USERNAME: 'fake-inherited-user',
            MAIL_PASSWORD: 'fake-inherited-secret',
        },
    });
    assert.equal(result.status, 0, `compose config failed: ${result.stderr}`);
    return result.stdout;
}

function serviceBlock(configText, name) {
    const lines = configText.split('\n');
    const start = lines.findIndex((line) => line === `  ${name}:`);
    assert.notEqual(start, -1, `service ${name} missing from merged config`);
    let end = lines.length;
    for (let i = start + 1; i < lines.length; i += 1) {
        if (/^(\S|  \S)/.test(lines[i])) {
            end = i;
            break;
        }
    }
    return lines.slice(start, end).join('\n');
}

function topLevelBlock(configText, key) {
    const lines = configText.split('\n');
    const start = lines.findIndex((line) => line === `${key}:`);
    assert.notEqual(start, -1, `top level ${key} missing`);
    let end = lines.length;
    for (let i = start + 1; i < lines.length; i += 1) {
        if (/^\S/.test(lines[i])) {
            end = i;
            break;
        }
    }
    return lines.slice(start, end).join('\n');
}

function serviceNetworks(block, label) {
    const lines = block.split('\n');
    const start = lines.findIndex((line) => line === '    networks:');
    assert.notEqual(start, -1, `${label} networks section missing`);
    const entries = [];
    for (let i = start + 1; i < lines.length; i += 1) {
        if (!/^ {6}\S/.test(lines[i])) {
            break;
        }
        entries.push(lines[i].replace(/^ {6}/, '').replace(/:.*$/, ''));
    }
    assert.ok(entries.length > 0, `${label} networks section empty`);
    return entries;
}

function publishedPorts(block) {
    return [...block.matchAll(/published: ["']?(\d+)["']?/g)].map((match) => match[1]);
}

function assertNoLeakyWords(text, label) {
    for (const leaky of ['KEY', 'TOKEN', 'SECRET', 'PASSWORD']) {
        assert.ok(!text.toUpperCase().includes(leaky), `${label} must not carry ${leaky}`);
    }
}

function assertCommonHardening(block, label) {
    assert.match(block, /read_only: true/);
    assert.match(block, /no-new-privileges:true/);
    assert.match(block, /cap_drop:\n\s+- ALL/);
    assert.match(block, /memory: ['"]?268435456['"]?/);
    assert.match(block, /cpus: ['"]?0\.5(0)?['"]?/);
    assertNoLeakyWords(block, label);
}

function assertSilentBoxLogging(block, label) {
    assert.match(block, /logging:\n\s+driver: none/);
    assert.ok(!block.includes('json-file'), `${label} must not retain json-file rotation`);
    assert.ok(!/max-size:/.test(block), `${label} must not retain max-size rotation`);
    assert.ok(!/max-file:/.test(block), `${label} must not retain max-file rotation`);
}

function assertRotatedProxyLogging(block, label) {
    assert.match(block, /driver: json-file/);
    assert.match(block, /max-size: ['"]?10m['"]?/);
    assert.match(block, /max-file: ['"]?3['"]?/);
}

test('resendbox runs hardened on the internal-only mailnet and publishes no host ports in the merged overlay config', () => {
    const config = composeConfig([baseFile, overlayFile]);
    assert.ok(!config.includes('npx'));
    assert.ok(!config.includes('fake-inherited'));
    const block = serviceBlock(config, 'resendbox');
    assert.match(block, /image: envai-resendbox:local/);
    assert.match(block, /container_name: envai-resendbox/);
    assert.match(block, /hostname: resendbox/);
    assert.match(block, /build:/);
    assert.match(block, /context: \S*infra\/resendbox/);
    assert.match(block, /dockerfile: Dockerfile/);
    assert.match(block, /user: node/);
    assertCommonHardening(block, 'resendbox service');
    assertSilentBoxLogging(block, 'resendbox service');
    assert.ok(block.includes('/tmp:rw,noexec,nosuid,size=16m') || (/tmpfs:/.test(block) && /target: \/tmp/.test(block) && /noexec/.test(block) && /nosuid/.test(block) && (block.includes('size=16m') || /size: ['"]?16m['"]?/.test(block))));
    assert.ok(!/^\s+ports:/m.test(block), 'resendbox must not declare any host port publish');
    assert.deepEqual(publishedPorts(block), [], 'resendbox must not publish any host port');
    assert.ok(!block.includes('host_ip:'), 'resendbox must not bind any host ip');
    assert.match(block, /expose:\n\s+- ['"]?1025['"]/);
    assert.match(block, /^\s+- ['"]?4657['"]?\s*$/m, 'the box must still expose 4657 for the internal proxy hop');
    assert.deepEqual(serviceNetworks(block, 'resendbox'), ['mailnet'], 'resendbox must sit only on the internal mailnet');
    assert.ok(!/^\s+sail:/m.test(block));
    assert.match(block, /healthcheck:\n\s+test:/);
    assert.match(block, /127\.0\.0\.1:4657\/sandbox\/emails/);
    assert.match(block, /interval: 15s/);
    assert.match(block, /start_period: 10s/);
    assert.match(block, /retries: 3/);
    assert.match(block, /restart: unless-stopped/);
    assert.match(block, /environment:\n\s+HOME: \/tmp/);
    const networks = topLevelBlock(config, 'networks');
    const mailnet = serviceBlock(networks, 'mailnet');
    assert.match(mailnet, /driver: bridge/);
    assert.match(mailnet, /internal: true/);
    const sail = serviceBlock(networks, 'sail');
    assert.match(sail, /driver: bridge/);
    assert.ok(!/internal: true/.test(sail));
    const uinet = serviceBlock(networks, 'uinet');
    assert.match(uinet, /driver: bridge/);
    assert.ok(!/internal: true/.test(uinet), 'uinet must stay non-internal so only the proxy loopback publish works');
});

test('the three laravel apps send through resendbox with blank credentials and keep their base wiring', () => {
    const config = composeConfig([baseFile, overlayFile]);
    assert.ok(!config.includes('fake-inherited'));
    for (const app of mailApps) {
        const block = serviceBlock(config, app);
        assert.ok(!block.includes('4657'), `${app} must never reference the box UI port`);
        assert.match(block, /MAIL_MAILER: ['"]?smtp['"]?/);
        assert.match(block, /MAIL_SCHEME: ['"]?smtp['"]?/);
        assert.match(block, /MAIL_URL: ['"]null['"]/, 'MAIL_URL must use the quoted Laravel null sentinel');
        assert.doesNotMatch(block, /MAIL_URL: ['"]{2}/, 'MAIL_URL must never be an empty string');
        assert.match(block, /MAIL_HOST: ['"]?resendbox['"]?/);
        assert.match(block, /MAIL_PORT: ['"]?1025['"]?/);
        assert.match(block, /MAIL_USERNAME: ['"]{2}/);
        assert.match(block, /MAIL_PASSWORD: ['"]{2}/);
        assert.match(block, /MAIL_FROM_ADDRESS: ['"]?no-reply@envai\.local['"]?/);
        assert.match(block, /MAIL_FROM_NAME: ['"]?Envai['"]?/);
        const appNetworks = serviceNetworks(block, app);
        assert.ok(appNetworks.includes('mailnet'), `${app} must join the overlay mailnet`);
        assert.ok(appNetworks.includes('sail'), `${app} must keep its base sail network`);
        assert.match(block, /mailpit:\n\s+condition: service_started/);
        assert.match(block, /resendbox:\n\s+condition: service_healthy/);
        assert.match(block, /CRON_GATEWAY_URL/);
    }
});

test('plain base compose keeps mailpit and never starts or configures resendbox', () => {
    const baseConfig = composeConfig([baseFile]);
    assert.match(baseConfig, /^  mailpit:$/m);
    assert.ok(!baseConfig.includes('resendbox'));
    assert.ok(!serviceBlock(baseConfig, 'control-plane').includes('MAIL_HOST'));
    const overlayConfig = composeConfig([baseFile, overlayFile]);
    assert.match(overlayConfig, /^  mailpit:$/m);
});

test('the package manifest pins resend-box 0.5.1 exactly with verified integrity', () => {
    const pkg = JSON.parse(readFileSync(path.join(sandboxDir, 'package.json'), 'utf8'));
    assert.deepEqual(pkg.dependencies, { 'resend-box': '0.5.1' });
    assert.equal(pkg.devDependencies, undefined);
    assert.equal(pkg.scripts, undefined);
    assert.equal(pkg.private, true);
    const lock = JSON.parse(readFileSync(path.join(sandboxDir, 'package-lock.json'), 'utf8'));
    assert.ok(lock.lockfileVersion >= 3);
    assert.deepEqual(lock.packages[''].dependencies, { 'resend-box': '0.5.1' });
    const entry = lock.packages['node_modules/resend-box'];
    assert.equal(entry.version, '0.5.1');
    assert.match(entry.integrity, /^sha512-/);
    assert.ok(!entry.dev);
    assert.equal(lock.packages[''].devDependencies, undefined);
    assert.equal(entry.resolved, 'https://registry.npmjs.org/resend-box/-/resend-box-0.5.1.tgz');
});

test('the sandbox image pins the repo node digest and installs without scripts', () => {
    const dockerfile = readFileSync(path.join(sandboxDir, 'Dockerfile'), 'utf8');
    assert.ok(dockerfile.includes(`FROM node:24.22.1-bookworm-slim@${nodeDigest}`));
    assert.match(dockerfile, /COPY package\.json package-lock\.json \.\//);
    assert.match(dockerfile, /npm ci --ignore-scripts --omit=dev/);
    assert.match(dockerfile, /USER node/);
    assert.match(dockerfile, /EXPOSE 1025 4657/);
    assert.match(dockerfile, /CMD \["sh", "-c", "exec node node_modules\/resend-box\/dist\/cli\.js start >\/dev\/null 2>&1"\]/);
    assert.ok(!dockerfile.includes('npx'));
    assertNoLeakyWords(dockerfile, 'dockerfile');
});

test('the overlay pins a hardened loopback-only Caddy UI proxy with a readonly config mount and exactly five services', () => {
    const config = composeConfig([baseFile, overlayFile]);
    const block = serviceBlock(config, 'resendbox-ui');
    assert.match(block, /build:\n\s+context: \S*apps\/console\n\s+dockerfile: \.\.\/\.\.\/Dockerfile\.console\n\s+target: console-runtime-base/,
        'resendbox-ui must build the native hardened console-runtime-base stage from Dockerfile.console');
    assert.match(block, /image: envai-resendbox-ui:local/);
    assert.doesNotMatch(block, /image: \S*\/caddy:|image: caddy:/, 'resendbox-ui must never pull the raw upstream Caddy image');
    assert.ok(!block.includes('pull_policy'), 'resendbox-ui must rely on its locally built image');
    assert.ok(!/cap_add:/.test(block), 'resendbox-ui must not gain any capability; the stage builds a capless binary and verifies no file capability remains');
    assert.match(block, /container_name: envai-resendbox-ui/);
    assert.match(block, /hostname: resendbox-ui/);
    assert.match(block, /user: 65534:65534/);
    assertCommonHardening(block, 'resendbox-ui service');
    assertRotatedProxyLogging(block, 'resendbox-ui service');
    assert.match(block, /environment:\n\s+HOME: \/tmp/);
    assert.match(block, /XDG_CONFIG_HOME: ['"]?\/tmp['"]?/);
    assert.deepEqual(publishedPorts(block), ['4657'], 'only the proxy may publish, and only 4657');
    assert.match(block, /host_ip: 127\.0\.0\.1/);
    assert.match(block, /target: ['"]?8080['"]?/);
    assert.ok(block.includes('/tmp:rw,noexec,nosuid,size=16m') || (/tmpfs:/.test(block) && /target: \/tmp/.test(block) && /noexec/.test(block) && /nosuid/.test(block) && (block.includes('size=16m') || /size: ['"]?16m['"]?/.test(block))));
    assert.match(block, /\/etc\/caddy\/Caddyfile/);
    assert.match(block, /read_only: true/);
    assert.match(block, /create_host_path: false/);
    assert.deepEqual(serviceNetworks(block, 'resendbox-ui'), ['mailnet', 'uinet'], 'the proxy must bridge the internal mailnet and the routable uinet');
    assert.match(block, /depends_on:\n\s+resendbox:\n\s+condition: service_healthy/);
    assert.match(block, /healthcheck:\n\s+test:/);
    assert.match(block, /^\s+- ["']?CMD["']?\s*$/m);
    assert.match(block, /^\s+- ["']?wget["']?\s*$/m, 'the proxy healthcheck must use wget');
    assert.match(block, /127\.0\.0\.1:8080\/sandbox\/emails/);
    assert.match(block, /interval: 15s/);
    assert.match(block, /start_period: 10s/);
    assert.match(block, /retries: 3/);
    assert.match(block, /restart: unless-stopped/);

    const overlay = readFileSync(path.join(repoRoot, overlayFile), 'utf8');
    assert.ok(!overlay.includes('${'));
    assert.ok(!overlay.includes('env_file'));
    assert.ok(!overlay.includes('npx'));
    assert.ok(!overlay.includes('127.0.0.1:4657:4657'), 'the box direct host publish must be gone');
    const rootNetworksIndex = overlay.search(/^networks:$/m);
    assert.notEqual(rootNetworksIndex, -1, 'root networks section missing from overlay');
    const servicesSection = overlay.slice(overlay.indexOf('services:'), rootNetworksIndex);
    const declared = [...servicesSection.matchAll(/^    ([a-z][\w-]*):$/gm)].map((match) => match[1]).sort();
    assert.deepEqual(declared, ['control-plane', 'queue-worker', 'resendbox', 'resendbox-ui', 'scheduler']);
    const volumeSections = servicesSection.match(/^ {8}volumes:$/gm) ?? [];
    assert.equal(volumeSections.length, 1, 'only the proxy may mount anything');
    assert.match(servicesSection, /source: \.\/infra\/resendbox\/Caddyfile/);
    assert.match(servicesSection, /target: \/etc\/caddy\/Caddyfile/);
    assert.match(servicesSection, /read_only: true/);
    assert.match(servicesSection, /create_host_path: false/);
    assert.ok(!servicesSection.includes('npx'));

    const consoleDockerfile = readFileSync(path.join(repoRoot, 'Dockerfile.console'), 'utf8');
    assert.ok(!consoleDockerfile.includes('FROM caddy:'), 'Dockerfile.console must never pull the raw upstream Caddy image');
    const builderStart = consoleDockerfile.indexOf(`FROM ${goBuilderImage} AS console-caddy-builder`);
    assert.notEqual(builderStart, -1, 'Dockerfile.console must build Caddy from source with the pinned Go builder');
    const builderStage = consoleDockerfile.slice(builderStart, consoleDockerfile.indexOf(`FROM ${alpineImage} AS console-runtime-base`));
    assert.match(builderStage, /GOTOOLCHAIN=local/, 'the builder must use the local toolchain');
    assert.match(builderStage, /COPY caddy\/go\.mod caddy\/go\.sum \.\//, 'the builder must copy the dedicated console Caddy module');
    assert.match(builderStage, /go mod download/, 'the builder must download modules');
    assert.match(builderStage, /go mod verify/, 'the builder must verify modules');
    assert.match(builderStage, /COPY caddy\/main\.go \.\//, 'the builder must copy the standard-modules entrypoint');
    assert.match(builderStage, /go build -mod=readonly/, 'the builder must build readonly');
    const caddyGoMod = readFileSync(path.join(repoRoot, 'apps/console/caddy/go.mod'), 'utf8');
    assert.match(caddyGoMod, /require github\.com\/caddyserver\/caddy\/v2 v2\.11\.9/, 'the console Caddy module must pin Caddy 2.11.9');
    assert.match(caddyGoMod, /golang\.org\/x\/net v0\.62\.0/, 'the console Caddy module must carry the patched x/net');
    assert.ok(!caddyGoMod.includes('golang.org/x/net v0.60.0'), 'the console Caddy module must not carry the vulnerable x/net');
    const caddyMainGo = readFileSync(path.join(repoRoot, 'apps/console/caddy/main.go'), 'utf8');
    assert.match(caddyMainGo, /modules\/standard/, 'the console Caddy entrypoint must keep the standard modules');
    const stageStart = consoleDockerfile.indexOf(`FROM ${alpineImage} AS console-runtime-base`);
    assert.notEqual(stageStart, -1, 'Dockerfile.console must pin the console-runtime-base stage to the exact clean Alpine digest');
    const stage = consoleDockerfile.slice(stageStart, consoleDockerfile.indexOf('FROM console-runtime-base AS'));
    assert.match(stage, /COPY --from=console-caddy-builder \/out\/caddy \/usr\/bin\/caddy/, 'the stage must install the source-built Caddy binary');
    assert.match(stage, /apk upgrade --no-cache/, 'the stage must upgrade the Alpine base packages in the existing root layer');
    assert.match(stage, /ca-certificates/, 'the stage must install CA certificates');
    assert.match(stage, /mkdir -p \/etc\/caddy \/srv/, 'the stage must create the Caddy config directory missing from clean Alpine');
    assert.match(stage, /USER 0:0/, 'the stage builds as root and the compose service overrides it to 65534');
    assert.match(stage, /test -z "\$\(getcap \/usr\/bin\/caddy\)"/, 'the stage must verify the source-built binary carries no file capability');
    assert.ok(!/setcap cap_/.test(stage), 'the stage must not grant any new file capability');
    assert.match(stage, /EXPOSE 8080/, 'the stage must keep exposing 8080');
    assert.match(stage, /HEALTHCHECK .*wget/, 'the stage must keep the wget healthcheck');
    assert.match(stage, /ENTRYPOINT \["caddy"\]/, 'the stage must keep the native caddy entrypoint');

    const caddyfile = readFileSync(path.join(sandboxDir, 'Caddyfile'), 'utf8');
    assert.match(caddyfile, /admin off/);
    assert.match(caddyfile, /auto_https off/);
    assert.match(caddyfile, /persist_config off/);
    assert.match(caddyfile, /:8080 \{/);
    assert.match(caddyfile, /reverse_proxy resendbox:4657/);
    assert.ok(!/log/.test(caddyfile), 'Caddyfile must not enable access or body logging');
    assert.ok(!/\$/.test(caddyfile), 'Caddyfile must not interpolate environment or dynamic upstreams');
    assert.ok(!/dynamic|fetch|srv /.test(caddyfile), 'Caddyfile must not resolve dynamic upstreams');
    assert.ok(!/\{[^}]*\bimport\b/.test(caddyfile), 'Caddyfile must not import snippets');
    assertNoLeakyWords(caddyfile, 'Caddyfile');
});

test('the vpn caddy variant stays an additional opt-in file that guards health, auth, and carries no plaintext secret', () => {
    const genericOverlay = readFileSync(path.join(repoRoot, overlayFile), 'utf8');
    assert.ok(!/vpn/i.test(genericOverlay), 'the generic overlay must never reference the vpn variant by default');
    assert.ok(!genericOverlay.includes('basic_auth'), 'the generic overlay must stay unauthenticated loopback');
    const genericConfig = composeConfig([baseFile, overlayFile]);
    assert.ok(!genericConfig.includes('Caddyfile.vpn'), 'the generic default must not mount the vpn caddy variant');
    assert.ok(!genericConfig.includes('RESENDBOX_ADMIN_PASSWORD_HASH'), 'the generic default must not reference the vpn auth variable');

    const vpnCaddyfile = readFileSync(path.join(sandboxDir, 'Caddyfile.vpn'), 'utf8');
    const genericCaddyfile = readFileSync(path.join(sandboxDir, 'Caddyfile'), 'utf8');
    assert.notEqual(vpnCaddyfile, genericCaddyfile, 'the vpn variant must be a separate additional file');
    assert.match(vpnCaddyfile, /admin off/);
    assert.match(vpnCaddyfile, /auto_https off/);
    assert.match(vpnCaddyfile, /persist_config off/);
    assert.match(vpnCaddyfile, /http_port 8080/);
    assert.match(vpnCaddyfile, /:8080 \{/);

    assert.match(vpnCaddyfile, /method GET/, 'only GET may bypass authentication');
    assert.match(vpnCaddyfile, /path \/health/, 'only the exact health path may bypass authentication');
    assert.match(vpnCaddyfile, /respond 200/, 'the health probe must answer a constant unauthenticated 200');
    assert.ok(!/respond ["']/.test(vpnCaddyfile), 'the health response must carry no body data');

    assert.match(vpnCaddyfile, /basic_auth \{/, 'every non-health request must require basic auth');
    assert.match(vpnCaddyfile, /admin \{\$RESENDBOX_ADMIN_PASSWORD_HASH\}/, 'the fixed admin user must authenticate against the runtime hash variable');
    assert.match(vpnCaddyfile, /reverse_proxy resendbox:4657/, 'the authed proxy must target the fixed upstream');
    assert.match(vpnCaddyfile, /Referrer-Policy no-referrer/);
    assert.match(vpnCaddyfile, /X-Content-Type-Options nosniff/);

    const envPlaceholders = [...vpnCaddyfile.matchAll(/\{\$[A-Z0-9_]+\}/g)].map((match) => match[0]);
    assert.deepEqual(envPlaceholders, ['{$RESENDBOX_ADMIN_PASSWORD_HASH}'], 'the hash variable must be the only environment input');
    assert.ok(!/\$2[aby]\$/.test(vpnCaddyfile), 'no literal bcrypt hash may ever be committed');
    assert.ok(!/admin\s+["']/.test(vpnCaddyfile), 'no inline quoted password may be committed');
    assert.ok(!/log/.test(vpnCaddyfile), 'the vpn variant must not enable access or body logging');
    assert.ok(!/dynamic|fetch|srv /.test(vpnCaddyfile), 'the vpn variant must not resolve dynamic upstreams');
    assert.ok(!/\{[^}]*\bimport\b/.test(vpnCaddyfile), 'the vpn variant must not import snippets');
    assert.ok(!/KEY|TOKEN|SECRET/i.test(vpnCaddyfile), 'the vpn variant must not reference keys, tokens, or secrets');
});
