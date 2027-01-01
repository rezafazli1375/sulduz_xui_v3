# Sulduz XUI

**Sulduz XUI** is an isolated fork of [3X-UI](https://github.com/MHSanaei/3x-ui) v3.12.0 for the Sulduz fleet. Everything
that could collide with an existing 3X-UI / x-ui installation was renamed, so both panels can run on the same server at the
same time — separate binary, database, logs, systemd unit, control command and loopback ports. Releases are numbered on their
own track from `3.12.2` onward (tag `v3.12.2`); the earlier releases used the `<upstream>-sx.<n>` form
(`v3.12.0-sx.1`, `v3.12.0-sx.2`). The fork is currently built on the upstream 3.12.0 codebase — upstream has not published
anything newer than v3.12.0, so a later upstream bump will be merged and then renumbered on this track.

The rest of this file is the upstream 3X-UI documentation; the fork differences are only the ones listed below.

## Install

```bash
bash <(curl -Ls https://raw.githubusercontent.com/rezafazli1375/sulduz_xui_v3/main/install.sh)
```

No version argument is needed — the installer resolves the latest published release. A fresh install asks nothing and ends with:

| | |
|---|---|
| URL | `http://<server-ip>:1302/sulduzxui/` |
| Username / password | `admin` / `admin` |
| TLS | none (plain HTTP — add it later from the menu) |
| Subscription port | `2096` |
| Subscription page | Sulduz template on `/sub/<uuid>`, history API on `2097/tcp` |

Set `XUI_PANEL_PORT` if 1302 is taken; it is honoured strictly (an invalid or busy port aborts the install instead of
silently picking another one). The installer also refuses to run when the target folder belongs to an upstream `x-ui`
installation, so it can never overwrite the other panel.

`SULDUZ_SUB_THEME=off` keeps the stock subscription page (see below), and `SULDUZ_SUB_THEME_REPO` / `SULDUZ_SUB_THEME_REF`
point the attach at another template repository or branch.

## What is renamed

| | Sulduz XUI | 3X-UI |
|---|---|---|
| Install folder | `/usr/local/sulduz_xui` | `/usr/local/x-ui` |
| systemd unit | `sulduz_xui.service` | `x-ui.service` |
| Command | `sulduz_xui` | `x-ui` |
| Database / config | `/etc/sulduz_xui` | `/etc/x-ui` |
| Logs | `/var/log/sulduz_xui` | `/var/log/x-ui` |
| Session cookie | `sulduz_xui` | `3x-ui` |
| Panel port / base path | `1302` / `/sulduzxui/` | random / random |
| Xray API port | `127.0.0.1:62790` | `127.0.0.1:62789` |
| Xray metrics | `127.0.0.1:11112` | `127.0.0.1:11111` |
| fail2ban jail | `sulduz-ipl` | `3x-ipl` |
| BBR drop-in | `/etc/sysctl.d/99-bbr-sulduz_xui.conf` | `/etc/sysctl.d/99-bbr.conf` |

Two host-wide things stay shared by nature and must be managed from one panel only: kernel `sysctl` tuning (BBR) and
fail2ban bans — the jails are separate, but the ban state and the kernel settings are per host.

## Fork behaviour changes

Beyond the rename, five upstream behaviours were changed:

- **Reverse tunnels work again.** A fresh install ships a reverse-safe `freedom` egress template, and existing databases
  are repaired on startup, so `reverse` bindings are not blocked by a `finalRules` private-IP deny rule. The bundled and
  selectable Xray core is pinned to `26.4.25` for the same reason (newer cores evaluate `finalRules` on reverse egress).
- **Scripted clients work again.** 3X-UI 3.12.0 demands a CSRF token from every state-changing request, including
  `POST /login`, so the WizWiz bot — a bare `curl` with a username and password — was answered with `403` and could not
  add a panel. The fork scopes the token check to browser contexts: a request carrying a header only a user agent can
  stamp (`Origin`, `Referer`, or any `Sec-Fetch-*`) still needs a valid token, while a headless client that authenticates
  with the operator's own credentials is admitted, keeps its token across the login, and reads the authoritative token
  from the login response. Nothing an attacker's page can do looks like the second case — a cross-site form post or
  `fetch()` always carries those headers — so the protection against forged requests is intact.
- **Deterministic first run** — fixed port, fixed base path, `admin` / `admin`, no certificate prompt.
- **The loopback isolation survives a restore.** `xrayTemplateConfig` is data: a backup from a 3X-UI panel — or from
  Sulduz 2.9.4-sx, which predates the port move — carries `62789`/`11111` back in. On boot and after every import the
  panel moves those two listeners to `62790`/`11112` again, and only while they still hold upstream's factory values, so
  a port chosen deliberately is never touched.
- **`/sub/<uuid>` serves the Sulduz page.** Once the panel is configured and running, the installer attaches
  [`sulduz-template`](https://github.com/rezafazli1375/sulduz-template) to *this* panel: it passes
  `XUI_SOURCE_DB=/etc/sulduz_xui/sulduz_xui.db` (or the panel's PostgreSQL DSN) and `THEME_PANEL_SERVICE=sulduz_xui.service`,
  so the dashboard can never fall back to the upstream defaults it shares this host with, and it always passes
  `--no-panel-restart` — `subThemeDir` is read on every subscription request, so the page changes over without dropping a
  single tunnel. Linking the database to a second name (`<db-folder>/x-ui.db`) would be simpler but is never done: SQLite
  derives the `-wal` and `-shm` names from the path string it was handed, so one file opened under two names gets two
  independent write-ahead logs. `SULDUZ_SUB_THEME=off` skips the whole step and `takeover` moves a dashboard that already
  serves another panel on this host; everything in between — no systemd, a missing tool, an unreachable download, an
  installer too old to be told which panel it manages — only warns, because a panel serving the stock page is a working
  panel. The page's history API keeps its own port (`2097/tcp` by default), so it never collides with the panel's `2096`.

  Two things a panel install does not change: the template's files live under `/opt/3x-ui-subscription-dashboard` and stay
  owned by its own installer (`/usr/local/bin/theme`), and the attach is repeatable — every message that reports it did not
  happen prints the exact `sudo THEME_PANEL_SERVICE=sulduz_xui.service XUI_SOURCE_DB=… bash <(curl -fsSL …)` command to run.

### Added in 3.12.5

- **A reset also renews.** Resetting one client's traffic from the panel (row action, client form, or
  `POST /panel/api/clients/resetTraffic/:email`) now moves its deadline to 180 days from now as well, because a
  reset is how a fixed-length package is started over. Clients with unlimited (`0`) or delayed-start (negative)
  expiry are left as they are and the toast says whether the deadline moved. Scheduled auto-resets inside an
  inbound deliberately do **not** renew — they run on their own path — so nobody's plan quietly grows.
- **Long-expired clients are findable.** The clients filter drawer has an "Expired more than 15 days ago"
  preset, shown as a removable chip above the table and persisted with the other filters. It maps onto the
  existing expiry upper-bound parameter, so it works on every panel version's API.
- **No sponsor surface.** The Sponsors page, the sidebar entry, the dashboard and login slots and their
  translations are gone. The public `GET /sponsors` endpoint stays for API compatibility and is never called
  by the panel anymore, so nothing reaches out to the upstream sponsors file.

Documentation links inside the panel and in the badges below still point at
[docs.sanaei.dev](https://docs.sanaei.dev), the upstream 3X-UI site — this fork keeps its docs in
[`docs/`](/docs) but publishes no site of its own. Where an upstream page says `x-ui`, read `sulduz_xui`,
and use the install command above instead of the one the page prints.

---

## Based on 3X-UI v3.12.0

[English](/README.md) | [فارسی](/README.fa_IR.md) | [العربية](/README.ar_EG.md) | [中文](/README.zh_CN.md) | [Español](/README.es_ES.md) | [Русский](/README.ru_RU.md) | [Türkçe](/README.tr_TR.md)

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./media/3x-ui-dark.png">
    <img alt="3x-ui" src="./media/3x-ui-light.png">
  </picture>
</p>

<p align="center">
  <a href="https://github.com/rezafazli1375/sulduz_xui_v3/releases"><img src="https://img.shields.io/github/v/release/rezafazli1375/sulduz_xui_v3" alt="Release"></a>
  <a href="https://github.com/rezafazli1375/sulduz_xui_v3/actions"><img src="https://img.shields.io/github/actions/workflow/status/rezafazli1375/sulduz_xui_v3/release.yml.svg" alt="Build"></a>
  <a href="#"><img src="https://img.shields.io/github/go-mod/go-version/rezafazli1375/sulduz_xui_v3.svg" alt="GO Version"></a>
  <a href="https://github.com/rezafazli1375/sulduz_xui_v3/releases/latest"><img src="https://img.shields.io/github/downloads/rezafazli1375/sulduz_xui_v3/total.svg" alt="Downloads"></a>
  <a href="https://www.gnu.org/licenses/gpl-3.0.en.html"><img src="https://img.shields.io/badge/license-GPL%20V3-blue.svg?longCache=true" alt="License"></a>
  <a href="https://pkg.go.dev/github.com/mhsanaei/3x-ui/v3"><img src="https://pkg.go.dev/badge/github.com/mhsanaei/3x-ui/v3.svg" alt="Go Reference"></a>
  <a href="https://docs.sanaei.dev"><img src="https://img.shields.io/badge/docs-docs.sanaei.dev-22d3ee" alt="Documentation"></a>
</p>

**3X-UI** is an advanced, open-source web control panel for managing [Xray-core](https://github.com/XTLS/Xray-core) servers. It provides a clean, multi-language interface for deploying, configuring, and monitoring a wide range of proxy and VPN protocols — from a single VPS to multi-node deployments.

Built as an enhanced fork of the original X-UI project, 3X-UI adds broader protocol support, improved stability, per-client traffic accounting, and many quality-of-life features.

> [!IMPORTANT]
> This project is intended for personal use only. Please do not use it for illegal purposes or in a production environment.

## Features

- **Multi-protocol inbounds** — VLESS, VMess, Trojan, Shadowsocks, WireGuard, AmneziaWG, TUIC v5, Hysteria2, MTProto, HTTP, SOCKS (Mixed), Dokodemo-door / Tunnel, and TUN.
- **Modern transports & security** — TCP (Raw), mKCP, WebSocket, gRPC, HTTPUpgrade, and XHTTP, secured with TLS, XTLS, and REALITY.
- **AmneziaWG built in** — DPI-resistant WireGuard runs inside the panel on a userspace network stack, with no kernel module, DKMS, or extra packages to install.
- **Native TUIC v5 server** — In-process Go QUIC server with Xray routing and per-client traffic accounting; BBR and New Reno are available server-side. CUBIC is preserved in the client profile but currently falls back to New Reno on the server.
- **MTProto proxies** — per-client FakeTLS secrets, ad-tags, and quotas, applied live without dropping existing connections.
- **Fallbacks** — serve multiple protocols on a single port (e.g. VLESS and Trojan on 443) using Xray's fallback support.
- **Per-client management** — traffic quotas, expiry dates, IP limits with trusted-address exemptions, HWID device limits, scheduled renewal cycles, live online status, and one-click share links, QR codes, and subscriptions.
- **Traffic statistics** — per inbound, per client, and per outbound, with reset controls.
- **Multi-node support** — manage and scale across multiple servers from a single panel, including cloning inbounds onto other nodes.
- **Outbound & routing** — WARP, NordVPN, PIA, custom routing rules, load balancers with balancer-to-balancer fallback, and outbound proxy chaining. Bundled geosite and geoip categories are browsable straight from the rule editor.
- **Built-in subscription server** — raw, JSON, and Clash output, auto-selected from the client's User-Agent, plus [custom page templates](docs/custom-subscription-templates.md).
- **Telegram and Discord bots** for remote monitoring and management.
- **RESTful API** with scoped, optionally expiring tokens and an in-panel API reference.
- **Installable panel (PWA)** — pin 3X-UI to a desktop or phone home screen.
- **Flexible storage** — SQLite (default) or PostgreSQL.
- **14 UI languages** with dark and light themes.
- **Fail2ban integration** for enforcing per-client IP limits.

## Screenshots

<details>
<summary>Click to expand</summary>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./media/01-overview-dark.png">
  <img alt="Overview" src="./media/01-overview-light.png">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./media/02-add-inbound-dark.png">
  <img alt="Inbounds" src="./media/02-add-inbound-light.png">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./media/03-add-client-dark.png">
  <img alt="Add client" src="./media/03-add-client-light.png">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./media/05-add-nodes-dark.png">
  <img alt="Configs" src="./media/05-add-nodes-light.png">
</picture>

</details>

## Quick Start

```bash
bash <(curl -Ls https://raw.githubusercontent.com/rezafazli1375/sulduz_xui_v3/main/install.sh)
```

To install a specific version, append its tag (e.g. `v3.7.0`):

```bash
bash <(curl -Ls https://raw.githubusercontent.com/rezafazli1375/sulduz_xui_v3/main/install.sh) v3.7.0
```

To install the rolling **dev** build (latest per-commit pre-release from `main`, not a stable release), pass `dev-latest`:

```bash
bash <(curl -Ls https://raw.githubusercontent.com/rezafazli1375/sulduz_xui_v3/main/install.sh) dev-latest
```

During installation a random username, password, and access path are generated. After installation, run `sulduz_xui` to open the management menu, where you can start/stop the service, view or reset your login credentials, manage SSL certificates, and more.

Every release asset is published with a `.sha256` sum next to it. Both `install.sh` and the updater verify the archive against that sum and abort on a mismatch.

For full documentation — installation, configuration, operations, and the complete API reference — visit **[docs.sanaei.dev](https://docs.sanaei.dev)**.

### Unattended install

The installer also runs **non-interactively** for cloud-init.
Set `XUI_NONINTERACTIVE=1` (or pipe with no TTY) and it installs end-to-end with
zero prompts, generating random credentials and writing them to
`/etc/sulduz_xui/install-result.env`. See [`deploy/`](deploy/) for:

- [Cloud-init user-data](deploy/cloud-init/) — unattended install on any cloud (Hetzner/AWS/DO/Vultr/GCP/Azure/Oracle)
- [Hetzner Cloud notes](deploy/marketplace/hetzner/) — cloud-init deployment on Hetzner

## Supported Platforms

**Operating systems:** Ubuntu, Debian, Armbian, Fedora, CentOS, RHEL, AlmaLinux, Rocky Linux, Oracle Linux, Amazon Linux, Virtuozzo, Arch, Manjaro, Parch, openSUSE (Tumbleweed / Leap), Alpine, and Windows.

**Architectures:** `amd64` · `386` · `arm64` (aarch64) · `armv7` · `armv6` · `armv5` · `s390x`.

## Database Options

3X-UI supports two backends, chosen during the install:

- **SQLite** (default) — a single file at `/etc/sulduz_xui/sulduz_xui.db`. Zero setup, ideal for small and medium deployments.
- **PostgreSQL** — recommended for high client counts or multi-node setups. The installer can install PostgreSQL locally for you, or accept a DSN to an existing server.

At runtime the backend is selected via environment variables (the installer writes these to `/etc/default/sulduz_xui` for you):

```
XUI_DB_TYPE=postgres
XUI_DB_DSN=postgres://xui:password@127.0.0.1:5432/xui?sslmode=disable
```

### Migrating an existing SQLite install to PostgreSQL

```bash
sulduz_xui migrate-db --dsn "postgres://xui:password@127.0.0.1:5432/xui?sslmode=disable"
# then set XUI_DB_TYPE and XUI_DB_DSN in /etc/default/sulduz_xui and restart:
systemctl restart sulduz_xui
```

The source SQLite file is left untouched; remove it manually once you have verified the new backend.

### Docker

The default `docker compose up -d` keeps using SQLite. To run with the bundled PostgreSQL service, uncomment the two `XUI_DB_*` env lines in `docker-compose.yml` and start with the profile:

```bash
docker compose --profile postgres up -d
```

The image bundles Fail2ban (enabled by default) to enforce per-client **IP limits**. Fail2ban bans offenders with `iptables`, which requires the `NET_ADMIN` capability. `docker-compose.yml` already grants it via `cap_add`; if you start the container with `docker run` instead, add the capabilities yourself, otherwise bans are logged but never applied:

```bash
docker run -d --cap-add=NET_ADMIN --cap-add=NET_RAW ... ghcr.io/rezafazli1375/sulduz_xui_v3
```

## Environment Variables

| Variable | Description | Default |
| --- | --- | --- |
| `XUI_DB_TYPE` | Database backend: `sqlite` or `postgres` | `sqlite` |
| `XUI_DB_DSN` | PostgreSQL connection string (when `XUI_DB_TYPE=postgres`) | — |
| `XUI_DB_FOLDER` | Directory for the SQLite database file | `/etc/sulduz_xui` |
| `XUI_DB_MAX_OPEN_CONNS` | Maximum open connections (PostgreSQL pool) | — |
| `XUI_DB_MAX_IDLE_CONNS` | Maximum idle connections (PostgreSQL pool) | — |
| `XUI_INIT_WEB_BASE_PATH` | The initial URI path for the web panel | `/sulduzxui/` |
| `XUI_ENABLE_FAIL2BAN` | Enable Fail2ban-based IP-limit enforcement | `true` |
| `XUI_LOG_LEVEL` | Log verbosity (`debug`, `info`, `warning`, `error`) | `info` |
| `XUI_DEBUG` | Enable debug mode | `false` |
| `XUI_TUNNEL_HEALTH_MONITOR` | Enable the tunnel health monitor (probes a URL and restarts xray after repeated failures; a restart drops all clients) | `false` |
| `XUI_TUNNEL_HEALTH_PROXY` | Proxy the probe is sent through; point it at a local xray inbound so the probe tests the tunnel (e.g. `socks5://127.0.0.1:1080`). Empty means the probe only checks host connectivity | — |
| `XUI_TUNNEL_HEALTH_URL` | URL probed for tunnel health | `https://www.cloudflare.com/cdn-cgi/trace` |
| `XUI_TUNNEL_HEALTH_INTERVAL` | Interval between probes | `30s` |
| `XUI_TUNNEL_HEALTH_TIMEOUT` | Per-probe timeout | `10s` |
| `XUI_TUNNEL_HEALTH_FAILURES` | Consecutive failures before a restart is triggered | `3` |
| `XUI_TUNNEL_HEALTH_COOLDOWN` | Minimum delay between consecutive restarts | `5m` |
| `NODE_TOKEN_ENCRYPTION` | Encryption at rest for node API tokens: `off`, `migration`, or `required` (note: no `XUI_` prefix) | `off` |
| `XUI_NODE_TOKEN_KEY_FILE` | JSON keyring (mode `0600`) holding the active key id and its base64 32-byte keys | `/etc/sulduz_xui/node_token_key.json` |
| `XUI_NODE_TOKEN_KEY` | A single base64 32-byte key, used only when the key file cannot be loaded | — |

The complete list is on the [environment variables reference](https://docs.sanaei.dev/docs/reference/env-vars).

## Supported Languages

The panel UI is available in 14 languages:

English · فارسی · العربية · 中文（简体） · 中文（繁體） · Español · Русский · Українська · Türkçe · Tiếng Việt · 日本語 · Bahasa Indonesia · Português (Brasil) · Slovenčina

## Contributing

Contributions are welcome. Please read the [Contributing Guide](/CONTRIBUTING.md) before opening an issue or pull request.

## A Special Thanks to

- [alireza0](https://github.com/alireza0/)

## Acknowledgment

- [Iran v2ray rules](https://github.com/chocolate4u/Iran-v2ray-rules) (License: **GPL-3.0**): _Enhanced v2ray/xray and v2ray/xray-clients routing rules with built-in Iranian domains and a focus on security and adblocking._
- [Russia v2ray rules](https://github.com/runetfreedom/russia-v2ray-rules-dat) (License: **GPL-3.0**): _This repository contains automatically updated V2Ray routing rules based on data on blocked domains and addresses in Russia._

## Community Tools

Tools and integrations built by the community around 3x-ui.

- [terraform-provider-3x-ui](https://github.com/batonogov/terraform-provider-threexui) (License: **MIT**): _Manage inbounds, clients, panel settings, and Xray configuration as code with Terraform / OpenTofu._
- [3X-UI Manager](https://github.com/yukh975/3X-UI-Manager) (License: **MIT**): _Native Android client for 3x-ui — dashboard, inbounds, clients with QR sharing, nodes and multi-panel management. Available on F-Droid._
- [3x-ui-exporter](https://github.com/nike38rus/3x-ui-exporter) (License: **MIT**): _Lightweight Prometheus exporter and Grafana dashboard for 3x-ui and Xray Core — real-time traffic throughput, active clients, open sockets, balancers, and latency health._

## Support project

**If this project is helpful to you, you may wish to give it a**:star2:

<a href="https://www.buymeacoffee.com/MHSanaei" target="_blank">
<img src="./media/default-yellow.png" alt="Buy Me A Coffee" style="height: 70px !important;width: 277px !important;" >
</a>

</br>
<a href="https://nowpayments.io/donation/hsanaei" target="_blank" rel="noreferrer noopener">
   <img src="./media/donation-button-black.svg" alt="Crypto donation button by NOWPayments">
</a>

## Star History

<a href="https://www.star-history.com/?repos=mhsanaei%2F3x-ui&type=date&legend=top-left">
 <picture>
   <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/chart?repos=rezafazli1375/sulduz_xui_v3&type=date&theme=dark&legend=top-left" />
   <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/chart?repos=rezafazli1375/sulduz_xui_v3&type=date&legend=top-left" />
   <img alt="Star History Chart" src="https://api.star-history.com/chart?repos=rezafazli1375/sulduz_xui_v3&type=date&legend=top-left" />
 </picture>
</a>

<p align="center">
 <a href="https://www.star-history.com/rezafazli1375/sulduz_xui_v3">
  <picture><source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/badge?repo=rezafazli1375/sulduz_xui_v3&type=rank&theme=dark" /><source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/badge?repo=rezafazli1375/sulduz_xui_v3&type=rank" /><img alt="Star History Rank" src="https://api.star-history.com/badge?repo=rezafazli1375/sulduz_xui_v3&type=rank" /></picture> <picture><source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/badge?repo=rezafazli1375/sulduz_xui_v3&type=trending&theme=dark" /><source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/badge?repo=rezafazli1375/sulduz_xui_v3&type=trending" /><img alt="GitHub Trending Repository of the Day" src="https://api.star-history.com/badge?repo=rezafazli1375/sulduz_xui_v3&type=trending" /></picture>
 </a>
</p>
