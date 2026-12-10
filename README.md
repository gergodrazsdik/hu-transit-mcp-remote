# hu-transit-mcp-remote

A remote MCP server (Streamable HTTP) on Azure Container Apps for Budapest and Hungarian public
transport (BKK, MÁV, Volánbusz), from the official BKK FUTÁR API, so Claude on the web, in the
desktop and mobile apps, in Claude in Chrome and in Claude Code can answer "when is the next tram",
"how do I get to Keleti" or "which trains go to Debrecen tomorrow". A Claude plugin in this
repository bundles the connector with a skill.

It's a personal deployment: sign-in accepts only its maintainer's account. The design and its
decisions are in [docs/BRIEF.md](docs/BRIEF.md) and the [decision records](docs/adr/README.md).

## Tools

| Tool | For |
| --- | --- |
| `find_stop` | Stops and stations by (Hungarian) name |
| `nearby_stops` | Stops and stations near a position, nearest first |
| `departures` | A stop's live departure board, with delays and cancellations |
| `plan_trip` | A trip in and around Budapest, with walks, changes and live delays |
| `train_connections` | The day's direct MÁV trains between two stations or towns |
| `service_alerts` | Disruptions, closures and diversions |

## How it works

- **Server**: Go, the official MCP Go SDK, stateless; a distroless image of about 14 MB that
  starts in well under a second ([ADR 0001](docs/adr/0001-own-server-in-go.md)).
- **Azure**: one Container App in `polandcentral` (0.25 vCPU, 0.5 GiB, at most one replica), a Key
  Vault for the BKK key, all in OpenTofu ([infra/bootstrap](infra/bootstrap/README.md),
  [infra/app](infra/app/README.md)). One replica stays up from 07:00 to 23:00 Budapest time, because
  a cold start (about 20 s) is longer than Claude waits for a connector; at night the app scales to
  zero.
- **Who gets in**: the ingress accepts only Anthropic's outbound addresses (and DigiCert's, for the
  managed certificate, [ADR 0003](docs/adr/0003-certificate-and-allowlist.md)); requests from
  anywhere else get `403` without waking the app. Then Microsoft Entra ID sign-in: the server checks
  the token's issuer, audience, tenant, scope and the user's object ID.
- **Limits**: 30 tool calls a minute per user, 60 a minute in all, 500 a day (Budapest days), in
  memory, so a restart resets them (`RATE_PER_MINUTE`, `RATE_GLOBAL_PER_MINUTE`, `RATE_PER_DAY`).
- **DNS**: `hu-transit.mcp.gergodrazsdik.com` lives in a separate DNS repository, which reads the
  records from the app's live resources ([ADR 0002](docs/adr/0002-dns-in-the-dns-repository.md)).
- **Plugin**: [plugins/hu-transit](plugins/hu-transit/README.md), listed by this repository's
  marketplace.

## Costs

List prices in `polandcentral`; the monthly free Container Apps grant is per subscription, so it's
not counted.

| Item | Monthly |
| --- | --- |
| One idle replica 07:00-23:00 (0.25 vCPU and 0.5 GiB at the idle price) | about $3.95 |
| Use: about 30 conversations, each keeping the app awake about 10 minutes | about $0.15 |
| Request alert | about $0.10 |
| State storage, Key Vault keys and secret reads | under $0.10 |
| Environment, managed certificate, GHCR image, Entra app registrations | $0 |
| **Total** | **about $4.30** |

The resource group has a budget ($8 by default) that mails at 80% spent and 100% forecast.
Turning the warm hours off (`warm_hours = null`) brings the total under $1, at the price of a
failed first call after a quiet spell.

## Deploy your own

You need an Azure subscription, an Entra ID tenant where you can create app registrations and
assign users, a domain you can add a CNAME and a TXT record to, a
[BKK FUTÁR API key](https://opendata.bkk.hu), and a fork of this repository.

1. **Bootstrap** (once, from your machine): state storage and encryption, the CI identities, the
   app's resource group and budget, the Entra app registrations, and the GitHub environments,
   secrets and variables. See [infra/bootstrap](infra/bootstrap/README.md).
2. **Repository settings**: `just github-settings` applies the merge settings and the `main`
   ruleset (pull requests, signed commits, required checks).
3. **First deploy**: the image, the app infrastructure and the key, in the order
   [infra/app](infra/app/README.md#first-deploy) gives. `just bkk-key` stores the key from `pass`.
4. **Domain**: create the CNAME `<host>` to the app's hostname (`just url`) and the TXT
   `asuid.<host>` with its verification ID, set the repository variable `CUSTOM_DOMAIN` to `true`,
   and run `infra-apply`: it adds the hostname, the managed certificate and the binding.
5. **Plugin**: change the URL in [plugins/hu-transit/.mcp.json](plugins/hu-transit/.mcp.json),
   add the marketplace in claude.ai, connect the connector with your client ID (`just client-id`)
   and sign in.

Everything after that goes through pull requests: `infra-plan` plans infrastructure changes (after
approval in the `plan` environment), and merging to `main` applies them and deploys the image
(after approval in `prod`).

## Operations

| Recipe | Does |
| --- | --- |
| `just bkk-key` | Stores the BKK key from `pass` as a new Key Vault version and restarts the app |
| `just disable`, `just enable` | Kill switch: deactivates the app's revisions, and back. While off, every request gets `404` (even before the allowlist) and nothing wakes; the domain and allowlist stay. A deploy or an app change in `infra-apply` makes a new, active revision |
| `just allow-my-ip`, `just deny-my-ip` | Lets this machine through the allowlist for `curl` tests, and back (Claude Code doesn't need it: it reaches the server through the account's connector) |
| `just client-id` | Prints Claude's OAuth client ID (`hu-transit-mcp-claude`), for the connector |
| `just release` | Tags the plugin's version on `main`; the `plugin-release` workflow attaches the zip |
| `just github-settings-check` | Reports differences from the repository settings and ruleset |

The weekly `drift` workflow fails when Azure differs from the code or the certificate has less than
30 days left; the request alert mails the subscription's Owners above 300 requests an hour.

## Credits

The tools and the BKK FUTÁR client are a Go port of
[hu-transit-mcp](https://github.com/kukshaus/hu-transit-mcp) by Sergej Kukshausen, released under
the MIT License: its tool design and its knowledge of the FUTÁR API's quirks. This repository adds
the HTTP server with sign-in and rate limiting, `nearby_stops`, the Azure infrastructure, and a
Claude plugin with a skill. The ported files keep the upstream licence (see
[ADR 0001](docs/adr/0001-own-server-in-go.md)).

## Contributions

This is a personal deployment, published for reference. Pull requests and feature requests aren't
accepted. You're welcome to fork it and run your own copy under the licence below.

## Licence

The code in this repository is under [MIT No Attribution](LICENSE) (MIT-0). The parts ported from
upstream stay under its [MIT License](https://github.com/kukshaus/hu-transit-mcp/blob/main/LICENSE).
