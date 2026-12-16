---
title: Observe an editor workflow
description: Set up an isolated practice site, observe publication and recovery, and record accessibility findings.
type: how-to
audience: developer
since: "0.15.0"
---

# Observe an editor workflow

Use a clean checkout of the candidate, Go 1.27.1 or later, Git, Bash and Python 3. Use a fresh directory and a clean shell without deployment credentials. Keep the site on loopback. Use fictional data and a different site for each participant. The script copies tracked starter files from HEAD. It enables page history, an editable **Practice links** menu, search metadata, redirects and a two-minute anonymous cache on the copy only.

For the appearance walkthrough, open `/manage/appearance` as the designated editor. Check focus, contrast feedback, the phone preview and the public page before applying. Apply, restore and check that a second account cannot edit the design. Record the result with the other tasks.

## Prepare a local session

From the repository root, run the following commands. Keep this terminal open.

```bash
practice=$(mktemp -d)
TRAINING_APPEARANCE_EDITOR=editor@example.test bash scripts/editor/training.sh "$practice/site" flatfile checkout
cd "$practice/site"
./site-app user:create editor@example.test
./site-app user:create partner@example.test
./site-app serve
```

Use `database` instead of `flatfile` for SQLite. Use `published` instead of `checkout` to build against the version in the standalone starter's go.mod without a workspace override. Check the version printed during setup. Before the release that version is the previous public beta.

Open [the panel](http://127.0.0.1:8000/cp) in two independent browser profiles and [the public site](http://127.0.0.1:8000/) in a third, signed out. Use a synthetic image with an obvious subject. Leave delivery workers and the scheduler stopped. Practice scheduling a day ahead and use **Publish now** for the immediate release. After the session, stop the process, close the profiles and retire the temporary site. Never reuse its key or passwords.

## Give the editor this brief

> A visitor needs directions to accessible parking. Create a page called “Visit the vineyard” with a text block and a cover image. Make the image understandable to someone who cannot see it. Preview the draft, publish it, and check the page as a visitor. Now change the hours, schedule that update for tomorrow, then release it early. You discover that the new hours were incorrect. Bring back the first published version and show what visitors see.

Start timing when the editor sees the signed-in dashboard. Stop the first timer when a signed-out visitor sees the intended page. Stop the second when the original hours are visible again. Let participants choose their own route. Record spontaneous requests for help and any intervention. Do not count a coached completion as independent. Keep only anonymous session codes. Never put credentials, preview links, private recordings or personal details in a public issue.

## Observation sheet

Copy this table into the team's private notes. Use one row per participant and repeat the same task after fixing the largest obstacle. Record the build and storage driver for each session.

| Session | Pilot and build | First publish | Restored at | Failed steps and help requests | Independent publish and recovery | Retest |
| --- | --- | --- | --- | --- | --- | --- |
| A | | | | | | |
| B | | | | | | |
| C | | | | | | |

Observe at least three first-time editors across the pilots. Group failures by task, prioritize any blocked completion, then address the most frequent or time-consuming issue. Record the fix and the repeat outcome before signing off.

## Screen-reader and keyboard walkthrough

Record the OS, browser, screen reader and versions, viewport, zoom level, input method, driver and commit. Capture the actual spoken feedback and focus destination at each step. Use a real screen reader such as VoiceOver with Safari or NVDA with Firefox. Repeat at 200% browser zoom and at a narrow viewport down to 320 CSS pixels.

| Task | Expected result | WCAG 2.2 AA review |
| --- | --- | --- |
| Leave a Text block empty and save | The summary announces the problem. Activate its link and confirm focus reaches the invalid text field with the correction available. | 3.3.1, 3.3.3, 4.1.3 |
| Upload a cover, set alt text and close the dialog with Escape | The dialog has a name. Focus stays inside while open and returns to its trigger. Check the published image description. | 1.1.1, 2.1.2, 2.4.3, 4.1.2 |
| Move Blog before About in Practice links | Tab to Move up and press Enter. Confirm the new position is spoken and the public menu changes after saving. | 2.1.1, 2.5.7, 4.1.3 |
| Preview, schedule, publish and restore | Controls remain reachable with visible, unobscured focus. No text or action disappears at zoom. Read back the time zone, status and restored heading. | 1.4.4, 1.4.10, 2.4.7, 2.4.11 |
| Have the partner save a competing title | The review heading receives focus. Both values and choices are understandable. Apply one and verify the result before saving. | 2.4.3, 3.3.2, 4.1.2 |

Record each finding with the task, expected and observed behavior, applicable criterion, impact, fix and retest evidence. A critical task without an accessible completion path blocks release. Browser automation checks semantics and focus but cannot establish what a screen reader announces. Keep human results pending until directly observed.
