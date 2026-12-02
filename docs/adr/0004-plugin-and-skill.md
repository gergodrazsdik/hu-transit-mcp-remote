# 0004: Keep the plugin; skills over MCP later

- Status: accepted (2026-11-30)
- Date: 2026-11-30
- Confirms: the brief's "Plugin and skill"

## Context and problem statement

MCP now has a way for servers to serve skills: SEP-2640, the `io.modelcontextprotocol/skills`
extension, Final since 2026-09-13 and written against protocol revision 2026-07-28
([SEP-2640](https://modelcontextprotocol.io/seps/2640-skills-extension)). If Claude loaded the
skill from the server, the plugin might not be needed.

What was found (2026-11-30):

- Claude Code loads skills from MCP servers (public beta, protocol 2026-07-28 only), but Claude
  Code here uses the local hu-transit-mcp-box, so that doesn't help.
- Anthropic's announcement says skills over MCP are "in public beta in Claude and Claude Code", on
  by default for Pro, Max and Ultra. No doc confirms custom connectors in claude.ai web, Desktop
  or mobile; [anthropics/claude-ai-mcp#1160](https://github.com/anthropics/claude-ai-mcp/issues/1160)
  is open without an answer. Anthropic's connector docs still recommend a plugin with the connector
  plus a skill.
- claude.ai drops the server's `instructions` field
  ([anthropics/claude-ai-mcp#93](https://github.com/anthropics/claude-ai-mcp/issues/93)), so for
  claude.ai the guidance has to be in the tool descriptions and the skill.
- FastMCP 4.1.6 serves the extension behind `experimental_skills=True`; with the Go rewrite
  ([ADR 0001](0001-own-server-in-go.md)) that no longer applies, and go-sdk's support wasn't checked.

## Decision outcome

Keep the plugin as the brief designs it: the remote server in `.mcp.json` plus the skill. Put the
essentials (Hungarian stop names, Budapest local time, which tool for which question) in the tool
descriptions too, so a client without the skill still gets them.

Revisit serving the skill from the server when Claude's docs confirm it for custom connectors and
go-sdk supports the extension; then make sure the plugin's skill and the server's don't both load
under different names.

## Amendment (2026-12-02): Claude Code uses the remote server

hu-transit-mcp-box is archived and Claude Code uses this server through the plugin, so the first
point above no longer holds: skills over MCP would now reach Claude Code too. The decision stands
until claude.ai's custom connectors get them, since the plugin's skill already covers every client.
