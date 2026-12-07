---
id: 01M97R8NXR9FWB7S4AR5ZRQ6TR
status: published
date: 2026-11-23
created_at: 2026-12-07T00:00:00Z
updated_at: 2026-12-07T00:00:00Z
title: Working with agents
excerpt: Skriveri has an MCP server, so an AI agent can list collections, learn what a post must contain, and draft entries under the same rules as you.
category: agents
series: guide
featured: true
related:
  - 01M97R8KZ8QT0D7WX3HK199Z3R
  - 01M97R8MYGFRY2ZWAVD49CJGDH
---

Skriveri is built to be operated by agents as well as people. This site comes ready for it.

## The MCP server

The [Model Context Protocol](https://modelcontextprotocol.io) lets an agent call tools that an application provides. Skriveri's tools list collections, describe a collection's blueprint as JSON Schema, and read, search, create, update, and delete entries. Every write goes through the same validation as the control panel, and errors say exactly which field is wrong and what a valid value looks like.

This project has a `.mcp.json` file that starts the server for you:

```json
{
  "mcpServers": {
    "skriveri": {
      "command": "go",
      "args": ["run", ".", "skriveri:mcp"]
    }
  }
}
```

Open the project in an MCP client that reads `.mcp.json`, such as Claude Code, and ask it to "draft a post about our opening hours". It will look at the blog's schema first, then create a **draft**. Agents create drafts unless you ask them to publish, so you review what they wrote in the control panel before anyone sees it.

## Agents in your editor

A coding agent doesn't need the server to work with flat-file content. Entries are Markdown files, so an agent can edit them like any other file and you review the diff. `AGENTS.md` in this project tells it where things are. Afterwards, `laravel skriveri:doctor` checks that every file still reads.

## The console, too

Every `skriveri:*` command prints JSON with `--json`, for scripts and agents alike:

```bash
laravel skriveri:entries blog --json
laravel skriveri:entry blog working-with-agents --json
```

## Remote agents

An agent that doesn't run in your project can connect over HTTP once you turn the route on with a secret token. It's off by default; `.env.example` shows the two settings, and Skriveri's documentation covers the rest.
