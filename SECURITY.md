# Security Policy

## Reporting a Vulnerability

Because Tracey collects coding agent session traces from developer workstations, we treat security vulnerabilities as highest priority.

Please **do not** open a public GitHub issue for security vulnerabilities. Instead, report privately to the maintainers with:
- A clear description of the vulnerability and reproduction steps.
- Affected component (`server/`, `client/`, or deployment scripts).
- Any suggested mitigation or patch.

## Security Architecture Highlights

- **Hashed Credentials**: All device tokens (`tracey_dev_...`) and enrollment tokens (`tracey_enr_...`) are stored as SHA-256 digests in PostgreSQL; plaintext tokens are shown once at issuance. A temporary encrypted device handoff is consumed atomically and expires with the device code.
- **Least-Privilege Device Scopes**: Separate `ingest:write`, `config:read`, and `command:exec` scopes.
- **Client-Side Secret Redaction**: Common API keys, bearer tokens, and private keys are masked locally before upload.
- **Tenant isolation** uses workspace-scoped lookups and composite foreign keys for team assignments. Password signups close after initial setup. Domain enrollment requires explicit operator approval.
