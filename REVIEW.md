# Review instructions

For any reviewer, person or agent, of a change to Skriveri. Changes can go straight to `main`, so review before the push: `git diff origin/main`, with uncommitted work included.

## What matters most

The worst failures here are a stored value that runs script in someone's browser, and content or submissions shown to someone who may not see them. Either is always **Important**.

1. **Injection.** For every value the change reads, stores, or shows, follow it from where it enters to each place it is shown: the public site, the control panel, live previews, email, the Content API, and MCP results. Check it against "Untrusted content" in `AGENTS.md`. Look hardest at:
   - a new or changed entry in `reviewedTrustedHTML` (`trusted_html_test.go`): is the stated reason true?
   - links, redirects, and image sources: is the protocol checked against an allowlist, after parsing?
   - uploads and asset types: could the browser run the file?
   - anything in `starter/` or a theme's views, where a site builder will copy the pattern.
2. **Access.** Drafts, future entries, working copies, previews, and form submissions stay out of public pages, shared caches, and the Content API. Every new route or tool checks its `Ability`.
3. **Lost content.** Both storage drivers behave alike, and a failed or competing save loses nothing.

## How to report

- Give a file and line for each finding, and the input that triggers it.
- If a bug is part of a pattern, name every other place that has it.
- A fix for an injection bug needs a test that fails without it.
- Skip `dist/`, lockfiles, and what CI already checks.
- Style and naming are nits. Report five at most.
- This repository is public. Send the maintainer the details of an exploitable bug privately, as `SECURITY.md` says.
- If you find nothing, say which paths you followed.
