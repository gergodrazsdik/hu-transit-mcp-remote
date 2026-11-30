# hu-transit-mcp-remote

Runs [kukshaus/hu-transit-mcp](https://github.com/kukshaus/hu-transit-mcp) as a remote MCP server
(Streamable HTTP) on Azure Container Apps, so Claude on the web, in the mobile apps, in Claude in
Chrome and in the desktop app can use it as a custom connector. It answers Budapest and Hungarian
public transport questions (BKK, MÁV, Volánbusz) from the official BKK FUTÁR API.

**Status: in design.** The plan is in [docs/BRIEF.md](docs/BRIEF.md).

## Credits

The MCP server itself (its tools, the BKK FUTÁR client and the transport logic) is
[hu-transit-mcp](https://github.com/kukshaus/hu-transit-mcp) by Sergej Kukshausen, released under
the MIT License. This repository adds only the packaging around it: a pinned, reviewed build of the
upstream code in a container image, an HTTP entry point with sign-in and rate limiting, the Azure
infrastructure, and a Claude plugin with a skill. The image keeps the upstream licence (see
[docs/BRIEF.md](docs/BRIEF.md#repository-licence-and-credit)).

## Contributions

This is a personal deployment, published for reference. Pull requests and feature requests aren't
accepted. You're welcome to fork it and run your own copy under the licence below.

## Licence

The code in this repository is under [MIT No Attribution](LICENSE) (MIT-0). The upstream server it
packages stays under its own [MIT License](https://github.com/kukshaus/hu-transit-mcp/blob/main/LICENSE).
