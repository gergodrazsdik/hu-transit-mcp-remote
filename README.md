# hu-transit-mcp-remote

A remote MCP server (Streamable HTTP) on Azure Container Apps for Budapest and Hungarian public
transport (BKK, MÁV, Volánbusz), from the official BKK FUTÁR API, so Claude on the web, in the
mobile apps, in Claude in Chrome and in the desktop app can use it as a custom connector.

**Status: in design.** The plan is in [docs/BRIEF.md](docs/BRIEF.md) and the
[decision records](docs/adr/README.md).

## Credits

The tools and the BKK FUTÁR client are a Go port of
[hu-transit-mcp](https://github.com/kukshaus/hu-transit-mcp) by Sergej Kukshausen, released under
the MIT License: its tool design and its knowledge of the FUTÁR API's quirks. This repository adds
the HTTP server with sign-in and rate limiting, the Azure infrastructure, and a Claude plugin with
a skill. The ported files keep the upstream licence (see
[ADR 0001](docs/adr/0001-own-server-in-go.md)).

## Contributions

This is a personal deployment, published for reference. Pull requests and feature requests aren't
accepted. You're welcome to fork it and run your own copy under the licence below.

## Licence

The code in this repository is under [MIT No Attribution](LICENSE) (MIT-0). The parts ported from
upstream stay under its [MIT License](https://github.com/kukshaus/hu-transit-mcp/blob/main/LICENSE).
