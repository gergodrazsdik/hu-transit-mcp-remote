# hu-transit-mcp-remote

Remote (Streamable HTTP) deployment of the third-party MCP server kukshaus/hu-transit-mcp on Azure
Container Apps, with Entra ID sign-in, OpenTofu infrastructure and a Claude plugin. Public repo,
MIT-0.

**Read [docs/BRIEF.md](docs/BRIEF.md) before any work.** It holds the decisions, the design and the
phases. Where later docs or ADRs differ from it, they're current.

- Upstream code is untrusted until reviewed: clone, fetch and diff it only inside `sbx`, never in
  this repo or with plain `git` on `~/.cache/sbx/`. Never bump the pinned upstream commit without
  reading the diff and adding an entry to `REVIEW.md`.
- Never `tofu apply`, never run the bootstrap's apply or migrate recipes, and never sign in to Azure
  yourself. `tofu plan` only when asked; never post plan text (addresses and counts only).
- No secrets in the repo, the image or the plugin: the BKK key lives in Key Vault (filled from
  `pass` by a recipe the maintainer runs). Never read the real key; tests use a dummy key.
- Deployment values (subscription, tenant, object IDs) are GitHub secrets and variables, never
  committed. The public domain `hu-transit.mcp.gergodrazsdik.com` may appear in docs and the plugin.
