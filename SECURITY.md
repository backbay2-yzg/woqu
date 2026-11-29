# Security Policy

## Supported Versions

| Version | Supported |
| ------- | --------- |
| 1.0.x   | Yes       |
| < 1.0   | No        |

## Reporting a Vulnerability

Please **do not** report security vulnerabilities through public GitHub issues, pull requests, or discussions.

Instead, report vulnerabilities privately via one of the following channels:

1. **GitHub Security Advisories (Preferred)**: Open a private security advisory under the repository's **Security -> Advisories** tab (`https://github.com/backbay2-yzg/woqu/security/advisories/new`).
2. **Direct Maintainer Contact**: If GitHub Security Advisories is unavailable, contact the repository maintainers via GitHub profile contact information and include `[SECURITY]` in the subject line.

Please include:
- A clear description of the vulnerability and potential impact
- Step-by-step reproduction instructions or a minimal proof of concept
- Affected version / commit SHA and deployment configuration (Docker, reverse proxy, etc.)
- Any suggested fix or mitigation, if available

### Response Timeline

- **Acknowledgment**: Within 72 hours of report receipt
- **Triage & Assessment**: Within 7 days
- **Fix & Coordinated Disclosure**: Security patches are prioritized and released with credit to the reporter (unless anonymity is requested)

## Security Architecture Highlights

Woqu is designed for self-hosted, single-workspace private knowledge management with defense-in-depth defaults:

- **Credential & API Key Encryption**: User passwords are hashed with `bcrypt` (minimum 8 Unicode characters, maximum 72 bytes). AI provider API keys are encrypted at rest with **AES-256-GCM** using a 32-byte master key (`WOQU_MASTER_KEY` or auto-generated `data/.secrets.json` with `0600` permissions) and are never returned in plaintext to the browser.
- **Session Management & Rate Limiting**: Authenticated sessions use `HttpOnly`, `SameSite=Lax` JWT cookies with server-side token version revocation on logout and password change. Login, initial setup, and public share password verification endpoints are protected by IP-based rate limiting.
- **SSRF Protection**: The Web Clipper validates hostnames and resolved IP addresses at both DNS resolution and dial time, blocking loopback, link-local, RFC 1918, and internal `.local`/`.internal` targets by default (configurable only via explicit `WOQU_ALLOW_PRIVATE_CLIP=1`).
- **Sandboxed Uploads & Safe Rendering**: Uploaded files are served with `X-Content-Type-Options: nosniff`; potentially active content (`.svg`, `.html`, `.xml`, `.js`, etc.) is served with `Content-Security-Policy: sandbox` and attachment headers where applicable. Backup restore and Notion Zip import validate archive paths to prevent Zip Slip traversal and enforce strict upload size bounds.
- **Trusted Proxy & CORS Hardening**: Forwarded headers (`X-Forwarded-For`, `X-Forwarded-Proto`) are only trusted when the peer IP matches `WOQU_TRUSTED_PROXIES`. Cross-origin requests in production require explicit `WOQU_ALLOWED_ORIGINS`.
- **Safe AI Agent Guardrails**: Read-only agent tools execute automatically, while every write operation requires explicit user confirmation via preview cards and automatically creates a `pre_ai` version snapshot before modifying existing content.

## Deployment Hardening Recommendations

- Always run Woqu behind HTTPS (Nginx, Caddy, or Traefik) when exposed beyond `localhost`.
- Never enable **Local No-Auth Mode** (`local_no_auth`) on a publicly reachable instance.
- Set a dedicated `WOQU_MASTER_KEY` and back up `data/.secrets.json` alongside database backups if migrating across hosts.
- Restrict `WOQU_BIND_ADDR=127.0.0.1` in `docker-compose.yml` when using a local reverse proxy on the same host.
