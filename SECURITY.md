# Security Policy

Patchhaven installs updates on other people's machines. A vulnerability here can
affect every host a user monitors, so please report it privately.

## Reporting a vulnerability

**Please do not open a public issue.** Report it through GitHub:

**https://github.com/vmhomelab/PatchMon/security/advisories/new**

Automated scanner reports use the same way. The scope and severity notes for
that scan are in `.oss-scanner/threat_model.md`.

### What to include

- The version of Patchhaven
- The affected component: server, agent or web UI
- Steps to reproduce, or a proof of concept
- The impact as you understand it
- Whether the issue is already public anywhere

A clear description of the weakness is enough to start. You do not need a
complete exploit.

If the problem is also in [PatchMon](https://github.com/PatchMon/PatchMon), the
project Patchhaven is based on, please report it there as well.

## What happens next

The report is confirmed, a fix is prepared and released, and an advisory is
published. You are credited in it unless you prefer to stay anonymous. This is a
small project without guaranteed response times. Please allow time for a fix
before you publish details, because every user has to install it themselves.

## Scope

**In scope:** the server, the agent, the web UI, the Docker images
`vmhomelabde/patchhaven-server` and `vmhomelabde/patchmon-server`, and the
install scripts in this repository.

**Out of scope:** vulnerabilities in dependencies that are already public and
wait for an upstream fix, issues that need an already compromised host or
existing administrative access, and social engineering.

## Supported versions

Only the latest version receives security fixes.
