# Hungarian public transport

Live public transport in Budapest and Hungary for Claude, from the official BKK FUTÁR API: BKK
metro, tram, bus, trolleybus and HÉV, MÁV trains nationwide and Volánbusz. Ask when the next tram
leaves, how to get across town, which trains run between two towns tomorrow, or whether a line is
disrupted.

The plugin bundles the `hu-transit` connector
(`https://hu-transit.mcp.gergodrazsdik.com/mcp`) and a skill that tells Claude which tool fits
which question, how to write Hungarian stop names, that times are Budapest local time, and how to
answer briefly.

## Who can use it

The connector signs in with Microsoft Entra ID and accepts only its maintainer's account: it's a
personal deployment of [hu-transit-mcp-remote](https://github.com/gergodrazsdik/hu-transit-mcp-remote),
which you can deploy for yourself. The skill works with any server that has the same tools, such
as the local [hu-transit-mcp](https://github.com/kukshaus/hu-transit-mcp) this one is ported from.

## Install

1. In claude.ai, open **Customize > Plugins**, choose **Add > Add marketplace** and enter
   `gergodrazsdik/hu-transit-mcp-remote`, then install **hu-transit**. Or upload the zip from the
   repository's releases with **Add > Upload plugin**.
2. Connect the connector. Entra ID has no dynamic client registration, so Claude needs the app
   registration's client ID: add the server under **Customize > Connectors > Add custom
   connector** with the URL above and the client ID under **Advanced settings** (no secret), then
   connect and sign in with Microsoft. Because the plugin uses the same URL, Claude shows one set
   of tools.
3. Ask something like "When is the next M2 from Deák Ferenc tér?"

In Claude Code, install it with:

```text
/plugin install hu-transit --marketplace gergodrazsdik/hu-transit-mcp-remote
```

There the plugin's server can't connect: the server only accepts requests from Anthropic's
addresses. Turn it off with `/mcp` and keep a local server; the skill still applies.

## Data

Your questions' stops, places, coordinates, times and line numbers go to the server, which asks
the BKK FUTÁR API and returns the answer. Microsoft Entra ID handles the sign-in; the server reads
your account's object ID from the token to check access and count rate limits, in memory only. Its
logs hold each request's method, path, status and duration and each tool call's name, duration and
outcome, not the questions themselves; an unexpected error is logged with its message. Nothing is
stored.

## License

MIT No Attribution: see [LICENSE](LICENSE).
