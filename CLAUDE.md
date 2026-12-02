# hu-transit-mcp-remote

Remote (Streamable HTTP) MCP server for Budapest and Hungarian public transport, on Azure Container
Apps, with Entra ID sign-in, OpenTofu infrastructure and a Claude plugin. Written in Go, ported
from the third-party kukshaus/hu-transit-mcp (MIT). Public repo, MIT-0.

**Read [docs/BRIEF.md](docs/BRIEF.md) and [docs/adr/](docs/adr/README.md) before any work.** The
brief holds the original decisions, the design and the phases; where an ADR differs from it, the
ADR is current.

- Upstream code is untrusted: reading it (on GitHub, or a clone in `~/.cache/sbx/`) is fine;
  cloning, fetching, building or running it only inside `sbx`, never with plain `git` on
  `~/.cache/sbx/`. Ported files keep upstream's credit (`NOTICE`).
- Never `tofu apply`, never run the bootstrap's apply or migrate recipes, and never sign in to Azure
  yourself. `tofu plan` only when asked; never post plan text (addresses and counts only).
- No secrets in the repo, the image or the plugin: the BKK key lives in Key Vault (filled from
  `pass` by a recipe the maintainer runs). Never read the real key; tests use a dummy key.
- Deployment values (subscription, tenant, object IDs) are GitHub secrets and variables, never
  committed. The public domain `hu-transit.mcp.gergodrazsdik.com` may appear in docs and the plugin.
- `main` is protected (`.github/rulesets/main.json`, applied with `just github-settings`): every
  change goes through a pull request from a branch, squash-merged, with signed commits. The PR
  title becomes the commit subject, so it's a Conventional Commit. Required checks: `lint`,
  `infra-static`, `build`, `infra-plan`; each reports on every pull request.
- DNS records live in dg-dns, never in this project (ADR 0002). dg-dns reads this app's custom
  domain records from its live resources, as it does Weesite's; say exactly what it needs and the
  maintainer changes dg-dns.
