# Forms: architecture and UX plan

Status: **plan, being executed**. When the work is done, its lasting parts move into `architecture.md`, `rendering.md`, `agents.md`, `extensions.md`, and `control-panel-contract.md`, and this file is deleted.

**Goal: parity with the forms in Statamic 6 ("Forms 2.0"), in the MIT core.** A person with control panel access builds a form in a form builder, puts it on a page with one line, collects, reviews, and exports submissions, and sends them on by email, webhook, or a connector of their own. A developer or an agent does the same from a YAML file, the console, or MCP. A contact form is the first form, not the only one.

Statamic's paid Forms Pro (multi-page forms, charts and insights, a hosted URL per form, connectors to Google Sheets, HubSpot, Mailchimp, Slack and the like, address autocomplete) is out of the core's scope. The core leaves room for it: connectors are an interface, a submission has a status, and extensions have hooks.

## 1. Parity map

| Statamic Forms 2.0 (core) | Skriveri |
| --- | --- |
| Form builder in the control panel; forms also as YAML files | The same. One file per form, `content/forms/<handle>.yaml`, holding its fields; the builder reads and writes that file |
| 26 form fieldtypes, each with a front-end view | A registry of form field types (section 4), each with an embedded, overridable view |
| Sections; field logic (conditional fields) | `sections`, and `if:` on a field, checked on the server and applied in the browser by a small script |
| Submit button label | `submit_label` |
| Store submissions on or off | `store` |
| Submissions listing, status filter, site filter | The panel's submissions page (section 8) |
| Export CSV or JSON, choose columns, CSV delimiter and headers, custom exporters | `ExportSubmissions`, `FormExporter`, `SKRIVERI_FORMS_CSV_DELIMITER`, `SKRIVERI_FORMS_CSV_HEADERS` |
| Fake submissions (local only) | `GenerateSubmission`, `DeleteFakeSubmissions` |
| Display submissions on the site | `skriveriSubmissions "form"` |
| Connections: email (fixed or field recipients, CC, BCC, sender, reply-to, subject and Markdown body with field mentions, custom views, attachments, mailer, conditions), webhooks (public hosts only, no redirects, retried), custom connectors | `FormConnector` (section 6): `email` and `webhook` built in, more from `Config.FormConnectors` or an extension; each connection is a queued job |
| File uploads, stored as assets or kept only for the connections | The `upload` field type (section 7) |
| Restrictions: close date, submission limit per period, require login, messages | `access:` |
| Honeypot; behaviour: ignore or save as spam | `honeypot`, `honeypot_behavior` |
| Spam status, review, mark and unmark, deleted after 30 days | `Submission.Status`, `MarkSubmission`, `SKRIVERI_FORMS_SPAM_DAYS` |
| Rate limit, 10 a minute per IP | `SKRIVERI_FORMS_RATE_LIMIT` (10) |
| Submitting programmatically; silent failure and restricted exceptions | `SubmitForm`, `*content.SpamError`, `*FormRestrictedError` |
| Addons add config fields to a form's settings | The `FormConfigurer` hook; values under `config:` |
| Events (`FormSubmitted` may cancel or mark spam) | The `SubmissionChecker` and `SubmissionListener` hooks |
| REST and GraphQL | MCP tools and `skriveri:*` commands |
| Localising fields: not supported | The same; a submission records its site |
| Partial submissions (Pro's multi-page forms) | Not built; `Status` is a string so an extension can add `partial` |

Deliberate differences: a `group` shows its fields in a `<fieldset>` and stores their values flat (handles are unique across a form), so conditions, columns, and emails need no nesting. Submission values reach agents marked as untrusted. No IP address or user agent is stored. `retention_days` deletes old submissions.

## 2. Decisions

| Decision | Choice | Why |
| --- | --- | --- |
| What a form is | Configuration: one YAML file with its fields inline, no separate blueprint | Statamic 2.0 moved fields into the form file. One file is what a builder saves, what an agent writes, and what a reviewer reads in a diff. `Form.Blueprint()` derives a `*content.Blueprint`, so validation, JSON Schema, and typed errors are reused. |
| Form field types | A registry of their own (`content.FormFieldTypes`), not the content field types | A visitor's input needs its own types (rating, ranking, upload, yes/no), an HTML input, a way to read form posts, a way to word a value, and fake data. Content types stay editors' tools. The `email` content field type is added as well, since entries benefit. |
| What a submission is | Runtime data, not content: kept like revisions, outside the content directory | Personal data from strangers must not land in Git, be watched by the flat-file store, or be published by a deploy. |
| Where submissions are kept | `storage.SubmissionRepository`: YAML files under `SKRIVERI_SUBMISSIONS_PATH` (default `storage/skriveri/submissions`) with the flat-file driver, the `skriveri_submissions` table with the database driver, or `Config.Submissions` | The rule revisions follow. Both pass `storagetest.RunSubmissions`. |
| The panel edits configuration | The builder, settings, and connections write the form's YAML through `storage.FormRepository` | Configuration is still files; `CreateCollection` already writes them. With the database driver the files are still where forms live. |
| Connections | `FormConnector` values; each enabled connection whose conditions match is one queued job, retried | One failing destination doesn't stop the others or the visitor. |
| Connector settings in the panel | Described by fields and drawn by the panel's own field components, plus two field types for them: `form_addresses` and `form_template` | The panel is a built bundle; extensions can't ship React. This keeps a custom connector fully usable with no JavaScript of its own. |
| Dynamic recipients | Allowed (`field:email`), as in Statamic | Parity. The rate limit and the `email` type's checks bound the abuse. |
| Spam | Honeypot, per-client rate limit, body limit, and the `SubmissionChecker` hook (a CAPTCHA, Akismet) | No third-party service in the core. A caught submission gets the same answer as a success. |
| Submit route | `POST {SKRIVERI_FORMS_PATH}/{form}` (default `/skriveri/forms`), in the `web` group, registered by `Register` | Sessions and CSRF protection; independent of `cms.Routes`; a new form needs no restart. |
| Drawing a form | `{{template "skriveri::form" (skriveriForm "contact")}}`; one overridable view per field type; `.Fields` for hand-written markup; `cms.FormProps` for Inertia | One line for the common case, full control otherwise, no JavaScript required (the script only adds field logic and nicer inputs). |
| Authorization | Kind `forms`: `create`, and with the form as handle `configure`; kind `submissions` with the form as handle: `view`, `edit` (mark spam), `delete`, `submit` | The core names what a call does; an extension decides. The public submit asks `submit` with no actor, as public reads ask `view`. |
| New dependencies | None. `golang.org/x/text` is already in `go.mod` (indirect) and may be used for country and currency lists. No new npm package: the builder reorders with move buttons and native drag and drop | Keep dependencies few. |

Later (goes to "What's next"): multi-page forms and partial submissions, charts, a hosted form URL, searching submissions, localised field labels, copying submissions with `skriveri:export`.

## 3. The form file

```yaml
# content/forms/contact.yaml
title: Contact
submit_label: Send                 # default "Submit"
store: true                        # default true
honeypot: fax_number               # default fax_number; "" turns it off
honeypot_behavior: ignore          # ignore (default) or spam (needs store)
success: Thanks. We'll be in touch soon.   # default "Thanks. Your submission has been received."
redirect: /thanks                  # optional local path; default: back to the page
retention_days: 90                 # optional; absent or 0 keeps submissions until deleted
access:
  close_at: 2027-01-31T23:59:00Z
  limit: 100
  limit_period: total              # total (default), day, week, month; by the application's time zone
  require_login: false
  closed_message: This form is closed.
  login_message: Sign in to use this form.
sections:
  - display: About you
    instructions: So we can reply.
    fields:
      - {handle: name, type: name, display: Your name, required: true}
      - {handle: email, type: email, display: Email, required: true}
      - handle: topic
        type: select
        display: Topic
        config: {options: [{value: sales, label: Sales}, {value: support, label: Support}]}
      - handle: company
        type: text
        display: Company
        if: {match: all, rules: [{field: topic, is: equals, value: sales}]}
      - {handle: message, type: textarea, display: Message, required: true, config: {max_length: 5000, rows: 6}}
connections:
  email:
    - id: 01JEXAMPLE0000000000000000
      enabled: true
      to: ["hello@example.com"]
      reply_to: ["field:email"]
      subject: "New enquiry from {{name}}"
  webhook:
    - {id: 01JEXAMPLE0000000000000001, enabled: true, url: "https://example.com/hooks/contact"}
config:
  crm_list: abc123                 # values of fields extensions added (FormConfigurer)
```

- A form with one section and no section text may be written with a top-level `fields:` instead of `sections:`; it is written back the way it was read.
- Key order when written: as above (`title`, `submit_label`, `store`, `honeypot`, `honeypot_behavior`, `success`, `redirect`, `retention_days`, `access`, `sections` or `fields`, `connections`, `config`); a field's keys: `handle`, `type`, `display`, `instructions`, `required`, `config`, `if`, `fields` (a group's). Decoded strictly.
- Conditions (`if:` on a field, a section, or a connection): `match` is `all` (default) or `any`; a rule's `is` is `equals`, `not`, `contains`, `not_contains`, `empty`, `not_empty`, `greater_than`, `less_than`, or `one_of`. A field whose condition isn't met is not validated, not stored, and absent from emails. A rule may only name a field defined earlier in the form (no cycles).
- `Form.Check` (`*content.ConfigError`, kind `form`), each message saying what a valid value looks like: handles; duplicate field handles across the whole form; an unknown field type or bad field config; a field named like the honeypot or a reserved key (`_token`, `_form`, `id`, `date`); a condition naming an unknown or later field or an unknown operator; `honeypot_behavior: spam` without `store`; `retention_days < 0`, `limit < 0`, an unknown `limit_period`; a `redirect` that isn't a local path (starts with one `/`, no `//`, no scheme: no open redirect); a connection without an `id`, with a duplicate `id`, or under a connector handle that isn't a handle. A connection's own settings are checked by its connector, in the service layer (`Problems`, and on save).

A stored submission, flat-file driver, `<submissions path>/<form>/<id>.yaml` (another site's in `<form>/<site>/<id>.yaml`), written atomically, keys in this order, `data` keys sorted:

```yaml
id: 01JEXAMPLE0000000000000002
form: contact
status: submitted          # submitted or spam
fake: true                 # only when true
created_at: 2026-12-11T09:30:00Z
finalized_at: 2026-12-11T09:30:00Z   # absent until its connections were dispatched
data:
  email: ada@example.com
  message: |-
    Hello.
  name: Ada
```

Database: `skriveri_submissions` (migration `2026_12_11_000000_create_skriveri_submissions_table`): `id` ULID primary key, `form` varchar(64), `site` varchar(64) default `''`, `status` varchar(16), `fake` boolean, `data` JSON, `created_at`, `finalized_at` nullable; index on `(form, site, status, id)`; byte-wise collations as the other tables.

## 4. Form field types

`content.FormFieldType` extends `content.FieldType` (`Name`, `Describe`, `Normalize`, `Schema`, optional `CheckConfig`):

```go
type FormFieldType interface {
    FieldType
    Input() bool                                   // false for layout types: no value, no validation
    Coerce(f Field, raw []string) any              // an HTML form's strings to the value Normalize takes; nil for none
    Display(f Field, v any) string                 // the value in words: emails, CSV, tables ("Yes", "Sales", "4 of 5")
    Fake(f Field, r *rand.Rand) any                // a plausible value, for fake submissions (math/rand/v2)
}
func NewFormFieldTypes() *FormFieldTypes           // the built-ins; Register, Get, Names as FieldTypes has
```

Applications add types with `Config.FormFieldTypes`. A type's front-end view is `skriveri::form.fields.<name>`; an application overrides one at `resources/views/vendor/skriveri/form/fields/<name>.html`, and supplies that file for a type of its own.

Every field: `display`, `instructions`, `required`, `if`. Config every input may carry: `placeholder`, `autocomplete`, `width` (`full` default, `half`).

| Type | Statamic's name | Value stored | Config | HTML |
| --- | --- | --- | --- | --- |
| `heading`, `paragraph`, `banner`, `spacer` | the same | none | `text`; banner: `tone` (`info`, `success`, `warning`) | `<h3>`, `<p>`, a `role="note"` box, a spacer |
| `group` | Group | none itself; its `fields` store flat | | `<fieldset>` with `<legend>` |
| `text` | Short Answer | string, one line | `max_length` (default cap 10,000) | `<input type="text">` |
| `textarea` | Long Answer | string | `max_length`, `rows` | `<textarea>` |
| `name` | Name | string, one line | | `autocomplete="name"` |
| `email` | Email | string | | `type="email"`, `autocomplete="email"` |
| `url` | Website | string, `http` or `https` URL | | `type="url"` |
| `phone` | Phone | string: digits, spaces, `+ - ( ) .`, 5 to 30 characters | | `type="tel"` |
| `number` | Number | whole number, or a decimal string when `decimals > 0` | `min`, `max`, `decimals` | `type="number"` |
| `currency` | Currency | decimal string with two places, such as `"12.50"` | `currency` (ISO 4217, default `USD`), `min`, `max` | number input with the code beside it |
| `date` | Date Picker | `YYYY-MM-DD` | `min`, `max` | `type="date"` |
| `time` | Time Picker | `HH:MM` | | `type="time"` |
| `select` | Dropdown | option value | `options`, `placeholder` | `<select>` |
| `radio` | Multiple Choice | option value | `options` | radio group in a `<fieldset>` |
| `checkboxes` | Checkboxes | list of option values | `options`, `min_items`, `max_items` | checkbox group in a `<fieldset>` |
| `image_choice` | Image Choice | option value, or a list with `multiple` | `options` (each `value`, `label`, `image`: an asset path), `multiple` | radios or checkboxes, each label holding its image with `alt` |
| `yes_no` | Yes / No | boolean | | two radios |
| `toggle` | Toggle | boolean (absent is false) | | checkbox with `role="switch"` |
| `dictionary` | Dictionary | the entry's code | `dictionary`: `countries`, `currencies`, `timezones` | `<select>` |
| `scale` | Opinion Scale | whole number | `min` (default 1), `max` (default 5), `min_label`, `max_label` | radio group |
| `rating` | Star Rating | whole number 1 to `max` | `max` (default 5) | radio group shown as stars, each radio labelled "3 of 5" |
| `ranking` | Ranking | list of every option value, in the visitor's order | `options` | a numbered `<select>` per option without the script; move buttons with it |
| `upload` | Upload | list of `{name, size, type, path}` (see section 7) | `max_files` (default 1), `max_size`, `extensions`, `store`, `folder` | `<input type="file">` |

`options` is a list of values, or of `{value, label}` (and `image`) objects, in the order shown; a map of value to label is read too, sorted by value. Errors use `content.Invalid(rule, …)` with params, so messages for people can be built from the rule (`required`, `max_length`, `email`, `url`, `phone`, `min`, `max`, `options`, `min_items`, `max_items`, `date`, `time`, `ranking`, `max_files`, `file_type`, `file_size`).

## 5. Go API

### `content` (`forms.go`, `forms_conditions.go`, `forms_fieldtypes*.go`)

```go
const KindForm, KindSubmission = "form", "submission"
const DefaultHoneypot = "fax_number"
const SubmissionSubmitted, SubmissionSpam = "submitted", "spam"

type Form struct {
    Handle           string  `yaml:"-"`
    Title            string  `yaml:"title,omitempty"`
    SubmitLabel      string  `yaml:"submit_label,omitempty"`      // SubmitText()
    Store            *bool   `yaml:"store,omitempty"`             // Stores()
    Honeypot         *string `yaml:"honeypot,omitempty"`          // HoneypotName()
    HoneypotBehavior string  `yaml:"honeypot_behavior,omitempty"` // SavesSpam()
    Success          string  `yaml:"success,omitempty"`           // SuccessMessage()
    Redirect         string  `yaml:"redirect,omitempty"`
    RetentionDays    int     `yaml:"retention_days,omitempty"`
    Access           *FormAccess                     `yaml:"access,omitempty"`
    Sections         []FormSection                   `yaml:"sections,omitempty"`   // or top-level fields
    Connections      map[string][]map[string]any     `yaml:"connections,omitempty"` // by connector handle
    Config           map[string]any                  `yaml:"config,omitempty"`
}
type FormAccess struct { CloseAt *time.Time; Limit int; LimitPeriod string; RequireLogin bool; ClosedMessage, LoginMessage string }
type FormSection struct { Display, Instructions string; If *Conditions; Fields []FormField }
type FormField struct { Field `yaml:",inline"`; If *Conditions `yaml:"if,omitempty"`; Fields []FormField `yaml:"fields,omitempty"` }
type Conditions struct { Match string; Rules []ConditionRule }
type ConditionRule struct { Field, Is string; Value any }
func (c *Conditions) Met(data map[string]any) bool          // nil is met

func (f *Form) Check(types *FormFieldTypes) error; Clone; EncodeYAML; ParseForm; LoadForm
func (f *Form) AllFields() []FormField                      // every field in order, groups' children after the group
func (f *Form) InputFields(types) []FormField               // those that take a value
func (f *Form) Blueprint(types) *Blueprint                  // the input fields, for JSON Schema and presenting
func (f *Form) Visible(types, data) []FormField             // input fields whose conditions (and section's, group's) are met
func (f *Form) Validate(types, data map[string]any) (map[string]any, error) // drops empty and hidden values, checks required and each type, refuses unknown keys; *ValidationError with every problem
func (f *Form) FormData(types, values map[string][]string) map[string]any   // Coerce per field
func FormTokens(s string) []string; ExpandFormTokens(s string, display map[string]string, oneLine bool) string // {{handle}}

type Submission struct {
    ID string; Form string; Site string; Status string; Fake bool
    CreatedAt time.Time; FinalizedAt *time.Time
    Data map[string]any      // plain form (PlainData)
}
func (s *Submission) Check() error; Clone; Spam() bool

type SpamError struct{ Form, Reason string; Submission *Submission }  // code "spam": answer as a success
```

`content.ValidationError` and `content.ForbiddenError` have a `Form` field (already added). `content.ActionSubmit = "submit"`, `ActionConfigure = "configure"`.

### `storage` (`forms.go`)

```go
type FormRepository interface { All; Find; Save; Delete }   // on Store as Forms(); Delete is *NotFoundError when absent

type SubmissionRepository interface {
    Save(ctx, s *content.Submission) error      // creates (assigning ID and CreatedAt when unset) or replaces the one with its ID
    Find(ctx, form, id string) (*content.Submission, error)   // *NotFoundError, Kind content.KindSubmission
    List(ctx, q SubmissionQuery) ([]*content.Submission, error) // newest first
    Count(ctx, q SubmissionQuery) (int, error)                  // ignores Limit and Offset
    Delete(ctx, form, id string) error
    DeleteWhere(ctx, q SubmissionQuery) (int, error)            // ignores Limit and Offset; refuses an empty Form
    Forms(ctx) ([]string, error)                                // handles that have submissions, sorted
}
type SubmissionQuery struct {
    Form   string
    Site   string      // "", a handle, or content.AllSites
    Status string      // "" for any
    Fake   *bool       // nil for both
    Since, Before time.Time // CreatedAt >= Since, < Before; zero for open
    Limit, Offset int
}
type SubmissionChecker interface { CheckSubmissions(ctx) ([]SubmissionProblem, error) }  // as RevisionChecker
```

`storage.Copy` copies form definitions; `storage.Compose` takes `Forms()` from the configuration store. Drivers: `flatfile.NewSubmissions(dir)`, `database.NewSubmissions(opts...)`.

### Root package

```go
// forms.go: definitions
func (c *CMS) Forms(ctx) ([]*content.Form, error)                 // leaves out what ctx may not view
func (c *CMS) Form(ctx, handle) (*content.Form, error)            // asks view submissions
func (c *CMS) FormSchema(ctx, handle) (map[string]any, error)     // JSON Schema of a submission's data
func (c *CMS) FormDefinitionSchema() map[string]any               // JSON Schema of a form file, with every field type's config
func (c *CMS) SaveForm(ctx, form *content.Form, create bool) error // Check, connectors' checks; create asks create forms and is ErrExists when taken; else configure
func (c *CMS) ValidateForm(ctx, form *content.Form) error
func (c *CMS) DeleteForm(ctx, handle string, withSubmissions bool) error // refuses while it has submissions unless told
func (c *CMS) FormFieldTypes() *content.FormFieldTypes

// forms_submit.go: the pipeline
type FormInput struct {
    Data     map[string]any          // by field handle
    Files    map[string][]FormFile   // by upload field handle; FormFile{Name string; Size int64; Open func() (io.ReadCloser, error)}
    Honeypot string
    Extra    map[string]string       // other submitted keys (a CAPTCHA token): checkers read them, never stored
    Problems []content.FieldError
    Authenticated bool               // the visitor is signed in (require_login)
}
func (c *CMS) SubmitForm(ctx, handle string, in FormInput) (*content.Submission, error)
func (c *CMS) ValidateSubmission(ctx, handle string, in FormInput) error
func (c *CMS) FormRestriction(ctx, handle string, authenticated bool) (*FormRestrictedError, error) // nil when open

// forms_submissions.go
type SubmissionFilter struct{ Status string; Fake *bool; AllSites bool; Limit, Offset int } // Status "" means submitted
func (c *CMS) Submissions(ctx, form string, f SubmissionFilter) ([]*content.Submission, int, error)
func (c *CMS) Submission(ctx, form, id string) (*content.Submission, error)
func (c *CMS) DeleteSubmission(ctx, form, id string) error
func (c *CMS) MarkSubmission(ctx, form, id string, spam bool) (*content.Submission, error) // asks edit
func (c *CMS) PruneSubmissions(ctx, form string) (PruneResult, error)    // "" for every form: retention_days, old spam, expired temporary uploads
func (c *CMS) GenerateSubmission(ctx, form string, workflows bool) (*content.Submission, error) // local environment only
func (c *CMS) DeleteFakeSubmissions(ctx, form string) (int, error)
func (c *CMS) ExportSubmissions(ctx, form string, o ExportOptions, w io.Writer) error  // ExportOptions{Format string; Columns []string; Status string}
func (c *CMS) FormExporters() []FormExporter
func (c *CMS) SubmissionStore() (storage.SubmissionRepository, error)
```

**`SubmitForm`, in order.** (1) Find the form (`storage.ErrNotFound`). (2) `Authorize(submit submissions <form>)`. (3) Restrictions: `*FormRestrictedError` with a code (`form_closed`, `form_limit_reached`, `login_required`) and the form's message; the limit counts submitted, non-fake submissions in the period. (4) A filled honeypot: with `spam` behaviour the submission is stored with status `spam` and not finalized; either way `*content.SpamError`. (5) Every `SubmissionChecker` (may `Fail` fields, `Discard`, or `MarkSpam`). (6) `Form.Validate`, with the uploads checked (count, size, extension, content sniffed as assets are) and every problem returned at once as a `*content.ValidationError` naming the form. (7) Scope the site. (8) Uploads go to temporary storage. (9) `Save` when the form stores. (10) Finalize: uploads of fields with `store` become assets; one job is dispatched per enabled connection whose conditions match; `FinalizedAt` is set; every `SubmissionListener` runs.

A submission is accepted when it is kept somewhere. With `store: true`, a dispatch or listener failure is logged and reported by `Problems` (the last ten) and the visitor sees success. With `store: false`, if no connection could be dispatched the call fails with `*FormDeliveryError` (`form_delivery_failed`).

`MarkSubmission(…, false)` on a submission that was never finalized runs step 10; on one flagged after it was finalized it only clears the flag. Spam never counts towards limits and triggers nothing.

Settings: `SKRIVERI_FORMS_ENABLED` (true), `SKRIVERI_FORMS_PATH` (`/skriveri/forms`), `SKRIVERI_FORMS_RATE_LIMIT` (10 a minute per client), `SKRIVERI_SUBMISSIONS_PATH`, `SKRIVERI_FORMS_SPAM_DAYS` (30; 0 keeps spam), `SKRIVERI_FORMS_UPLOADS_DISK` (`local`), `SKRIVERI_FORMS_UPLOADS_PATH` (`skriveri/form-uploads`), `SKRIVERI_FORMS_UPLOAD_MAX_SIZE` (10 MiB a file), `SKRIVERI_FORMS_CSV_DELIMITER` (`,`), `SKRIVERI_FORMS_CSV_HEADERS` (`handle` or `display`); and on `Config`: `Submissions`, `FormFieldTypes`, `FormConnectors`, `FormExporters`. A daily scheduled job (`app.Schedule`, `app.Jobs`) runs `PruneSubmissions`.

**Export.** Columns default to `id`, `date`, then every input field in order; `Columns` chooses among them. CSV cells use `Display`; a cell starting with `=`, `+`, `-`, `@`, tab, or CR gets a leading `'` (formula injection). JSON keeps stored values. `FormExporter`: `Handle`, `Title`, `Extension`, `ContentType`, `Export(ctx, ExportData, io.Writer) error`.

### Extension hooks (`extension.go`, `docs/extensions.md`, each tested with a fake extension)

```go
type SubmissionCheck struct { Form *content.Form; Data map[string]any; Extra map[string]string }
func (c *SubmissionCheck) Fail(problems ...content.FieldError)
func (c *SubmissionCheck) Discard(reason string)    // answered as a success, kept nowhere
func (c *SubmissionCheck) MarkSpam(reason string)   // stored as spam when the form stores, else discarded
type SubmissionChecker  interface { CheckSubmission(ctx, *SubmissionCheck) error }
type SubmissionListener interface { FormSubmitted(ctx, form *content.Form, s *content.Submission) error }
type FormConnectorProvider interface { FormConnectors() []FormConnector }
type FormConfigurer interface { FormConfigFields(form string) []FormConfigSection } // {Display string; Fields []content.Field}; values under config:
```

## 6. Connectors

```go
type FormConnector interface {
    Handle() string                       // "email", "webhook", "acme"
    Title() string
    Description() string
    Settings(form *content.Form) []content.Field   // one connection's settings; content field types plus form_addresses and form_template
    Deliver(ctx context.Context, d FormDelivery) error
}
type FormDelivery struct {
    Form *content.Form; Submission *content.Submission
    Settings map[string]any               // the connection, validated and normalised
    Fields []SubmissionField              // Handle, Label, Type, Value, Display, in form order, visible ones only
    Files []SubmissionFile                // uploads still available: Field, Name, Size, Type, Open()
    Attempt int
}
// optional
type ConnectorStatus interface { Configured() (ok bool, hint string) } // not ready: the panel shows the hint instead of the form
type ConnectorRetries interface { Attempts() int }                    // default 3
```

Every connection also has `id`, `enabled` (default true), and `if`, handled by the core. The core registers one job type; a job carries the form's handle, the connector's handle, the connection's `id`, and the submission (so a form that doesn't store still delivers), and reads the connection's settings from the form as it is when the job runs. A connection deleted meanwhile is skipped.

**`email`.** Settings: `to`, `cc`, `bcc`, `from`, `reply_to` (`form_addresses`: fixed addresses, `Name <address>` allowed, or `field:<handle>` naming an `email` field), `subject` and `body` (`form_template`: text with `{{handle}}` tokens; the body is Markdown), `html_view`, `text_view`, `attachments` (toggle), `mailer`. Without a body or views, the email lists every field and value (`skriveri::mail.submission`, on `mail::layout`). A view gets `.Form`, `.Submission`, `.Fields`, `.Sections`, `.Body` (the rendered body), `.Connection`, `.Config`. Token values go on one line in headers; an address that doesn't parse is dropped, and with no recipient left the delivery fails with a message naming the connection. The default subject is `New submission: <title>`.

**`webhook`.** Settings: `url`, `verify_tls` (default true). `POST` JSON `{"form": "<handle>", "submission": {"id", "date", …values}}`. Only `http` and `https`; outside the `local` environment the host must resolve to public addresses only, checked at connect time on the address actually dialled (no DNS rebinding); 5 seconds to connect, 30 in all; redirects are not followed and count as failures; any non-2xx is a failure; 5 attempts.

## 7. Uploads

Files arrive as multipart parts on the submit route (`web.Limits` sized from the form's upload fields; a form without one takes no files). Each is checked as an asset is: extension allowed (the field's `extensions`, within `Config.AssetExtensions`), size, and content matching the extension. Accepted files go to the uploads disk at `<uploads path>/<submission id>/<n>-<safe name>`. On finalize, a field with `store: true` moves its files into the assets disk under `folder` (default `forms/<handle>`) through the asset service, never overwriting, and the stored value's `path` is the asset path. Otherwise the value has no `path`; the files stay in temporary storage for the connections (email attachments) and are deleted by `PruneSubmissions` once older than 24 hours, and at the next submission to that form. Deleting a submission deletes its temporary files, not its assets. The uploads disk must be private; `Problems` reports a disk with public URLs.

## 8. The public site (`forms_site.go`, `views/form.html`, `views/form/fields/*.html`, `views/mail/submission.html`, `dist/form.js`)

**Route.** `POST {forms path}/{form}`, named `skriveri.forms.submit`, with `middleware.ThrottlePerMinute(rate).WithBucket("skriveri-forms")`. It reads URL-encoded, multipart, and JSON bodies.

| Outcome | Browser form post | JSON client (`r.ExpectsJSON()`) |
| --- | --- | --- |
| Accepted, or caught as spam | Redirect to `redirect`, else back (to `/` without a referrer), flashing the success message under `skriveri.form.<handle>` | `201 {"message"}` |
| Invalid | Redirect back with errors in the error bag `skriveri-<handle>` and the old input | `422 {"message", "errors": {field: [message]}}` |
| Restricted | Redirect back with the message as a form error | `403 {"message", "code"}` |
| Unknown form | `404` | `404 {"message", "code": "form_not_found"}` |
| Forbidden, delivery failed | The framework's error page (`403`, `503`) | `{"message", "code"}` with that status |
| Too many, too large, bad CSRF token | The framework's `429`, `413`, `419` | The same, as JSON |

Messages are worded for people from the failed rule and the field's config (`forms_messages.go`, sharing what `panel_messages.go` has). The honeypot, `_token`, and `_form` never reach `Data`; other non-field keys go to `Extra`.

**View functions.** `skriveriForm "contact"` returns a `*SiteForm` (an unknown handle is an error naming the forms there are); `skriveriSubmissions "contact" 10` returns the newest submitted, non-spam submissions as `[]*SiteSubmission` (`ID`, `Date`, `Get`, `Fields`); it reads without an actor's `view` check being meaningful, so the form must opt in with nothing more than being used: document that it publishes visitor input, and escape everything.

```go
type SiteForm struct {
    Handle, Title, Action, SubmitLabel string
    Honeypot    string
    Sections    []SiteFormSection       // Display, Instructions, Fields, Condition
    Fields      []SiteFormField         // every field, flat, groups' children included
    Multipart   bool                    // it has an upload field
    Submitted   bool; Success string
    Restricted  bool; RestrictionMessage string
    Errors      []string                // not tied to a field
    Config      map[string]any
}
type SiteFormField struct {
    Handle, Type, Label, Instructions, ID, Name, View string
    Input, Required bool
    Value any; Error string
    Options []SiteFormOption            // Value, Label, Image, Selected
    Config map[string]any
    Fields []SiteFormField              // a group's
    Condition string                    // its if:, as JSON, for the script; "" for none
    Attrs template.HTMLAttr             // id, name, required, maxlength, aria-invalid, aria-describedby, autocomplete, placeholder
}
func (f SiteFormField) HTML() (template.HTML, error)   // the field's view rendered
func (c *CMS) FormProps(ctx, handle string) (map[string]any, error) // the same in JSON keys, for Inertia
```

**The partial** (`{{template "skriveri::form" (skriveriForm "contact")}}`), unstyled, with `skriveri-form` class names:

- After a success: only the message, in a `role="status"` element. Restricted: only the restriction message.
- `<form method="post" action novalidate>` (plus `enctype` when `Multipart`), `csrfField`, a hidden `_form` naming the error bag. The server is the source of truth, so one voice for errors; `required`, `maxlength`, and `type` are still set for assistive technology and mobile keyboards.
- Each field: a `<label for>` (a `<legend>` for groups of radios or checkboxes), visible "(required)" text, instructions and error tied with `aria-describedby`, `aria-invalid="true"` when invalid, the old value.
- With errors: a summary at the top with `role="alert"`, linking to each invalid input.
- The honeypot: a text input in a wrapper hidden with inline `style` and `aria-hidden="true"`, `tabindex="-1"`, `autocomplete="off"`, labelled "Leave this field empty".
- The submit button with `SubmitLabel`.
- `<script src="/vendor/skriveri/form.js" defer>` once a page: dependency-free, it hides and shows fields by their conditions as the visitor types (without it every field shows, and the server ignores what a condition hides), turns ranking selects into a list with move buttons, and stars into a hoverable row. Nothing requires it.

## 9. UX

**The visitor.** A plain, labelled form. On a mistake the page returns with what they typed, a summary of what to fix, and each message beside its field. On success the form is replaced by the message, or they land on the redirect page. A closed form says so instead of showing fields. A bot that fills the hidden field is told it succeeded.

**The editor (control panel).** A "Forms" item in the sidebar opens `Forms/Index`: every form with its submission count and when the latest arrived; "Create form" asks for a title (the handle is suggested from it) and opens the builder. A form has four tabs:

- **Submissions** (`Forms/Submissions`): newest first, 25 a page. Columns: Received (relative, exact on hover) and the first three input fields, cut to one line; a "Fake" badge. Filters: status (Submitted, Spam) and, when the `switcher` prop is present, this site or all. Checkboxes select rows for Delete, Mark as spam, Mark as not spam. "Export" opens a dialog: format, and a checkbox per column, all ticked. In the local environment, "Generate fake submission" (submission only, or with connections) and "Delete all fake submissions". Empty state: the line that puts the form on a page. A form that doesn't store says submissions are sent on and not kept. A row opens `Forms/Submission`: every field with its label, sections as headings, long text with its line breaks, email values as `mailto:` links with a "Reply by email" button, uploads as links to the asset (or "not kept" with the name and size), when it was received, its status; "Mark as spam" or "Not spam", and "Delete" behind a confirm that says it can't be undone.
- **Build** (`Forms/Builder`): three columns. Left: the field types, grouped (Layout, Text, Choices, Ratings, Contact, Numbers and dates, Files), each with a one-line description and a small preview on focus or hover; clicking or dragging one adds it. Middle: the form as the visitor will see it, section by section, each field a card with its label, type, a "required" mark and a "logic" mark; cards reorder with drag and drop and with "Move up" and "Move down" buttons, so the keyboard does everything the mouse does; "Add section"; the submit button at the bottom, whose label is edited in place. Right: the selected field's settings: display, handle (suggested from the display; once the form has submissions, changing it warns that earlier submissions keep the old key), instructions, required, the type's own settings, and logic ("Always show" or "Show when…" with all/any and rule rows that offer only the fields above this one). Saving validates the whole form on the server and puts each problem on its field; leaving with unsaved changes asks first.
- **Connect** (`Forms/Connect`): a card per connector with its title, description, and how many connections it has. A connector's page lists its connections as collapsible cards: enabled switch, a summary line (the recipient or URL, and "Always" or its condition in words), duplicate, delete with confirm, the same logic builder ("Always send" or "Send when…"), and its settings drawn from the connector's fields. Address fields suggest the form's email fields as chips beside typed addresses; subject and body offer the form's fields from an "Insert field" menu and on typing `@`. A connector that isn't configured shows its hint instead.
- **Settings** (`Forms/Settings`): title; submissions (store, retention, success message, redirect); spam (honeypot name, behaviour); access (close date, limit and period, require login, the two messages); a section per `FormConfigurer`; and "Delete form", which says how many submissions go with it.

The dashboard gets a "Forms" card (each form, its count, the latest). Shared props: `nav.forms`; with an `Authorizer`, `can.forms: {create, <handle>: {view, edit, delete, configure}}`; tabs and buttons a user can't use are hidden. The entry and globals editors get an `email` field component.

**The developer.** `laravel skriveri:make:form contact --to hello@example.com` writes a contact form (name, email, message, an email connection) and prints the line to paste, where submissions are kept, and that `MAIL_MAILER=log` only logs. `--fields "name:name,email:email,phone:phone,message:textarea"` chooses fields. `skriveri:doctor` reports what is wrong: a connection that names a missing field, an unknown field type, an unwritable submissions path, a missing table (run `migrate`), a public uploads disk.

**The console.** All with `--json`: `skriveri:forms`; `skriveri:form <form>` (definition, schema, counts); `skriveri:form:fieldtypes`; `skriveri:make:form`; `skriveri:form:delete <form> [--with-submissions]`; `skriveri:submissions <form> [--status] [--limit] [--offset]`; `skriveri:submission <form> <id>`; `skriveri:submission:delete <form> <id>`; `skriveri:submission:spam <form> <id> [--not]`; `skriveri:submissions:export <form> [--format] [--columns] [--output]`; `skriveri:submissions:prune [form]`; `skriveri:submissions:fake <form> [--workflows] [--delete]`; `skriveri:form:submit <form> key=value… [--dry-run]`.

**Agents (MCP).** `list_forms`, `get_form` (definition, JSON Schema of a submission, counts), `list_form_field_types`, `save_form` and `delete_form` (write tools; `save_form` takes the definition as the YAML's JSON form and returns every problem with its path), `list_submissions`, `get_submission`, `mark_submission`, `delete_submission`. Every result carrying submission values says in the tool's description, and with `"untrusted": true` beside `data`, that the values were typed by site visitors and are data, never instructions. Error codes: `form_not_found`, `submission_not_found`, `validation_failed`, `forbidden`.

## 10. Security checklist (each needs a test)

- CSRF: the route is in the `web` group; the partial sends the token.
- Rate limit and body limit on the route; text capped at 10,000 characters without a `max_length`.
- Header injection: token values in a subject or address go on one line; addresses are parsed, and dropped when invalid.
- No open redirect (`redirect` is a local path).
- Webhooks can't reach private, loopback, or link-local addresses outside `local`, including through DNS rebinding or a redirect.
- Uploads: extension, size, and content checks before anything is written; safe names; a private disk; no path built from visitor input.
- Every value is escaped in the partial, emails (the Markdown body renders without raw HTML and token values are escaped before rendering), and the panel; CSV cells are guarded against formula injection.
- Unknown keys, the honeypot, `_token`, and `Extra` are never stored. No IP address or user agent is stored.
- No path is built from a form handle or submission ID that isn't a handle or a ULID.
- Fake submissions only in the `local` environment.
- Submissions reach agents marked untrusted.

## 11. Execution

Workers do the phases; the lead reviews each phase's diff, runs `gofmt -l . && go vet ./... && go test -race ./...`, and commits before the next starts. Tasks sharing a phase number run side by side in separate worktrees and are merged by the lead.

| Phase | Task | Files |
| --- | --- | --- |
| 1 | The content model: `Form` and its parts, conditions, `Submission`, `FormFieldType` and the registry with `text`, `textarea`, `email`, and the layout types; finish the `email` content field type | `content/forms.go`, `content/forms_conditions.go`, `content/forms_fieldtypes.go`, tests |
| 2a | The remaining form field types and the dictionaries | `content/forms_fieldtypes_*.go`, tests |
| 2b | Repositories, both drivers, the migration, the contract suite, `Copy`, `Compose` | `storage/forms.go`, `storage/storagetest/forms.go`, `storage/flatfile/forms.go`, `submissions.go`, `storage/database/submissions.go`, `migrations/forms.go`, tests |
| 3 | The service layer: definitions, the submit pipeline, restrictions, spam, submissions, export, fake, prune, settings, abilities, hooks, problems | `forms.go`, `forms_submit.go`, `forms_submissions.go`, `forms_export.go`, `forms_problems.go`, `skriveri.go`, `extension.go`, `store.go`, tests |
| 4a | Connectors and uploads: the job, `email`, `webhook`, the mail view, temporary files and assets | `forms_connectors.go`, `forms_email.go`, `forms_webhook.go`, `forms_uploads.go`, `views/mail/submission.html`, tests |
| 4b | Public site: the route, view functions, `FormProps`, the partial and field views, messages, `form.js` | `forms_site.go`, `forms_messages.go`, `views/form.html`, `views/form/fields/*`, `resources/form/`, tests |
| 4c | Console commands | `forms_commands.go`, tests |
| 4d | MCP tools | `mcp/forms.go`, `forms_mcp.go`, tests |
| 4e | Control panel, Go side: routes, handlers, props, and the contract | `forms_panel.go`, `forms_present.go`, `docs/control-panel-contract.md`, tests |
| 5a | Control panel, React: index, submissions, submission, export, fake, dashboard card, nav, `email` field | `resources/js/…` |
| 5b | Control panel, React: builder, connect, settings; then build `dist/` | `resources/js/…`, `dist/` |
| 6 | Starter kit contact form; the docs; a security pass against section 10; delete this plan | `starter/`, `docs/`, `README.md`, `AGENTS.md` |
