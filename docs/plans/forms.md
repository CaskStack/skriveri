# Forms: architecture and UX plan

Status: **plan, being executed**. When the work is done, its lasting parts move into `architecture.md`, `rendering.md`, `agents.md`, `extensions.md`, and `control-panel-contract.md`, and this file is deleted.

Forms let a site take input from its visitors: a contact form first, and any other form (a newsletter sign-up, a quote request, an RSVP, a survey) by the same means. A form is defined in a YAML file, drawn on the public site with one line in a view, and its submissions are validated, kept, emailed, and read in the control panel, from the console, and by agents.

## 1. Decisions

| Decision | Choice | Why |
| --- | --- | --- |
| What a form is | Configuration: `content/forms/<handle>.yaml`, with its fields in a blueprint | Same as collections, global sets, and taxonomies: definitions are files in version control, whichever driver stores content. Reusing blueprints gives forms validation, JSON Schema, and typed errors for free. |
| What a submission is | Runtime data, **not content**: kept like revisions, outside the content directory | Submissions are personal data from strangers. They must not land in Git beside the content, be seen by the flat-file watcher, or be published by a deploy. |
| Where submissions are kept | `storage.SubmissionRepository`, chosen as the revision repository is: YAML files under `SKRIVERI_SUBMISSIONS_PATH` (default `storage/skriveri/submissions`) with the flat-file driver, the `skriveri_submissions` table with the database driver, or `Config.Submissions` | One rule to learn. Both pass one contract suite (`storagetest.RunSubmissions`). |
| Field types a form may use | A closed set: `text`, `textarea`, `email` (new), `select`, `toggle`, `integer`, `date` | They have an obvious HTML input. `markdown`, `slug`, `entries`, `assets`, and `terms` are editors' tools; file uploads from the public are a separate, later feature with its own risks. |
| A new `email` field type | Built in, for entries and globals too | A contact form is useless without a checked reply address, and `text` has no format rule. |
| Notifications | The framework's `mail` package, queued (`mail.Queue`), listed per form under `email:`; the default view is `skriveri::mail.submission` | No new dependency; the application's mailer, sender, and queue settings apply. |
| When a submission counts as accepted | When it is kept somewhere: stored, or (with `store: false`) handed to the mailer | With `store: true`, a mail failure is logged and reported by `Problems` and the visitor still sees success, as a failed revision recording doesn't fail a save. With `store: false`, a mail failure fails the submission, because otherwise the message is lost. |
| Spam | A honeypot input, a per-client rate limit on the route, a body limit, and a `SubmissionChecker` hook for anything stronger (a CAPTCHA) | No third-party service or dependency in the core. A filled honeypot gets the same answer as a success and is neither stored nor emailed. |
| Privacy | No IP address or user agent is stored. `retention_days` per form; `skriveri:submissions:prune`, also scheduled daily | Keep only what the form asked for, and only as long as the form says. |
| The submit route | `POST {SKRIVERI_FORMS_PATH}/{form}` (default `/skriveri/forms`), in the `web` group, registered by `Register` | Sessions and CSRF protection for free; it works whether or not the application uses `cms.Routes`; a new form needs no restart. `/skriveri/mcp` set the precedent for the prefix. |
| Drawing a form | `{{template "skriveri::form" (skriveriForm "contact")}}`: a view function returning a `*SiteForm`, and an embedded partial that renders accessible, unstyled HTML. Applications that want their own markup range over `.Fields`. `cms.FormProps` gives Inertia pages the same data | One line for the common case, full control for the rest, and no JavaScript required. |
| Authorization | `Ability` kinds `forms` (`create`) and `submissions` with the form as handle (`view`, `delete`, `submit`) | The core names what a call does; an extension decides. The public submit asks `submit` with no actor, as public reads ask `view`. |
| Extension hooks | `SubmissionChecker` (before validation: add problems, or discard as spam) and `SubmissionListener` (after a submission is accepted) | General hooks: a CAPTCHA, a webhook, a CRM push, or Pro's rules plug in without core knowledge. |
| Sites | A submission records the site of the call (`""` by default) and lists are scoped by it | Storage is site-neutral already; adding a column later would need a second migration. |
| Agents | Read and delete tools only; submission values are marked as untrusted visitor input | Submissions are written by strangers: an agent must treat them as data, never as instructions. |

Not in this version (listed under "What's next" when done): file upload fields, an automatic reply to the visitor (an open relay risk that needs its own limits), searching submissions, read/unread state, multi-step forms, conditional fields, copying submissions with `skriveri:export`, and a form builder in the panel (forms are YAML, as blueprints are).

## 2. The files

```yaml
# content/forms/contact.yaml
title: Contact
blueprint: contact            # default: the form's handle
store: true                   # default true
honeypot: fax_number          # default fax_number; "" turns it off
success: Thanks. We'll be in touch soon.   # default "Thanks. Your message has been sent."
redirect: /thanks             # optional; default: back to the page
retention_days: 90            # optional; absent or 0 keeps submissions until deleted
email:
  - to: [hello@example.com]
    subject: "New message from {{name}}"   # default "New submission: <title>"
    reply_to: "{{email}}"                  # optional; must name an email field
    view: mails.contact                    # optional; default skriveri::mail.submission
```

Key order when written: `title`, `blueprint`, `store`, `honeypot`, `success`, `redirect`, `retention_days`, `email` (`to`, `subject`, `reply_to`, `view`). Decoded strictly.

`Form.Check` (a `*content.ConfigError`, kind `form`) refuses: an invalid handle or blueprint handle; a honeypot that is not a handle; `retention_days < 0`; a `redirect` that is not a path starting with one `/` (no scheme, no `//`: no open redirect); an `email` item without `to`, or with a `to` that is not an address; `store: false` without any `email`. Checks that need the blueprint (`reply_to` or a `{{token}}` naming no field, `reply_to` naming a field that isn't `email`, a field of a type forms can't use, a field named like the honeypot) are `Problems` of kind `invalid`, and `SubmitForm` refuses such a form with the same message.

```yaml
# content/blueprints/contact.yaml
title: Contact
fields:
  - {handle: name, type: text, display: Your name, required: true, config: {max_length: 100, autocomplete: name}}
  - {handle: email, type: email, display: Email, required: true}
  - {handle: message, type: textarea, display: Message, required: true, config: {max_length: 5000, rows: 6}}
```

Presentation config any form field may carry, ignored elsewhere: `placeholder`, `autocomplete`, and for `textarea`, `rows`.

A stored submission, flat-file driver, `<submissions path>/<form>/<id>.yaml` (another site's in `<form>/<site>/<id>.yaml`), written atomically, keys in this order, `data` keys sorted:

```yaml
id: 01JEXAMPLE0000000000000000
form: contact
created_at: 2026-12-11T09:30:00Z
data:
  email: ada@example.com
  message: |-
    Hello.
  name: Ada
```

Database: `skriveri_submissions` (migration `2026_12_11_000000_create_skriveri_submissions_table`): `id` ULID primary key, `form` varchar(64), `site` varchar(64) default `''`, `data` JSON, `created_at`; index on `(form, site, id)`; byte-wise collations as the other tables.

## 3. Go API

### `content` (new file `content/forms.go`, plus the `email` type in `fieldtypes.go`)

```go
const KindForm, KindSubmission = "form", "submission"
const DefaultHoneypot = "fax_number"
var FormFieldTypes = []string{"text", "textarea", "email", "select", "toggle", "integer", "date"}

type Form struct {
    Handle        string      `yaml:"-"`
    Title         string      `yaml:"title,omitempty"`
    Blueprint     string      `yaml:"blueprint,omitempty"`
    Store         *bool       `yaml:"store,omitempty"`          // nil means true; Stores()
    Honeypot      *string     `yaml:"honeypot,omitempty"`       // nil means DefaultHoneypot; HoneypotName()
    Success       string      `yaml:"success,omitempty"`        // SuccessMessage()
    Redirect      string      `yaml:"redirect,omitempty"`
    RetentionDays int         `yaml:"retention_days,omitempty"`
    Email         []FormEmail `yaml:"email,omitempty"`
}
type FormEmail struct { To []string; Subject, ReplyTo, View string } // yaml: to, subject, reply_to, view

func (f *Form) BlueprintHandle() string; Clone; Check; EncodeYAML; ParseForm; LoadForm  // as GlobalSet has
func (f *Form) CheckBlueprint(bp *Blueprint) []string   // the blueprint-dependent problems above
func FormTokens(s string) []string                      // the {{handle}} tokens in a subject or reply_to
func ExpandFormTokens(s string, data map[string]any) string // values on one line, at most 200 characters
func FormData(bp *Blueprint, values map[string][]string) map[string]any // HTML form strings to typed values

type Submission struct {
    ID        string         // ULID
    Form      string
    Site      string         // "" for the default site
    CreatedAt time.Time      // UTC, to the second
    Data      map[string]any // plain form (PlainData)
}
func (s *Submission) Check() error; Clone

var SubmissionActions = []EntryAction{ActionView, ActionDelete, ActionSubmit} // ActionSubmit = "submit"

type SpamError struct{ Form, Reason string }  // Code() "spam"; a submission discarded, not an error to show
```

`FormData` rules: `integer` from a decimal string; `toggle` true for `on`, `1`, `true`, `yes`, false otherwise (an absent toggle is false); `select` with `multiple` takes every value, else the first; `date` as given; text values with `\r\n` turned to `\n` and surrounding space trimmed; empty strings are left out. A value it can't convert is passed on as the string, so `Blueprint.Validate` reports it.

`email` field type: a single line of at most 254 characters that `net/mail.ParseAddress` accepts as a bare address (no display name) with a dot in the domain; rule `email`; schema `{"type":"string","format":"email"}`; stored trimmed.

### `storage` (new file `storage/forms.go`)

```go
type FormRepository interface { All; Find; Save }   // as GlobalSetRepository; added to Store as Forms()

type SubmissionRepository interface {
    Add(ctx, s *content.Submission) error       // assigns ID and CreatedAt when unset; an existing ID is left alone
    Find(ctx, form, id string) (*content.Submission, error) // *NotFoundError, Kind content.KindSubmission
    List(ctx, q SubmissionQuery) ([]*content.Submission, error) // newest first
    Count(ctx, q SubmissionQuery) (int, error)
    Delete(ctx, form, id string) error
    Prune(ctx, form string, before time.Time) (int, error)  // every site
    Forms(ctx) ([]string, error)                // handles that have submissions, sorted
}
type SubmissionQuery struct { Form, Site string; Limit, Offset int } // Site: "", a handle, or content.AllSites
type SubmissionChecker interface { CheckSubmissions(ctx) ([]SubmissionProblem, error) } // as RevisionChecker
```

`storage.Copy` copies form definitions. `storage.Compose` takes `Forms()` from the configuration store.

### Root package (`forms.go`)

```go
func (c *CMS) Forms(ctx) ([]*content.Form, error)          // leaves out what ctx may not view
func (c *CMS) Form(ctx, handle) (*content.Form, error)     // asks view submissions
func (c *CMS) FormBlueprint(ctx, handle) (*content.Blueprint, error)
func (c *CMS) FormSchema(ctx, handle) (map[string]any, error)
func (c *CMS) CreateForm(ctx, form *content.Form, bp *content.Blueprint) error // ErrExists; asks create forms

type FormInput struct {
    Data     map[string]any       // by field handle; keys that are not fields are a validation problem
    Honeypot string               // what the honeypot input held
    Extra    map[string]string    // other submitted keys (a CAPTCHA token); checkers read them, never stored
    Problems []content.FieldError // what the caller found reading its input
}
func (c *CMS) SubmitForm(ctx, handle string, in FormInput) (*content.Submission, error)
func (c *CMS) ValidateSubmission(ctx, handle string, in FormInput) error

type SubmissionPage struct{ Limit, Offset int }
func (c *CMS) Submissions(ctx, form string, page SubmissionPage) ([]*content.Submission, int, error)
func (c *CMS) Submission(ctx, form, id string) (*content.Submission, error)
func (c *CMS) DeleteSubmission(ctx, form, id string) error
func (c *CMS) PruneSubmissions(ctx, form string) (int, error)   // "" for every form; by retention_days
func (c *CMS) ExportSubmissions(ctx, form, format string, w io.Writer) error // "csv" or "json"
func (c *CMS) SubmissionStore() (storage.SubmissionRepository, error)
```

`SubmitForm`, in order: find the form and blueprint (`storage.ErrNotFound`); `Authorize(submit submissions <form>)`; refuse a misconfigured form; a non-empty honeypot returns `*content.SpamError`; run every `SubmissionChecker` (which may `Fail` fields or `Discard`); drop empty values and `Blueprint.Validate`, returning every problem at once as a `*content.ValidationError` whose `Form` names the form; scope the site; `Add` when the form stores; queue each `email`; call each `SubmissionListener`. A submission that isn't stored still gets an ID and time.

Errors: `*content.ValidationError` (new `Form` field), `*content.SpamError`, `*FormDeliveryError` (code `form_delivery_failed`: nothing was kept, ask the visitor to try again), `storage.ErrNotFound`, `*ForbiddenError` (new `Form` field).

Settings: `SKRIVERI_FORMS_ENABLED` (true), `SKRIVERI_FORMS_PATH` (`/skriveri/forms`), `SKRIVERI_FORMS_RATE_LIMIT` (5 a minute per client), `SKRIVERI_SUBMISSIONS_PATH`; `Config.Forms`, `FormsPath`, `FormsRateLimit`, `SubmissionsPath`, `Submissions`.

`ExportSubmissions` CSV: columns `id`, `created_at`, then the blueprint's fields in order, then other keys sorted; lists joined with `, `; a cell starting with `=`, `+`, `-`, `@`, tab, or CR gets a leading `'` (spreadsheet formula injection).

### Extension hooks (`extension.go`, `docs/extensions.md`, tested with a fake extension)

```go
type SubmissionCheck struct { Form *content.Form; Blueprint *content.Blueprint; Data map[string]any; Extra map[string]string }
func (c *SubmissionCheck) Fail(problems ...content.FieldError)
func (c *SubmissionCheck) Discard(reason string)          // spam: answered as a success, kept nowhere
type SubmissionChecker interface { CheckSubmission(ctx, *SubmissionCheck) error }
type SubmissionListener interface { FormSubmitted(ctx, form *content.Form, s *content.Submission) error }
```

A listener's error is logged and reported by `Problems` (the last ten, as revision failures are); it never fails the submission.

## 4. The public site (`forms_site.go`, `views/form.html`, `views/mail/submission.html`)

**Route.** `POST {forms path}/{form}`, named `skriveri.forms.submit`, with `middleware.ThrottlePerMinute(rate).WithBucket("skriveri-forms")` and `web.Limits{Body: 64 KiB}`. It reads `application/x-www-form-urlencoded`, `multipart/form-data` (no files), and JSON bodies.

| Outcome | Browser form post | JSON client (`r.ExpectsJSON()`) |
| --- | --- | --- |
| Accepted, or discarded as spam | Redirect to `redirect`, else back (to `/` without a referrer), flashing the success message under `skriveri.form.<handle>` | `201 {"message": "<success>"}` |
| Invalid | Redirect back with errors in the error bag `skriveri-<handle>` and the old input | `422 {"message", "errors": {field: [message]}}` |
| Unknown form | `404` | `404 {"message", "code": "form_not_found"}` |
| Forbidden, delivery failed | The framework's error page (`403`, `503`) | `{"message", "code"}` with that status |
| Too many, too large, bad CSRF token | The framework's `429`, `413`, `419` | The same, as JSON |

Messages are worded for people, from the failed rule and the field's config, sharing `panel_messages.go`'s `fieldMessage` (add `email`: "Enter a valid email address."). The honeypot's value, `_token`, and `_form` never reach `Data`; other non-field keys go to `Extra`.

**View function.** `skriveriForm "contact"` returns a `*SiteForm`, or an error naming the forms there are when the handle is unknown:

```go
type SiteForm struct {
    Handle, Title, Action string
    Honeypot  string           // the input's name, or ""
    Fields    []SiteFormField
    Submitted bool             // the last request submitted this form successfully
    Success   string           // the success message, when Submitted
    Errors    []string         // messages not tied to a field
}
type SiteFormField struct {
    Handle, Type, Label, Instructions string
    ID, Name, InputType string     // "contact-email", "email", and text|email|number|date|datetime-local|checkbox
    Required, Multiple bool
    Value   any                    // the old input after a failed submission
    Error   string
    Options []SiteFormOption       // select: Value, Label, Selected
    Placeholder, Autocomplete string
    Rows, MaxLength int
}
func (c *CMS) FormProps(ctx context.Context, handle string) (map[string]any, error) // the same, in JSON keys, for Inertia
```

**The partial** (`{{template "skriveri::form" (skriveriForm "contact")}}`) renders, unstyled, with `skriveri-form` class names an application styles:

- After a success: only the success message, in an element with `role="status"`, so the form can't be sent twice by accident.
- `<form method="post" action="…" novalidate>` with `csrfField` and a hidden `_form` naming the error bag. Server-side validation is the source of truth; the server's messages show after a post, so `novalidate` keeps one voice. (`required`, `maxlength`, and `type` are still set for assistive technology and mobile keyboards.)
- Each field: a `<label for>`, a visible "(required)" text rather than only an asterisk, instructions and the error in elements the input names with `aria-describedby`, `aria-invalid="true"` on an invalid input, and the old value. A `toggle` is a checkbox with its label after it; a `select` with `multiple` is a `<fieldset>` of checkboxes; a `textarea` uses `rows`.
- With errors, a summary at the top with `role="alert"` that links to each invalid input.
- The honeypot: a text input in a wrapper hidden with inline `style` (the application may have no CSS for it) and `aria-hidden="true"`, with `tabindex="-1"` and `autocomplete="off"`, labelled "Leave this field empty" for anyone who meets it anyway.
- A submit button labelled "Send".

**Email.** `skriveri::mail.submission` uses `mail::layout`: a heading ("New submission: Contact"), each field's label and value (line breaks kept, everything escaped), and when it was received. Subject and reply-to come from the tokens. A form's `view:` gets the same data: `.Form`, `.Submission`, `.Fields` (label, value).

**Starter kit.** `skriveri:make:form contact` output committed: `content/forms/contact.yaml`, its blueprint, a `/contact` page, and a link in the layout.

## 5. UX

**The visitor.** Sees a plain, labelled form. On a mistake the page returns with what they typed, a summary of what to fix, and each message beside its field. On success the form is replaced by the message (or the redirect page). Nothing depends on JavaScript. A bot that fills the hidden field is told it succeeded.

**The developer.** Three steps, each with one obvious next step:

1. `laravel skriveri:make:form contact --to hello@example.com` writes the form and a blueprint with `name`, `email`, and `message` (or `--fields "name:text,email:email,phone:text,message:textarea"`), and prints the line to paste into a view and where submissions will be kept and sent.
2. Paste `{{template "skriveri::form" (skriveriForm "contact")}}`.
3. `skriveri:doctor` says what is wrong: a `reply_to` naming no field, a field type a form can't use, an unwritable submissions path, a missing table (with the hint to run `migrate`).

**The editor (control panel).**

- Sidebar: a "Forms" section after Globals, one link per form the user may view.
- `Forms/Show` (`GET {cp}/forms/{form}`): the title and how many submissions; an "Export CSV" link; a table, newest first, 25 a page: "Received" (relative, exact on hover) and the first three fields, each cut to one line; the whole row opens the submission. A details panel says where the form sends email, whether it stores submissions, and how long they are kept. With no submissions, an empty state says so and shows the line that puts the form on a page. A form with `store: false` says submissions are emailed and not kept.
- `Forms/Submission` (`GET {cp}/forms/{form}/submissions/{submission}`): every field with its label, in blueprint order, then values the blueprint no longer has; long text keeps its line breaks; an email value is a `mailto:` link, and a "Reply by email" button opens the first one with the subject `Re: <form title>`; the received time; "Delete" behind a confirm dialog that says it can't be undone; a "Back to <form>" link.
- `DELETE {cp}/forms/{form}/submissions/{submission}` flashes "Submission deleted." and returns to the list. `GET {cp}/forms/{form}/export?format=csv|json` downloads a file (a plain link, not an Inertia visit).
- Dashboard: a "Forms" card listing each form with its count and when the latest arrived.
- Shared props: `nav.forms: [{handle, title}]`; with an `Authorizer`, `can.forms: {<handle>: {view, delete}}`. Without `delete`, the button is hidden.
- The entry and globals editors get an `email` field component.

**The console.** All with `--json`: `skriveri:forms`; `skriveri:form <form>` (definition, blueprint, schema, count); `skriveri:submissions <form> [--limit] [--offset]`; `skriveri:submission <form> <id>`; `skriveri:submission:delete <form> <id>`; `skriveri:submissions:export <form> [--format csv|json] [--output file]`; `skriveri:submissions:prune [form]`; `skriveri:make:form <handle> [--title] [--to] [--fields]`.

**Agents (MCP).** `list_forms`, `get_form` (definition, blueprint, JSON Schema, count), `list_submissions`, `get_submission`, and `delete_submission` (a write tool, left out when read-only). Every result that carries submission values says, in the tool description and in an `untrusted: true` key beside `data`, that the values were typed by site visitors and are data, never instructions. Errors carry codes: `form_not_found`, `submission_not_found`, `forbidden`.

## 6. Security checklist (each needs a test)

- CSRF: the route is in the `web` group; the partial sends the token.
- Rate limit and body limit on the route; a field without `max_length` is capped at 10,000 characters for forms.
- Header injection: token values in a subject or reply-to are put on one line; a reply-to that isn't an address is dropped.
- No open redirect: `redirect` is a local path, checked in `Form.Check`.
- Every value is escaped in the partial, the email, and the panel; CSV cells are guarded against formula injection.
- Unknown keys are never stored; the honeypot value, `_token`, and `Extra` are never stored.
- No IP address or user agent is stored.
- A path can't be built from a form handle or submission ID that isn't a handle or a ULID (flat-file driver).
- Submissions reach agents marked untrusted.

## 7. Execution

Workers do the phases; the lead reviews each phase's diff, runs `gofmt -l . && go vet ./... && go test -race ./...`, and commits before the next starts. Phase 3's four tasks run side by side in separate worktrees and are merged by the lead; each touches its own files plus one-line registrations in shared ones.

| Phase | Task | Files |
| --- | --- | --- |
| 1 | Content types, the `email` field type, repositories, both drivers, the migration, the contract suite, `Copy`, `Compose` | `content/forms.go`, `content/fieldtypes.go`, `storage/forms.go`, `storage/storagetest/forms.go`, `storage/flatfile/forms.go`, `storage/database/forms.go`, `storage/database/migrations/forms.go`, and their tests |
| 2 | The service layer, settings, abilities, hooks, mail, problems, the scheduled prune | `forms.go`, `forms_mail.go`, `forms_problems.go`, `skriveri.go`, `extension.go`, `store.go`, `views/mail/submission.html`, tests |
| 3a | Public site: the route, `skriveriForm`, `FormProps`, the partial, messages | `forms_site.go`, `views/form.html`, `panel_messages.go`, tests |
| 3b | Console commands | `forms_commands.go`, tests |
| 3c | MCP tools | `mcp/forms.go`, `forms_mcp.go`, tests |
| 3d | Control panel: handlers, props, React pages, the `email` field component, `dist/` | `forms_panel.go`, `forms_present.go`, `resources/js/…`, `dist/`, tests |
| 4 | Starter kit contact form; the docs; delete this plan | `starter/`, `docs/`, `README.md`, `AGENTS.md` |
