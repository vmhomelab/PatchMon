<div align="center">

<img src="frontend/public/assets/logo_square_default.svg" alt="" width="96" height="96">

# Patchhaven

**Patch management for your own servers: Linux, FreeBSD and Windows, from one web UI.**

[![Tests](https://github.com/vmhomelab/PatchMon/actions/workflows/test.yml/badge.svg?branch=main)](https://github.com/vmhomelab/PatchMon/actions/workflows/test.yml)
[![Docker Hub](https://img.shields.io/docker/v/vmhomelabde/patchhaven-server?sort=semver&label=Docker%20Hub)](https://hub.docker.com/r/vmhomelabde/patchhaven-server)
[![License](https://img.shields.io/badge/License-AGPL%20v3-blue)](LICENSE)

[Quick start](#quick-start) · [Documentation](docs/README.md) · [Coming from PatchMon](#coming-from-patchmon) · [Licence and origin](#licence-and-origin)

</div>

![Patchhaven dashboard](docs/assets/dashboard.png)

Patchhaven shows which updates are missing on which machine, installs them when
you want, and checks afterwards that everything still runs. A small agent on
each host connects outwards to your server, so you open no ports on the hosts.
Everything runs in your own network, and Patchhaven sends no usage statistics.

## What it does

### Safe patching

- **Snapshot before patching.** Takes a VM snapshot on Proxmox VE or VMware vSphere before the updates are installed.
- **Service check afterwards.** Warns you when a service that ran before no longer runs after patching or a restart.
- **Schedules and restarts.** Recurring patch runs, with a restart of Linux hosts where you want one.
- **Your own scripts.** Run a script on the host before and after patching.
- **Exclusions.** Keep chosen Linux packages out of every update.
- **Dry run and approval.** See exactly what would change, then approve it. The output is streamed live to the browser.

### Containers

- **Update from the UI.** Update one container, several at once, or let chosen containers update automatically.
- **Clean up.** Remove images that are no longer used.
- **Inventory.** Containers, images, volumes and networks of every host.

### Overview and alerts

- **Inventory.** Packages, repositories, hardware and restarts per host, with a page for each host.
- **Alerts.** For hosts that are down, low disk space, failed services and available updates, by email, webhook, Discord and more.
- **Compliance.** OpenSCAP CIS benchmarks and Docker Bench for Security.

### Access

- **Remote access in the browser.** SSH for Linux and RDP for Windows, also through the agent.
- **AI assistant in the terminal.** Works with a local model (Ollama or any OpenAI-compatible server) or with a cloud provider.
- **Sign-in.** Roles and permissions, two-factor authentication, OIDC single sign-on.
- **REST API.** Documented under `/api-docs` on your server.

Supported package managers: apt, dnf, yum, apk, pacman, FreeBSD pkg and Windows Update.

## Quick start

You need Docker with Compose, 2 CPU cores, 2 GB of memory and 15 GB of disk.

```bash
mkdir patchmon && cd patchmon
bash -c "$(curl -fsSL https://raw.githubusercontent.com/vmhomelab/PatchMon/refs/heads/main/docker/setup-env.sh)"
docker compose up -d
```

The script downloads the compose file, creates all secrets and asks for the
address under which you will open Patchhaven. Then open that address
(`http://localhost:3000` by default) and create the admin account.

To add a host, click **Add Host** under **Hosts** and run the command it shows
you on that machine. Agents exist for Linux and FreeBSD (amd64, 386, arm64, arm)
and Windows (amd64, 386, arm64).

If you use a reverse proxy, it must pass WebSocket connections through. The
[operator guide](docs/operator-guide.md#reverse-proxy-examples) has examples.

### Updating

```bash
docker compose pull && docker compose up -d
```

The agents update themselves from your server.

## Documentation

| Guide | Contents |
| --- | --- |
| [Admin guide](docs/admin-guide.md) | Working with the web UI |
| [Operator guide](docs/operator-guide.md) | Installation, configuration, single sign-on, agents, troubleshooting |
| [API and integrations](docs/api-integrations-guide.md) | REST API, Proxmox enrolment, Ansible, Intune, Discord, gethomepage |

## Coming from PatchMon

Back up the database first. Then change the server image in your
`docker-compose.yml` and update as above:

```yaml
image: vmhomelabde/patchhaven-server:latest
```

Hosts, settings and the database stay as they are. For that reason the agent is
still called `patchmon-agent`, its files are still in `/etc/patchmon`, and the
environment variables keep their names.

Patchhaven contains PatchMon up to November 2026. A PatchMon release newer than
that may have changed the database in a way Patchhaven does not know. To go back
to PatchMon, restore the backup.

## How it is built

One Go binary serves the API and the React web UI. PostgreSQL stores the data,
Redis runs the background jobs, and guacd handles RDP.

```mermaid
flowchart LR
    A[Browser] -- HTTPS --> B[Your reverse proxy]
    B --> C[Patchhaven server]
    C --> D[(PostgreSQL)]
    C --> R[(Redis)]
    C --> G[guacd]
    E[Agents on your hosts] -- HTTPS and WebSocket --> B
```

To work on it, see [CONTRIBUTING.md](CONTRIBUTING.md). Report bugs in the
[issues](https://github.com/vmhomelab/PatchMon/issues) and security problems as
described in [SECURITY.md](SECURITY.md).

## Licence and origin

Patchhaven is free software under the [GNU AGPL v3](LICENSE).

It is a modified version of [PatchMon](https://github.com/PatchMon/PatchMon),
changed since December 2026 and developed separately since then. The commit
history shows every change and its date. Copyright in the original code stays
with the PatchMon authors, and much of what Patchhaven can do is their work.
Patchhaven is not affiliated with or endorsed by PatchMon Ltd, so please do not
send them questions about it.

If you run a modified version of Patchhaven for others, the licence requires you
to offer them its source code. The web UI links to the source for that purpose.
