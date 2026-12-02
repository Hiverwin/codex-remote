# Security Policy

## Reporting a vulnerability

Please use GitHub's private security advisory feature instead of opening a public issue. Do not include SSH passwords, API keys, device codes, proxy subscriptions, or `~/.codex/auth.json` in a report.

## Security boundaries

Codex Remote never asks for or stores an SSH password. OpenSSH reads it directly. The local configuration contains only the SSH host, username, port, remote directory, selected loopback proxy route, and the user's explicit sandbox choice.

The remote helper listens only on `127.0.0.1`. Enabling `danger-full-access` reduces Codex's isolation inside the remote container, so it always requires explicit confirmation.

Only the helper files under `~/.local/share/codex-remote` and `~/.local/state/codex-remote` are removed by `uninstall`; Codex credentials and project files are preserved.
