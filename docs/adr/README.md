# Architecture decision records

Decisions made after [the brief](../BRIEF.md). Where an ADR and the brief differ, the ADR is
current.

| ADR | Title | Status |
| --- | --- | --- |
| [0001](0001-own-server-in-go.md) | Our own server, in Go, instead of the pinned upstream | accepted |
| [0002](0002-dns-in-the-dns-repository.md) | DNS records in the shared DNS repository | accepted, amended for dg-dns |
| [0003](0003-certificate-and-allowlist.md) | Managed certificate with DigiCert in the allowlist | accepted |
| [0004](0004-plugin-and-skill.md) | Keep the plugin; skills over MCP later | accepted |
| [0005](0005-app-registration-in-the-bootstrap.md) | The Entra app registration in the bootstrap | accepted, amended by 0006 |
| [0006](0006-separate-oauth-client.md) | A separate OAuth client registration for Claude | accepted |
