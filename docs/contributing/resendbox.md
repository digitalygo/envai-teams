# ResendBox local email sandbox

This guide covers the opt-in local email sandbox overlay in [compose.resendbox.yaml](../../compose.resendbox.yaml), which runs the open-source [`resend-box`](https://www.npmjs.com/package/resend-box) (`0.5.1`) in-memory mail sink for local email inspection without touching the default Mailpit setup.

For the general contributor workflow and container rules, see [Development workflow](development.md) and [Testing guide](testing.md).

## Architecture and isolation

`resend-box` (`0.5.1`) is a standalone local in-memory email sandbox (not the hosted Resend.com delivery service). It listens on container-internal SMTP port `1025` and exposes its local web UI and `/sandbox/emails` inspection API on HTTP port `4657`.

The opt-in overlay is defined in [compose.resendbox.yaml](../../compose.resendbox.yaml) and built from [infra/resendbox/Dockerfile](../../infra/resendbox/Dockerfile) and [infra/resendbox/package-lock.json](../../infra/resendbox/package-lock.json):

- **Deterministic image build**: Pins the repository's `node:24.22.1-bookworm-slim` digest and installs `resend-box@0.5.1` at build time via `npm ci --ignore-scripts --omit=dev`. It never runs `npx` or downloads packages at container start.
- **Native Laravel SMTP**: `control-plane`, `scheduler`, and `queue-worker` send through Laravel's built-in `smtp` mailer (`MAIL_HOST=resendbox`, `MAIL_PORT=1025`, `MAIL_FROM_ADDRESS=no-reply@envai.local`) with an explicit `MAIL_URL` override set to the Laravel null sentinel `'null'` (an empty string is parsed as an inherited URL and yields an empty transport) and blank `MAIL_USERNAME` and `MAIL_PASSWORD` overrides. No Resend SDK, API key, or `.env` change is needed.
- **Base Mailpit preserved**: Contributors who do not pass `compose.resendbox.yaml` keep the default `mailpit` configuration in [compose.yaml](../../compose.yaml).
- **Network and container hardening**: `resendbox` attaches only to the internal `mailnet` bridge (`internal: true`), never publishes any host port (SMTP `1025` and its HTTP `4657` stay container-internal, declared with `expose`), and has no egress. The hardened `resendbox-ui` Caddy proxy is the only externally routable service: it publishes HTTP strictly on `127.0.0.1:4657:8080`, reverse-proxies to `resendbox:4657`, and bridges the internal `mailnet` with the non-internal `uinet` bridge so the loopback publish works. The proxy builds locally as `envai-resendbox-ui:local` from the repository's own hardened `console-runtime-base` stage in [Dockerfile.console](../../Dockerfile.console), which pins the exact same `caddy:2.11.7-alpine` digest as the console runtime. It reuses that stage instead of pulling the raw upstream image because the upstream binary carries the `cap_net_bind_service` file capability, and executing a binary with a file capability outside the bounding set fails under `cap_drop: [ALL]` with `exec /usr/bin/caddy: operation not permitted`. The stage strips that capability with `setcap -r /usr/bin/caddy` and verifies with `getcap` that none remains, so the compose service needs no new capability and keeps `cap_drop: [ALL]` with no `cap_add`. The stage builds as root and the compose service overrides it at runtime with `user: 65534:65534`, with `read_only: true`, a `16m` `noexec,nosuid` `/tmp` tmpfs, `no-new-privileges:true`, `cap_drop: [ALL]`, `0.50` CPU / `256M` memory limits, a `wget` healthcheck against `127.0.0.1:8080/sandbox/emails`, and a single read-only bind mount of [infra/resendbox/Caddyfile](../../infra/resendbox/Caddyfile) (`create_host_path: false`). The strict static Caddyfile disables the admin endpoint, automatic HTTPS, and config persistence, and configures no access or body logging, dynamic upstreams, or imports. The container runs as non-root `node` with `read_only: true`, a `16m` `noexec,nosuid` `/tmp` tmpfs, `no-new-privileges:true`, `cap_drop: [ALL]`, and `0.50` CPU / `256M` memory limits.
- **Ephemeral in-memory storage**: Captured emails are never delivered externally and are cleared whenever the `resendbox` container restarts.

## Silenced box logs and health-based diagnostics

Upstream `resend-box` (`0.5.1`) writes a structured JSON line to stdout for every received message containing the full normalized body text, which necessarily includes generated password-reset and invitation tokens, and its CLI exposes no quiet or log-level flag. Writing those entries to Docker logs would violate the repository rule that no tokens are ever logged. The image therefore starts the server with `CMD ["sh", "-c", "exec node node_modules/resend-box/dist/cli.js start >/dev/null 2>&1"]`: stdout and stderr are discarded, and the `exec` form keeps the node process as PID 1 so `SIGTERM` from `compose down` still reaches the SMTP server. No upstream patch, wrapper, or runtime shim is involved.

Because of this, the `resendbox` service sets `logging: driver: none` in every Box compose configuration and keeps no json-file rotation at all: there is no container log to retain, and captured messages live only in the in-memory store exposed through the local API. The `resendbox-ui` proxy keeps its rotated `json-file` logs; the strict Caddyfile enables no access or body logging, so they hold only Caddy startup metadata.

Diagnostics for the box use health state instead of content logs: the Compose healthcheck probes `GET /sandbox/emails` inside the container, and failures are inspected with `podman inspect` (or `docker inspect`) `State.Health` and exit state, never by reading message content.

## Running with the root `Makefile`

Always drive the stack through the root [Makefile](../../Makefile). Prefer Podman when available and compatible by overriding `COMPOSE` and `DC` to include both Compose files:

```bash
make COMPOSE="podman compose -f compose.yaml -f compose.resendbox.yaml" \
  DC="podman compose -f compose.yaml -f compose.resendbox.yaml exec" \
  up
```

Docker users replace `podman` with `docker` in `COMPOSE` and `DC`. To stop the overlay stack cleanly:

```bash
make COMPOSE="podman compose -f compose.yaml -f compose.resendbox.yaml" down
```

## Inspecting captured emails and remote SSH forwarding

On a local workstation, open `http://localhost:4657` (or query `http://127.0.0.1:4657/sandbox/emails`) in your browser; both are served by the `resendbox-ui` Caddy proxy in front of the box.

When running the stack on a remote development host, keep `resendbox` bound to `127.0.0.1:4657` and forward the port over SSH from your workstation using a generic placeholder host:

```bash
ssh -N -L 127.0.0.1:4657:127.0.0.1:4657 user@remote-dev-host.example
```

Then open `http://localhost:4657` locally.

> [!warning]
> Never publish port `4657`, `46575`, or `1025` on `0.0.0.0`, a LAN address, or public ingress, and never configure real Resend API keys or production SMTP credentials in the sandbox overlay. The only sanctioned exception is the protected VPN variant below, which adds authentication and binds to a single private VPN address.

## Protected VPN admin variant

[infra/resendbox/Caddyfile.vpn](../../infra/resendbox/Caddyfile.vpn) is an additional, versioned Caddy configuration for the approved case where the admin UI must be reachable from a private VPN instead of an SSH tunnel. It is never a default: the generic overlay in [compose.resendbox.yaml](../../compose.resendbox.yaml) keeps its unauthenticated `127.0.0.1:4657:8080` loopback publish and never references the variant, and any VPN deployment lives in a private compose overlay outside the repository.

The variant keeps the same hardened Caddy settings as the generic proxy (admin endpoint off, automatic HTTPS off, config persistence off, port `8080`, no access or body logging, no dynamic upstreams, no imports) and adds two differences:

- **Unauthenticated health probe only**: an exact `GET /health` request answers a constant empty `200` so the proxy healthcheck and VPN probes work; any other method or path falls through to authentication.
- **Basic auth for everything else**: every remaining request requires HTTP Basic auth as the fixed user `admin` whose bcrypt hash comes at runtime from the `RESENDBOX_ADMIN_PASSWORD_HASH` environment variable through the Caddy `{$RESENDBOX_ADMIN_PASSWORD_HASH}` placeholder, then the request is proxied to the fixed `resendbox:4657` upstream. Responses also carry `Referrer-Policy: no-referrer` and `X-Content-Type-Options: nosniff`.

The password itself is never committed, printed, or stored in the repository or in any compose file. A private, owner-only (`0700`) runtime directory outside the repository holds a `0600` plaintext password file for the operator to retrieve over SSH and a `0600` env file whose single line is the single-quoted bcrypt hash; the private compose overlay passes it to the proxy with a required `${RESENDBOX_ADMIN_PASSWORD_HASH:?}` guard and binds the variant read-only at `/etc/caddy/Caddyfile`. The proxy publishes on one private VPN address only, never `0.0.0.0` or plain loopback, and its healthcheck targets `/health` because `/sandbox/emails` would now answer `401` through the authenticated proxy. Verify the variant with the same suite: `make COMPOSE="podman compose" test-resendbox`.

## Safe verification and test hygiene

Run the static overlay and Makefile verification suites from the repository root:

```bash
make COMPOSE="podman compose" test-resendbox
make test-console-make
```

When testing mail delivery against a running stack:

- Send only synthetic test messages to reserved `.invalid` addresses containing a unique marker (for example, `resendbox-check-<marker>@example.invalid`).
- Do not trigger real user registration flows, create persistent test users, or invoke paid external providers.
- Delete only the specific message IDs matching your test marker via the local sandbox API rather than flushing the entire inbox.
