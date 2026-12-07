---
id: 01M96QA4GMS53DY9R9YWW60PDZ
created_at: 2026-12-06T22:22:33Z
updated_at: 2026-12-06T22:22:33Z
status: published
date: 2026-11-26
title: Let agents write the first draft
excerpt: Skriveri's MCP server lets an agent list collections, read the schema, and create or update entries, held to exactly the same rules as the control panel.
category: agents
tags:
  - agents
  - mcp
  - laravel-go
related:
  - 01M96QA4GPQ86YAJCMCJR2AVTS
  - 01M96QA4GS4M46KEJZK412P880
---

Being operable by agents is the reason Skriveri exists. Its [Model Context Protocol](https://modelcontextprotocol.io) server exposes the same service layer that the control panel and the console commands call.

## Over standard input and output

An agent running in your project starts the server as a command:

```bash
go build -o app . && ./app skriveri:mcp
```

No token is needed: anyone who can run your application's commands already has access to its content.

## Over HTTP

For a hosted assistant, turn on the HTTP route and give it a long secret:

```ini
SKRIVERI_MCP_ENABLED=true
SKRIVERI_MCP_TOKEN=a-token-of-at-least-32-characters
```

## Safe by default

1. New entries are **drafts** unless the agent is asked to publish.
2. Every write is validated against the blueprint.
3. `--read-only` removes the tools that change content altogether.
4. With content in Git, every change an agent makes is a diff you review.

A typical session: the agent calls `list_collections`, then `get_collection` to read the blueprint and JSON Schema, then `create_entry` with a draft. You read it in the control panel, and publish it when it's ready.
