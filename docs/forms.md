# Forms

A form is a YAML file with its fields inline. Visitors post it to a route Skriveri provides, the submissions are kept outside your content, and each one can be sent on by email, to a webhook, or to a connector of your own. You build forms in the control panel, write them as files, or have an agent make them; all three produce the same file.

This page is the reference. To draw a form on a page, see [Rendering your site](rendering.md#forms). For the console and agent tools, see [Console commands](#console-commands) and [Agents](agents.md#forms).

- [A contact form in two minutes](#a-contact-form-in-two-minutes)
- [Putting a form on a page](#putting-a-form-on-a-page)
- [The form file](#the-form-file)
- [Field types](#field-types)
- [Conditions](#conditions)
- [Access](#access)
- [Connections](#connections)
- [Uploads](#uploads)
- [Spam](#spam)
- [Submissions](#submissions)
- [Retention and pruning](#retention-and-pruning)
- [Export](#export)
- [Fake submissions](#fake-submissions)
- [Settings](#settings)
- [Console commands](#console-commands)
- [Using forms from Go](#using-forms-from-go)
- [Limits](#limits)

## A contact form in two minutes

```bash
./app skriveri:make:form contact --to hello@example.com
```

writes `content/forms/contact.yaml` with a name, an email, and a message field, and an email connection that sends each submission to that address (with the visitor's email as the reply-to). Put it on a page:

```html
{{template "skriveri::form" (skriveriForm "contact")}}
```

The form posts to `/skriveri/forms/contact`. Every submission is kept under `storage/skriveri/submissions`, and sent as an email through the application's mail settings.

## Putting a form on a page

A developer draws a form with one template line naming its handle, as above. To let an editor choose which form a page shows, give the blueprint a `form` field and draw the field's form instead:

```yaml
# content/blueprints/page.yaml
fields:
  - handle: form
    type: form
    display: Form
    instructions: Shown below the page's text.
```

```html
{{with .Entry.Form "form"}}{{template "skriveri::form" .}}{{end}}
```

The same works for a global set's field (`{{with (skriveriGlobal "site").Form "contact_form"}}`). A `form` field also works inside a replicator's set, so a page can have a sign-up block: draw it in the set's view with `{{with .Form "form"}}{{template "skriveri::form" .}}{{end}}` (see [Rendering blocks through views](rendering.md#rendering-blocks-through-views)). The editor sees a select of the forms they may view, with an empty choice (a required field has none), and a link to the chosen form's builder if they may configure it. Create the form in the control panel first, so a contact form is an ordinary form that an editor makes, changes, and places like any other. A field can offer only some forms with `config: {forms: [contact, survey]}`.

`.Entry.Form` is nil when the field is empty, forms are turned off, or the chosen form was deleted since, so `{{with}}` draws nothing and the page still renders. A deleted form is reported by `skriveri:doctor` and the dashboard: the entry or global set, the field, and the forms there are. Saving does not refuse a handle that names no form, so deleting a form never blocks an editor from saving other changes to a page that names it. The agent tools and the JSON Schema describe the field as a handle string, with the allowed handles when `forms` is set.

`skriveriForm .Entry.Data.form` also takes the field's value, and draws nothing when it is empty, but a form that no longer exists is an error there, as for any handle written in a template.

## The form file

A form is `content/forms/<handle>.yaml`. The handle is the file name: up to 64 lowercase letters, digits, hyphens, and underscores, starting with a letter or digit. Keys are written in this order, and unknown keys are an error:

```yaml
title: Contact
submit_label: Send message
store: true
honeypot: fax_number
honeypot_behavior: ignore
success: Thanks. Your message has been received.
redirect: /thanks
retention_days: 365
access:
  close_at: 2027-12-31T23:59:00Z
  limit: 500
  limit_period: month
  require_login: false
  closed_message: This form is closed.
  login_message: Sign in to send a message.
fields:
  - handle: name
    type: name
    display: Your name
    required: true
  - handle: email
    type: email
    display: Email
    required: true
  - handle: topic
    type: select
    display: Topic
    config:
      options:
        sales: Sales
        support: Support
        other: Other
  - handle: order
    type: text
    display: Order number
    if:
      match: all
      rules:
        - field: topic
          is: equals
          value: support
  - handle: message
    type: textarea
    display: Message
    required: true
    config:
      max_length: 5000
connections:
  email:
    - id: 01M9J9VSMHD62VQA446E906C2E
      reply_to:
        - field:email
      subject: New message from {{name}}
      to:
        - hello@example.com
config: {}
```

| Key | What it does |
| --- | --- |
| `title` | The form's name for people. Optional; the handle is used without it. |
| `submit_label` | The submit button's text. `Submit` unless set. |
| `store` | Whether submissions are kept. `true` unless set. With `store: false` a submission exists only as the jobs that deliver it (see [Connections](#connections)), so the form needs at least one enabled connection. |
| `honeypot` | The name of the honeypot input. `fax_number` unless set; `""` turns the honeypot off. See [Spam](#spam). |
| `honeypot_behavior` | `ignore` (the default) drops a submission that fills the honeypot; `spam` keeps it with the status `spam`, which needs `store: true`. |
| `success` | The message shown after a submission. `Thanks. Your submission has been received.` unless set. |
| `redirect` | A local path to send visitors to instead of back to the page, such as `/thanks`. It must start with one `/`: no host, scheme, `//`, backslash, space, or control character. |
| `retention_days` | Delete submissions older than this many days. Unset keeps them. See [Retention and pruning](#retention-and-pruning). |
| `access` | When the form takes submissions. See [Access](#access). |
| `fields` | The form's fields, or `sections` to group them (not both). |
| `sections` | Sections of fields: `display`, `instructions`, `if`, and `fields`. A form with one plain section is written back as flat `fields`. |
| `connections` | Where submissions go, by connector. See [Connections](#connections). |
| `config` | Values for settings that extensions add to forms (see [Extensions](extensions.md#forms)). Keys no installed extension describes are refused. |

A field has `handle`, `type`, `display`, `instructions`, `required`, `config`, `if`, and, for a `group`, `fields`. Handles are unique across the whole form, groups included, and these are reserved: `_token`, `_form`, `id`, `date`, and the honeypot's name. Layout types (`heading`, `paragraph`, `banner`, `spacer`) can't be `required`.

A form is validated when it is saved: every problem is listed with the field and the rule, and what a valid value looks like. `skriveri:doctor` reports a form file that is invalid, a connection whose connector isn't installed or whose settings are wrong, and a `{{token}}` or `field:` that names a field the form doesn't have.

Forms are configuration, so they live in files whichever storage driver you use, and `skriveri:export` and `skriveri:import` carry them. Submissions are not copied (see [Submissions](#submissions)).

## Field types

There are 26. Forms have a field type registry of their own, apart from the fields of entries: a visitor's input needs types (rating, ranking, upload) and a way to read an HTML post, word a value, and make fake data that content fields don't. `skriveri:form:fieldtypes` lists them with their config keys.

Every input type also takes `placeholder` and `autocomplete` (text up to 200 characters, one line) and `width` (`full` or `half`) in its `config`, unless the table says otherwise. The layout types take none of them.

| Type | Value stored | Config |
| --- | --- | --- |
| `text` | Text | `max_length` (10,000 unless set) |
| `textarea` | Text | `max_length`, `rows` |
| `email` | An email address | |
| `name` | Text, at most 200 characters | |
| `url` | An `http` or `https` URL, at most 2048 characters | |
| `phone` | Text of 5 to 30 characters: digits, spaces, and `+-().`, with at least 3 digits | |
| `number` | A number, or a decimal string when `decimals` is above 0 | `min`, `max`, `decimals` (0 to 10) |
| `currency` | A decimal string with two places | `currency` (ISO 4217 code, `USD` unless set), `min` (0 unless set), `max` |
| `date` | `YYYY-MM-DD` | `min`, `max`: a date, or `today` |
| `time` | `HH:MM` | |
| `select` | One option's value | `options` (at least one) |
| `radio` | One option's value | `options` (at least one) |
| `checkboxes` | A list of option values | `options`, `min_items`, `max_items` |
| `image_choice` | One option's value, or a list with `multiple` | `options` (each needs an `image`, an asset path), `multiple` |
| `yes_no` | `true` or `false` | |
| `toggle` | `true` or `false`; absent is `false` | When `required`, it must be on |
| `dictionary` | A code from a built-in list | `dictionary` (required): `countries`, `currencies`, or `timezones` |
| `scale` | A whole number | `min` (1), `max` (5), `min_label`, `max_label`; at most 11 points |
| `rating` | A whole number from 1 | `max` (3 to 10, 5 unless set) |
| `ranking` | Every option's value, in the visitor's order | `options` (at least 2) |
| `upload` | One entry per file: `{name, size, type, path?}` | `max_files` (1 to 20, 1 unless set), `max_size` (bytes), `extensions` (lowercase, no dots), `store`, `folder`, `random_names` |
| `heading` | None | `text` (one line) |
| `paragraph` | None | `text` |
| `banner` | None | `text`, `tone` (`info`, `success`, or `warning`) |
| `spacer` | None | |
| `group` | None: its fields' values are stored flat | `fields` |

`options` is a list of values, a list of `{value, label}` (with `image` for `image_choice`), or a map of value to label, which is sorted by value when written. A `toggle` coerces `on`, `1`, `true`, and `yes` to on.

A `group` draws its fields in a `<fieldset>`, and their values sit beside every other field's in a submission, by handle, so conditions, columns, and emails need no nesting.

## Conditions

A field or section with `if` is shown, validated, stored, and emailed only when its conditions hold. A field the visitor never saw is never required, and a value posted for a hidden field is dropped.

```yaml
if:
  match: any        # all (the default) or any
  rules:
    - field: topic
      is: one_of
      value: [sales, support]
```

| Operator | True when |
| --- | --- |
| `equals`, `not` | The value is, or is not, the rule's. A number and its text are equal (`3` and `"3"`). |
| `contains`, `not_contains` | The text has, or lacks, the rule's value as a substring; a list has, or lacks, it as an item. |
| `empty`, `not_empty` | The field has no value, or has one. They take no `value`. |
| `greater_than`, `less_than` | The number is above, or below, the rule's. |
| `one_of` | The value is one of the rule's list. `value` must be a list. |

A form has at most 50 rules. A rule names an input field that comes earlier in the form. Text compares byte by byte, so case matters. The server decides; `form.js` only shows and hides fields as the visitor types, so a form works without it.

## Access

```yaml
access:
  close_at: 2027-12-31T23:59:00Z
  limit: 500
  limit_period: month
  require_login: true
  closed_message: Entries are closed.
  login_message: Sign in to enter.
```

| Key | What it does |
| --- | --- |
| `close_at` | The form stops taking submissions at this time. |
| `limit` | At most this many submissions in the period. |
| `limit_period` | `total` (the default), `day`, `week`, or `month`, by the application's time zone. |
| `require_login` | Visitors must be signed in. The application's own sign-in decides who is. |
| `closed_message` | What visitors read when the form is closed or full. |
| `login_message` | What visitors read when they must sign in. |

The limit counts submitted (not spam) submissions that are not fake, since the period started. A restricted form answers with a code a person or an agent can act on: `form_closed`, `form_limit_reached`, or `login_required`; the page shows the form's message in place of the fields.

Use a stored form for limited capacity. A `store: false` form retains no responses to count. The count spans all sites. The page can cache a count for five seconds, but the built-in stores check capacity again when saving a real response. Concurrent submissions competing for the last place cannot both succeed. A refusal at this stage removes temporary uploads and skips delivery. A moderator can still reclassify spam and an operator can import historical responses.

- **Database.** Run `migrate` before accepting submissions on RC.2. The new `skriveri_form_locks` table holds only a handle per limited form. Its row serializes the count and save within one transaction.
- **Flat files.** Use a filesystem shared by all writers that supports exclusive advisory locks on Linux, macOS and BSD. Leave the hidden `.<handle>.lock` files in the submissions root in place. The OS releases the lock on exit. On other platforms an exclusive directory serves as the lock. After an interrupted write on those platforms, stop all writers and check for a leftover lock directory before removing it. A submission file that cannot be read takes a place, so it neither frees one nor closes the form; `skriveri:doctor` reports it.
- **Custom stores.** Implement `storage.LimitedSubmissionRepository` for atomic admission across processes and application instances. With the original repository interface alone, Skriveri serializes admission within one CMS instance.

## Connections

A connection sends each submission to a destination, by a connector. They are the `connections` of the form file, keyed by connector handle; Skriveri has two, `email` and `webhook`, and `Config.FormConnectors` or an [extension](extensions.md#forms) adds more.

```yaml
connections:
  email:
    - id: 01M9J9VSMHD62VQA446E906C2E
      to:
        - sales@example.com
        - field:email
      subject: "{{name}} wrote to us"
  webhook:
    - id: crm
      enabled: false
      if:
        match: all
        rules:
          - field: topic
            is: equals
            value: sales
      url: https://example.com/hooks/contact
```

Every connection has an `id` of 1 to 64 letters, digits, hyphens, and underscores, unique within the form (the panel and `skriveri:make:form` make a ULID), `enabled` (on unless `false`), an optional `if` (conditions on the submission), and the connector's own settings, written in alphabetical order.

When a submission is finalised, each enabled connection whose conditions hold becomes one queued job, `skriveri.deliver-form`. A failing destination never fails the visitor's submission and never stops the others. A job tries up to 3 times (5 for a webhook), waiting 10 seconds, 1 minute, 5 minutes, then 15 minutes between tries, and each try has 2 minutes. The job carries the submission, so a form with `store: false` delivers too, and it reads the connection from the form file when it runs, so a connection you switch off or remove stops. When the form stores submissions, the job also reads the stored submission again when it runs, and skips it if it was deleted (by hand, or by the prune) or marked as spam since it was queued; the values it delivers are the ones it carries. A connector may mark a failure permanent (see [Extensions](extensions.md#forms)), which ends the retries at once. The last 10 failures are kept in the application's cache, so a failure on a queue worker reaches `skriveri:doctor` in any process (use a cache store the processes share), naming the form, connection, and cause, never the submission's values. A process also lists the failures it met that the cache does not hold, such as one recorded while the cache did not answer.

A stored submission whose connections could not be dispatched (the queue refused the job, or a connector could not be called) is kept without a finalized time, and its listeners wait. `skriveri:submission:redeliver <form> <id>` (the `redeliver_submission` agent tool, or `CMS.RedeliverSubmission`) dispatches it again and finalizes it. The submission keeps the IDs of the connections already dispatched (`dispatched`), so a redelivery sends only the ones that failed, and the files already moved to the assets keep their paths, so each attempt neither repeats a delivery nor copies the files again. The submission is claimed while it is delivered (in the application's cache, so use a store the processes share, and in the process): from before it is first saved until its first dispatch is recorded, during a redelivery, and while marking it as spam or not spam changes it (which reads it again under the claim, so it never undoes what a delivery recorded). Two calls at once deliver once, and the second is refused with `form_delivery_failed`: try it again once the first is done. When the claim cannot be taken because the cache does not answer, the submission is kept without dispatching anything, to be redelivered once the cache answers; the files of fields that say `store: true` are moved to the assets all the same, and their paths saved. `skriveri:doctor` (and the dashboard) lists every stored submission that is not finalized, not spam, not fake, and older than 15 minutes, each with the exact `skriveri:submission:redeliver <form> <id>` to run (20 for each form, and how many more). It reads them from the submission store, not the cache, so a doctor run in any process sees a submission another process kept while the cache was down, and one stays listed until it is redelivered or marked as spam. The store selects them itself: the database driver with a query, and the flat-file driver by reading only the files it has not already read as finalized since they last changed. A spam, an already finalized, or a being-delivered submission is refused. Files that cannot be moved to the assets fail the dispatch before any connection is sent; the fields whose files were already moved keep their paths, so a redelivery does not copy them again.

A connection is recorded as dispatched when the attempt ends, not as each one is sent, so a connection can be sent twice only when the process stops (or the submission cannot be saved, which is reported) between sending it and recording it, or when a delivery outlives the claim's 15 minutes.

With the `database` queue connection, run `laravel queue:work` so jobs run; with `sync` they run inside the request. For a form with `store: false`, a submission that can't be dispatched, or a form with no enabled connection, answers `503` with the code `form_delivery_failed` rather than losing the visitor's message.

### The email connector

| Setting | What it does |
| --- | --- |
| `to` | Recipients: an address, `Name <address>`, or `field:<handle>` for an email field of the form. Required; at most 50 items. |
| `cc`, `bcc` | The same. |
| `from` | One sender. The application's `MAIL_FROM_ADDRESS` unless set. |
| `reply_to` | The same as `to`. `field:email` lets you reply to the visitor. |
| `subject` | A template. `New submission: <title or handle>` unless set. It is collapsed to one line. |
| `body` | A Markdown template for the message. |
| `html_view`, `text_view` | Views of your own. `html_view` is `skriveri::mail.submission` unless set. |
| `attachments` | Attach uploaded files, up to 20 MiB together. |
| `mailer` | The application's mailer to send through. |

By default `html_view`, `text_view`, `mailer`, and `from` take any value, so whoever may edit a form's connections can mail themselves any view of the application, through any mailer, from any sender. Where that is a delegated role, limit them: `FormEmailViews` (`SKRIVERI_FORMS_EMAIL_VIEWS`, for both views), `FormEmailMailers` (`SKRIVERI_FORMS_EMAIL_MAILERS`), and `FormEmailSenders` (`SKRIVERI_FORMS_EMAIL_SENDERS`) are comma-separated lists, empty (no limit) unless set. With a list, the panel offers those values for the views and the mailer, saving a connection with another is refused (a fixed `from` address too; a `from` of `field:<handle>` is checked when the email is sent), and a connection already saved with one fails its delivery for good, naming the setting.

An address in a form file is fixed: `to` doesn't read your `.env`, so a form file in Git names its recipient. A `field:<handle>` recipient is only the form's email fields. Where no form should mail an address a visitor types, set `FormEmailFixedRecipients` (`SKRIVERI_FORMS_EMAIL_FIXED_RECIPIENTS=true`; off unless set): `field:<handle>` in `to`, `cc`, or `bcc` is then refused when a connection is saved, reported by `skriveri:doctor`, and a connection already saved with one fails its delivery without sending. `reply_to` and `from` may still name a field.

A template writes a field's value as `{{handle}}`. A value is escaped before it is put in the Markdown, a value in the subject is cut to 200 characters, and raw HTML in a body is never rendered. A token naming a field the form doesn't have is a problem `skriveri:doctor` reports. The view data is `.Form`, `.Submission`, `.Fields`, `.Sections`, `.Body`, `.Connection`, and `.Config`.

### The webhook connector

| Setting | What it does |
| --- | --- |
| `url` | Where to post. Required. |
| `verify_tls` | Check the server's certificate. `true` unless set. |

It posts JSON with `Content-Type: application/json` and `User-Agent: Skriveri`:

```json
{
  "form": "contact",
  "submission": {
    "name": "Ada",
    "email": "ada@example.com",
    "message": "Hello",
    "id": "01M9J9VSMHD62VQA446E906C2E",
    "date": "2027-01-02T15:04:05Z"
  }
}
```

Outside the `local` environment the host must resolve to public addresses, which is checked when the connection is made, so a DNS answer that changes can't reach inside: loopback, private, link-local, shared (CGNAT), documentation, reserved, and multicast addresses are refused, including as IPv4 inside IPv6. The connector uses no proxy and follows no redirect, waits 5 seconds to connect and 30 in all, and counts any status but `2xx` as a failure. A refused address and a `3xx` are permanent failures, since a retry meets the same answer: set the url to the address the redirect names.

Requests are not signed unless `SKRIVERI_FORMS_WEBHOOK_SECRET` is set. With it, every webhook request carries `X-Skriveri-Timestamp` (the time it was sent, in Unix seconds) and `X-Skriveri-Signature`: `sha256=` and the hex HMAC-SHA256, keyed by the secret, of the timestamp, a dot, and the raw body. The receiver computes the same over what it got, compares the two in constant time, and refuses a timestamp more than a few minutes old so a captured request can't be replayed. The secret is one for all webhooks and lives in the environment, never in a form file. Retries are signed afresh, so a retry has a new timestamp.

## Uploads

An `upload` field takes files, and only in a multipart post. A visitor can't post an upload field's value as text.

Each file is checked before anything is written: its size against `SKRIVERI_FORMS_UPLOAD_MAX_SIZE` (10 MiB) and the field's `max_size`, its extension against the application's allowed asset extensions (`Config.AssetExtensions`) and the field's `extensions`, its content against its extension (an HTML file named `photo.png` is refused), and the field's `max_files`. A visitor's file is never active content: `svg`, `html`, `xml`, `js`, `css`, `php`, and the like are refused whatever `Config.AssetExtensions` allows, and a form whose upload field lists one is not saved.

Files are kept on a private disk, `SKRIVERI_FORMS_UPLOADS_DISK` (the `local` disk unless set; a disk with public URLs is refused and `skriveri:doctor` says so), under `SKRIVERI_FORMS_UPLOADS_PATH` (`skriveri/form-uploads`: relative, no `..`) as `<form>/<submission id>/<n>-<safe name>`. They stay there for 24 hours, and the prune job then removes those no connection used, except the files of a stored submission that is not finalized (one whose dispatch failed, or that was kept without dispatching): those stay until it is redelivered, however late, or deleted. Deleting a submission deletes its files, deleting a form deletes all of its files, and the prune removes what a form that no longer exists left behind.

An email connection with `attachments` attaches them. A field with `store: true` also copies each file into the assets, under the field's `folder` or `forms/<form handle>`, never overwriting a file, so editors can use them; the submission's value then has the asset `path`. The value is `{name, size, type}`, and `path` when stored. Kept files are public under the assets URL, and their names come from the visitor's file names, so a URL such as `/assets/forms/apply/cv.pdf` can be guessed. Set `random_names: true` (off by default, so existing paths do not change) to prefix each kept file's name with 16 random hex characters (`forms/apply/9f2c41d07ab3e58c-cv.pdf`). Active content types are refused either way.

## Spam

- **The honeypot** is an input the partial hides from people. A visitor who fills it is a bot: the submission is dropped (`honeypot_behavior: ignore`) or kept as spam (`spam`). The visitor is told it worked, either way.
- **The rate limit** is `SKRIVERI_FORMS_RATE_LIMIT` submissions a minute for each client, to all forms together (10 unless set; 0 turns it off). The count is kept in the application's cache. A guest is counted by the IP address Laravel Go reports, so behind a reverse proxy list its addresses in `m.Proxies` in `bootstrap/app.go`; otherwise all guests share one count.
- **The body limit** is 2 MiB at most for a form without uploads, less for a form whose text fields have a smaller `max_length`; a form with upload fields allows what its fields allow.
- **CSRF protection** is the web group's: the partial sends the token.
- **Your own checks**, such as a CAPTCHA or a spam service, are a `SubmissionChecker` extension (see [Extensions](extensions.md#forms)), which may reject, drop, or mark a submission as spam.

A submission marked as spam has the status `spam`. It is kept for `SKRIVERI_FORMS_SPAM_DAYS` (30; 0 keeps it) and sent to no connection until someone marks it as not spam, which sends it then, once. A person marks one in the panel, with `skriveri:submission:spam`, or the `mark_submission` tool.

No IP address or user agent is stored with a submission.

## Submissions

A submission is runtime data from strangers, not content, so it is kept like revisions: outside the content directory, never watched, never in Git.

- **Flat files:** `storage/skriveri/submissions` (`SKRIVERI_SUBMISSIONS_PATH`), one YAML file per submission at `<form>/<id>.yaml` (`<form>/<site>/<id>.yaml` for another site), with `id`, `form`, `status`, `fake` (only when true), `created_at`, `finalized_at` (once sent), `dispatched` (the IDs of the connections sent before it was finalized, when there are some), and `data`, in that order, the data sorted by handle. Back this directory up, and keep it out of Git (the starter's `storage/` already is).
- **Database:** the `skriveri_submissions` table, from the migration `2026_12_11_000000_create_skriveri_submissions_table`. Run `migrate`: the migration `2026_12_17_000000_add_dispatched_to_skriveri_submissions_table` adds the `dispatched` column. `Config.Submissions` replaces the store with your own `storage.SubmissionRepository`.

`skriveri:export` and `skriveri:import` don't carry submissions. Use [Export](#export) for a file of them.

A submission's values are untrusted input, whoever reads them. In the panel they are escaped, and agents receive them marked `untrusted` (see [Agents](agents.md#forms)).

`skriveriSubmissions` shows submissions on the site (see [Rendering](rendering.md#showing-submissions)).

## Retention and pruning

A daily job, `skriveri.prune-submissions`, runs at 03:17 where the application's scheduler runs. It deletes spam older than `SKRIVERI_FORMS_SPAM_DAYS`, submissions of any status older than the form's `retention_days`, and form uploads past their 24 hours. `skriveri:submissions:prune` does the same on demand, for one form or all, and prints what it removed.

The prune does not reach the application's queue. A delivery that failed for good stays in the queue's `failed_jobs` table with the submission's values in its payload, whatever the form's `retention_days`. Schedule `queue:flush --hours=<hours>` to delete failed jobs as old as your shortest retention, or set `cfg.Queue.Failed.Discard` to keep none (see the framework's queue docs).

## Export

`skriveri:submissions:export` and the panel's Export write a form's submissions as CSV (the default) or JSON, newest first. Columns are `id`, `date`, and then the form's input fields, in form order; you can choose some with `--columns`. They are read a page at a time, so a large export doesn't fill memory. They page by submission ID (the order they are listed in), not by offset, so a submission received or deleted during the export doesn't repeat or hide another; one that arrives during it is left out, as its ID is newer than the page being read. Values stored under a handle the form no longer has (a removed or renamed field) have no column unless you ask: `--include-removed` (`ExportOptions.IncludeRemoved`) adds one per such handle after the fields, at the cost of reading the submissions twice; it adds nothing with `--columns`. In the panel, the same is `?include_removed=1` on the Export URL.

- **CSV:** the first row is the field handles, or their labels with `SKRIVERI_FORMS_CSV_HEADERS=display`. `SKRIVERI_FORMS_CSV_DELIMITER` is `,` unless set (one character, or `tab`). A cell that starts with `=`, `+`, `-`, `@`, a tab, or a carriage return, the header row too, gets a leading `'` so a spreadsheet won't run it as a formula.
- **JSON:** an array of objects holding the stored values.

Add formats with `Config.FormExporters` (see [Extensions](extensions.md#forms)).

## Fake submissions

In the `local` environment, `skriveri:submissions:fake` makes plausible submissions from the form's own field types, to try the panel, an export, or a connection. They are marked `fake`, are not counted against a limit, and can be deleted together with `--delete`. In any other environment the command and `GenerateSubmission` fail with the code `fake_submissions_local_only`. By default a fake submission is only stored; with `--workflows` it is also finalised, which sends it through the form's connections (an email connection then sends real email).

## Settings

| Variable | Default | What it does |
| --- | --- | --- |
| `SKRIVERI_FORMS_ENABLED` | `true` | Registers the submit route. Forms still exist and can be submitted from Go when it is off. |
| `SKRIVERI_FORMS_PATH` | `/skriveri/forms` | The path the submit route is below. A form posts to `<path>/<handle>`. |
| `SKRIVERI_FORMS_RATE_LIMIT` | `10` | Submissions a client may post a minute, to all forms; `0` turns the limit off. |
| `SKRIVERI_SUBMISSIONS_PATH` | `storage/skriveri/submissions` | Where the flat-file driver keeps submissions. |
| `SKRIVERI_FORMS_SPAM_DAYS` | `30` | How long spam is kept; `0` keeps it. |
| `SKRIVERI_FORMS_UPLOADS_DISK` | `local` | The private disk uploads wait on. |
| `SKRIVERI_FORMS_UPLOADS_PATH` | `skriveri/form-uploads` | The directory on that disk. |
| `SKRIVERI_FORMS_UPLOAD_MAX_SIZE` | 10 MiB | The most bytes one uploaded file may have. |
| `SKRIVERI_FORMS_CSV_DELIMITER` | `,` | The CSV export's separator: one character, or `tab`. |
| `SKRIVERI_FORMS_CSV_HEADERS` | `handle` | The CSV export's first row: `handle` or `display`. |
| `SKRIVERI_FORMS_WEBHOOK_SECRET` | empty | Signs every webhook request (see [the webhook connector](#the-webhook-connector)); empty sends them unsigned. |
| `SKRIVERI_FORMS_EMAIL_VIEWS`, `SKRIVERI_FORMS_EMAIL_MAILERS`, `SKRIVERI_FORMS_EMAIL_SENDERS` | empty | Comma-separated lists that limit the email connector's views, mailers, and `from` addresses (see [the email connector](#the-email-connector)); empty allows any. |
| `SKRIVERI_FORMS_EMAIL_FIXED_RECIPIENTS` | `false` | `true` refuses `field:<handle>` in an email connection's `to`, `cc`, and `bcc` (see [the email connector](#the-email-connector)). |

Each has a field in `skriveri.Config` (`FormsEnabled`, `FormsPath`, `FormsRateLimit`, `SubmissionsPath`, `FormsSpamDays`, `FormsUploadsDisk`, `FormsUploadsPath`, `FormsUploadMaxSize`, `FormsCSVDelimiter`, `FormsCSVHeaders`, `FormsWebhookSecret`, `FormEmailViews`, `FormEmailMailers`, `FormEmailSenders`, `FormEmailFixedRecipients`), and so do the things only code can give: `Submissions` (a `storage.SubmissionRepository`), `FormFieldTypes`, `FormConnectors`, and `FormExporters`. `Register` checks each setting and names the variable that is wrong. The three email lists are trimmed and left without blank or repeated items.

## Console commands

Every command that prints data takes `--json`.

| Command | What it does |
| --- | --- |
| `skriveri:forms` | Lists the forms. With `--json`: `[{handle, title, stores, fields, connections, submissions, spam, fake, latest, counts: {submitted, spam, fake, latest_at}}]`. |
| `skriveri:form [form]` | Shows a form: its definition and the JSON Schema of a submission. With `--json`: `{form, definition, definition_complete, schema}`; the definition leaves out `connections` and `config`, and `definition_complete` is false, for an actor who may not configure the form. |
| `skriveri:form:fieldtypes` | Lists the field types with what they take: `{name, input, description, config_keys}`. |
| `skriveri:make:form [handle]` | Writes a form file. `--fields HANDLE:TYPE,...` (name, email, and message unless set), `--title`, `--to ADDRESS` (adds an email connection with `reply_to: field:email`). It never overwrites a file. With `--json`: `{form, definition, path, paste, submissions, connection}`. |
| `skriveri:form:delete [form]` | Deletes a form. It refuses while the form has submissions unless `--with-submissions` is given. |
| `skriveri:submissions [form]` | Lists submissions, newest first. `--status submitted\|spam`, `--limit` (25, at most 100), `--offset`. With `--json`: `{submissions, pagination}`. |
| `skriveri:submission [form] [id]` | Shows one submission. With `--json`: `{id, form, site, status, fake, received_at, finalized_at, data, fields, untrusted}`, where `fields` lists the fields that apply as `{handle, label, type, value, display}` and `untrusted` is `true`. |
| `skriveri:submission:delete [form] [id]` | Deletes a submission and its uploaded files. |
| `skriveri:submission:spam [form] [id]` | Marks a submission as spam; `--not` marks it as not spam. |
| `skriveri:submission:redeliver [form] [id]` | Dispatches a stored submission whose delivery failed again; refuses a finalized or spam one, or one another call is delivering. |
| `skriveri:submissions:export [form]` | Writes an export to standard output, or `--output FILE` (it refuses to overwrite one without `--force`). `--format csv\|json\|<yours>`, `--columns`, `--status`, `--include-removed`. With `--output` and `--json`: `{form, format, output, count}`. |
| `skriveri:submissions:prune [form]` | Prunes now. With `--json`: `{retention, spam, uploads}`. |
| `skriveri:submissions:fake [form]` | Makes fake submissions (local only). `--count` (1, at most 100), `--workflows`, `--delete`. |
| `skriveri:form:submit [form] [values]...` | Submits as a visitor would, with `key=value` pairs (repeat a key for a list). `--dry-run` validates only. With `--json`: `{dry_run, valid, stored, submission}`. |

## Using forms from Go

Everything above is the same service layer, on `*skriveri.CMS`:

| Method | Does |
| --- | --- |
| `Forms`, `Form`, `FormSchema`, `FormDefinitionSchema` | Read forms; the JSON Schema of a submission's data, and of a form file. |
| `SaveForm(ctx, form, create)`, `ValidateForm`, `DeleteForm(ctx, handle, withSubmissions)` | Write forms. Deleting one with submissions fails with `*FormHasSubmissionsError` (code `form_has_submissions`) unless told to. |
| `SubmitForm(ctx, handle, FormInput)` | Takes a submission as the route does: restrictions, honeypot, `SubmissionChecker`s, validation, storing, uploads, and the connections. |
| `ValidateSubmission(ctx, handle, FormInput)` | Validates only. |
| `FormRestriction(ctx, handle, authenticated)` | Says whether a form is taking submissions. |
| `Submissions(ctx, form, SubmissionFilter)` | Lists `(submissions, total, err)`. The filter has `Status`, `Fake`, `AllSites`, `Limit` (25, at most 100), and `Offset`. |
| `Submission`, `DeleteSubmission`, `MarkSubmission(ctx, form, id, spam)` | Read, delete, and mark one. |
| `PruneSubmissions(ctx, form)` | Prunes; returns a `PruneResult`. |
| `GenerateSubmission(ctx, form, workflows)`, `DeleteFakeSubmissions` | Fake submissions; `*FakeSubmissionsError` outside `local`. |
| `ExportSubmissions(ctx, form, ExportOptions, w)`, `FormExporters`, `ExportColumns` | Export. |
| `FormFieldTypes`, `FormConnectors`, `FormConnector`, `FormConnectionSettings` | What a form may use. |
| `FormProps(ctx, handle)` | The form as props for an Inertia page. |
| `SubmissionStore` | The store, for what has no method. |

`FormInput` has `Data` (by field handle), `Files`, `Honeypot`, `Extra` (other keys, such as a CAPTCHA's response, never stored), `Problems`, and `Authenticated`. `SubmitForm` returns a `*content.ValidationError` naming the form and every invalid field; `*FormRestrictedError` for a closed, full, or sign-in-only form; `*content.SpamError`, which the route answers as a success; and `*FormDeliveryError` (code `form_delivery_failed`).

Calls ask the abilities `forms` (`create`, and `configure` on a form) and `submissions` (`view`, `edit`, `delete`, and, for the public route with no actor, `submit`), so an extension can limit who changes forms and reads submissions.

## Limits

- **Submissions have no search** beyond their status and paging.
- **A form is one page.** There are no multi-page forms and no partial submissions.
- **Delivery is retried.** A job that fails, such as by a timeout after the destination accepted the submission, is tried again, so a destination may see one twice. A webhook's payload carries the submission's `id` to de-duplicate on.
- **Rate limiting is per client and shared by all forms,** not one budget for each form.
- **A `field:` recipient sends mail where a visitor says.** A connection whose `to` or `cc` is `field:<handle>` sends the form's email, with the visitor's text in it, to whatever address the visitor types, from your domain. The rate limit is per client, so it doesn't stop many clients. Use `field:` for `reply_to` freely; for `to`, keep the template short and add a `SubmissionChecker` (a CAPTCHA) to a form that is abused. Set `FormEmailFixedRecipients` to allow only fixed recipients.
- **Who may configure a form may read what it receives.** The `configure` ability lets a user add a connection that sends every later submission to an address or URL of their choosing, so give it only to people who may see submissions.
- **A form's submission limit is counted every few seconds,** not on every page view, so a page may show a form as open for up to five seconds after the last place was taken. A submission is still counted when it is posted near the limit; submissions posted at the same moment can pass it.
- **The `local` environment relaxes forms:** fake submissions are allowed and a webhook may reach private addresses. Don't run a public site with `APP_ENV=local`.
