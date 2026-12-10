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
which you can deploy for yourself. The skill also works with the local
[hu-transit-mcp](https://github.com/kukshaus/hu-transit-mcp) this one is ported from, which has
the same tools except `nearby_stops`.

## Install

1. In claude.ai, open **Customize > Plugins**, choose **Add > Add marketplace** and enter
   `gergodrazsdik/hu-transit-mcp-remote`, then install **hu-transit**. Or upload the zip from the
   repository's releases with **Add > Upload plugin**.
2. Connect the plugin's connector when Claude asks (or on the plugin's **Connectors** tab). Entra
   ID has no dynamic client registration, so choose the custom OAuth option and enter the client
   ID of the `hu-transit-mcp-claude` registration (`just client-id` prints it; no secret), then
   sign in with Microsoft.
   If you added the server earlier as a custom connector, remove it: the plugin's connector
   replaces it.
3. Ask something like "When is the next M2 from Deák Ferenc tér?"

In Claude Code, the plugin installed in claude.ai syncs in and uses the connector you connected
there, which reaches the server from Anthropic's addresses, so it works from any machine. Installing
it in Claude Code alone hasn't been tried; Claude Code might then connect from your own machine,
which the server's allowlist refuses:

```text
/plugin install hu-transit --marketplace gergodrazsdik/hu-transit-mcp-remote
```

## Updates

A new version is a tag in the repository; the marketplace reads `main`. Claude Desktop's automatic
sync can take a while to notice one: open the plugin, choose **Check for updates**, then
**Update**. When a release adds or changes tools, also refresh the connector's tools (on the
plugin's **Connectors** tab), or Claude keeps the old list.

## Data

Your questions' stops, places, coordinates, times and line numbers go to the server, which asks
the BKK FUTÁR API and returns the answer. Microsoft Entra ID handles the sign-in; the server reads
your account's object ID from the token to check access and count rate limits, in memory only. Its
logs hold each request's method, path, status and duration and each tool call's name, duration and
outcome, not the questions themselves; an unexpected error is logged with its message. Nothing is
stored.

## License

MIT No Attribution: see [LICENSE](LICENSE).
