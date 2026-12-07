package skriveri

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Roles and permissions. Users are the application's: Skriveri never
// stores them. The application says who acts ([Config.User] for the
// control panel, [Config.MCPRole] for agents), roles are configuration in
// the content directory's roles.yaml, and the service layer checks the
// permissions of the actor in the context of every call. A context without
// an actor, such as a console command's, is not restricted.

// User is the control panel's current user, as [Config.User] describes
// them: who they are, and the roles they hold.
type User struct {
	// ID identifies the user, such as their primary key as text.
	ID string
	// Name is the user's name, shown in the control panel. Optional.
	Name string
	// Email is the user's email address, shown in the control panel.
	// Optional.
	Email string
	// Roles are the handles of the roles the user holds, from roles.yaml.
	// A handle that names no role is ignored, and logged once.
	Roles []string
	// Super lets the user do everything, whatever their roles.
	Super bool
}

// Actor is who a call to the service layer acts for: a control panel
// user, or an MCP client. It has [User]'s fields, so skriveri.Actor(user)
// converts one.
type Actor User

// actorKey is the context key of the actor.
type actorKey struct{}

// WithActor returns a copy of ctx in which the service layer acts for a:
// every call made with it is limited to what a's roles allow.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorFrom returns the actor ctx carries, and whether it carries one. A
// context without an actor is not restricted.
func ActorFrom(ctx context.Context) (Actor, bool) {
	if ctx == nil {
		return Actor{}, false
	}
	a, ok := ctx.Value(actorKey{}).(Actor)

	return a, ok
}

// RoleSource supplies the roles. Skriveri reads roles.yaml in the content
// directory unless [Config.Roles] gives another source, such as
// [StaticRoles] in a test.
type RoleSource interface {
	// Roles returns every role, sorted by handle.
	Roles(ctx context.Context) ([]*content.Role, error)
}

// RoleWriter is a RoleSource whose roles can be changed, as roles.yaml's
// can, by skriveri:make:role.
type RoleWriter interface {
	RoleSource
	// SaveRoles replaces every role.
	SaveRoles(ctx context.Context, roles []*content.Role) error
}

// StaticRoles returns a RoleSource of fixed roles, for tests and for
// applications that define their roles in code.
func StaticRoles(roles ...*content.Role) RoleSource {
	sorted := slices.Clone(roles)
	slices.SortFunc(sorted, func(a, b *content.Role) int { return strings.Compare(a.Handle, b.Handle) })

	return staticRoles(sorted)
}

type staticRoles []*content.Role

func (s staticRoles) Roles(context.Context) ([]*content.Role, error) { return s, nil }

// RolesFile is the name of the roles file in the content directory.
const RolesFile = "roles.yaml"

// fileRoles reads roles from a YAML file, again whenever the file changes,
// so an edited roles.yaml applies without a restart. A missing file has no
// roles.
type fileRoles struct {
	path string

	mu      sync.Mutex
	modTime time.Time
	size    int64
	read    bool
	roles   []*content.Role
	err     error
}

func (f *fileRoles) Roles(context.Context) ([]*content.Role, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fi, err := os.Stat(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		f.read, f.roles, f.err = false, nil, nil
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot read the roles in %s: %w", f.path, err)
	}
	if f.read && fi.ModTime().Equal(f.modTime) && fi.Size() == f.size {
		return f.roles, f.err
	}
	f.read, f.modTime, f.size = true, fi.ModTime(), fi.Size()
	data, err := os.ReadFile(f.path)
	if err != nil {
		f.roles, f.err = nil, fmt.Errorf("skriveri: cannot read the roles in %s: %w", f.path, err)
		return nil, f.err
	}
	f.roles, f.err = content.ParseRoles(data)
	var cerr *content.ConfigError
	if errors.As(f.err, &cerr) {
		cerr.File = f.path
	}

	return f.roles, f.err
}

func (f *fileRoles) SaveRoles(_ context.Context, roles []*content.Role) error {
	data, err := content.EncodeRoles(roles)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if old, err := os.ReadFile(f.path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
		return fmt.Errorf("skriveri: writing the roles to %s: %w", f.path, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.path), ".roles-*.yaml")
	if err != nil {
		return fmt.Errorf("skriveri: writing the roles to %s: %w", f.path, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("skriveri: writing the roles to %s: %w", f.path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("skriveri: writing the roles to %s: %w", f.path, err)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return fmt.Errorf("skriveri: writing the roles to %s: %w", f.path, err)
	}
	if err := os.Rename(tmp.Name(), f.path); err != nil {
		return fmt.Errorf("skriveri: writing the roles to %s: %w", f.path, err)
	}
	f.read = false

	return nil
}

// roleSource returns where the roles come from: [Config.Roles], or
// roles.yaml in the content directory.
func roleSource(cfg Config, base string) RoleSource {
	if cfg.Roles != nil {
		return cfg.Roles
	}
	dir := cfg.ContentPath
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(base, dir)
	}

	return &fileRoles{path: filepath.Join(dir, RolesFile)}
}

// rolesPath returns the roles file's path for messages: relative to the
// application's base path, or "Config.Roles" when the application supplies
// the roles.
func (c *CMS) rolesPath() string {
	if f, ok := c.roles.(*fileRoles); ok {
		return c.relPath(f.path)
	}

	return "Config.Roles"
}

// Roles returns every role, sorted by handle.
func (c *CMS) Roles(ctx context.Context) ([]*content.Role, error) {
	if c.roles == nil {
		return nil, errNotRegistered
	}

	return c.roles.Roles(ctx)
}

// Role returns the role with a handle, or nil when there is none.
func (c *CMS) Role(ctx context.Context, handle string) (*content.Role, error) {
	roles, err := c.Roles(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range roles {
		if r.Handle == handle {
			return r, nil
		}
	}

	return nil, nil
}

// SaveRole creates or replaces a role in roles.yaml, keeping the others.
// Its handle must be valid, and each permission valid for the collections
// that exist; otherwise it returns a *content.ConfigError with Kind
// "roles" listing what is wrong. An actor in ctx needs [content.PermSuper].
func (c *CMS) SaveRole(ctx context.Context, role *content.Role) error {
	if err := c.allowSuper(ctx, "change roles"); err != nil {
		return err
	}
	if role == nil {
		return errors.New("skriveri: SaveRole needs a role")
	}
	w, ok := c.roles.(RoleWriter)
	if !ok {
		return errors.New("skriveri: the roles come from Config.Roles, which can't be changed: change them where Config.Roles reads them")
	}
	if !content.ValidHandle(role.Handle) {
		return &content.ConfigError{Kind: "roles", Handle: role.Handle, Problems: []string{fmt.Sprintf("role handle %q is invalid: %s", role.Handle, content.HandleRule)}}
	}
	handles, err := c.collectionHandles(ctx)
	if err != nil {
		return err
	}
	saved := &content.Role{Handle: role.Handle, Title: role.Title, Permissions: []string{}}
	for _, s := range role.Permissions {
		p, err := content.ParsePermission(s)
		if err == nil && !slices.Contains(saved.Permissions, p.Name) {
			saved.Permissions = append(saved.Permissions, p.Name)
		}
	}
	check := &content.Role{Handle: role.Handle, Permissions: role.Permissions}
	sets, err := c.globalHandles(ctx)
	if err != nil {
		return err
	}
	problems := append(check.Check(handles), check.CheckGlobals(sets)...)
	problems = append(problems, check.CheckSites(c.siteHandleList())...)
	if len(problems) > 0 {
		for i, p := range problems {
			problems[i] = strings.TrimPrefix(p, "skriveri: ")
		}
		return &content.ConfigError{Kind: "roles", Handle: role.Handle, File: c.rolesPath(), Problems: problems}
	}
	roles, err := w.Roles(ctx)
	if err != nil {
		return err
	}
	out := make([]*content.Role, 0, len(roles)+1)
	for _, r := range roles {
		if r.Handle != role.Handle {
			out = append(out, r)
		}
	}

	return w.SaveRoles(ctx, append(out, saved))
}

// Permissions lists every valid permission string for the collections
// and taxonomies that exist; see content.ParsePermission. With a
// sites.yaml, it lists the site permissions for its sites too.
func (c *CMS) Permissions(ctx context.Context) ([]string, error) {
	handles, err := c.collectionHandles(ctx)
	if err != nil {
		return nil, err
	}
	taxonomies, err := c.taxonomyHandles(ctx)
	if err != nil {
		return nil, err
	}

	sets, err := c.globalHandles(ctx)
	if err != nil {
		return nil, err
	}

	out := append(content.ValidPermissionsWith(handles, taxonomies), content.ValidGlobalPermissions(sets)...)
	if sites, configured, _ := c.siteConfig(); configured {
		out = append(out, content.ValidSitePermissions(siteHandles(sites))...)
	}

	return out, nil
}

// siteHandleList returns the handles of the sites.
func (c *CMS) siteHandleList() []string {
	sites, _, _ := c.siteConfig()

	return siteHandles(sites)
}

// taxonomyHandles returns the handles of every taxonomy, whatever the
// actor in ctx may view.
func (c *CMS) taxonomyHandles(ctx context.Context) ([]string, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	all, err := s.Taxonomies().All(ctx)
	if err != nil {
		return nil, err
	}
	handles := make([]string, len(all))
	for i, t := range all {
		handles[i] = t.Handle
	}

	return handles, nil
}

// collectionHandles returns the handles of every collection, whatever the
// actor in ctx may view.
func (c *CMS) collectionHandles(ctx context.Context) ([]string, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	cols, err := s.Collections().All(ctx)
	if err != nil {
		return nil, err
	}
	handles := make([]string, len(cols))
	for i, col := range cols {
		handles[i] = col.Handle
	}

	return handles, nil
}

// permissionsOf returns what the actor in ctx may do, or nil when ctx is
// not restricted: it carries no actor, or a super actor. An actor whose
// roles cannot be read may do nothing, and gets the error.
func (c *CMS) permissionsOf(ctx context.Context) (*content.PermissionSet, error) {
	a, ok := ActorFrom(ctx)
	if !ok || a.Super {
		return nil, nil
	}
	if c.roles == nil {
		return nil, errNotRegistered
	}
	roles, err := c.roles.Roles(ctx)
	if err != nil {
		return nil, err
	}
	var perms []content.Permission
	for _, handle := range a.Roles {
		i := slices.IndexFunc(roles, func(r *content.Role) bool { return r.Handle == handle })
		if i < 0 {
			c.unknownRole(ctx, a, handle)
			continue
		}
		for _, s := range roles[i].Permissions {
			if p, err := content.ParsePermission(s); err == nil {
				perms = append(perms, p)
			}
		}
	}

	return content.NewPermissionSet(perms...), nil
}

// unknownRole logs, once per handle, that an actor holds a role that
// roles.yaml does not define.
func (c *CMS) unknownRole(ctx context.Context, a Actor, handle string) {
	if _, logged := c.loggedRoles.LoadOrStore(handle, true); logged {
		return
	}
	msg := fmt.Sprintf("skriveri: the role %q is not defined in %s, so it allows nothing: define it there, or stop giving it to users", handle, c.rolesPath())
	if c.warn != nil {
		c.warn(msg)
		return
	}
	slog.WarnContext(ctx, msg, "role", handle, "actor", a.ID)
}

// Allow returns nil when the actor in ctx has a permission, such as "edit
// blog entries" or "upload assets", and otherwise a *ForbiddenError. A
// context without an actor has every permission. An invalid permission
// string is a *content.PermissionError.
func (c *CMS) Allow(ctx context.Context, permission string) error {
	p, err := content.ParsePermission(permission)
	if err != nil {
		return err
	}
	set, err := c.permissionsOf(ctx)
	if err != nil || set == nil || set.Allows(p) {
		return err
	}
	action := p.Name
	switch {
	case p.IsEntry():
		action = string(p.Action)
	case p.IsTerm():
		action = string(p.TermAction)
	}

	return &ForbiddenError{Permission: p.Name, Collection: p.Collection, Taxonomy: p.Taxonomy, Action: action}
}

// Can reports whether the actor in ctx has a permission; see [CMS.Allow].
func (c *CMS) Can(ctx context.Context, permission string) bool {
	return c.Allow(ctx, permission) == nil
}

// ForbiddenError is returned by the service layer for a call that the
// actor in its context may not make. It names the permission that is
// missing; its code is "forbidden".
type ForbiddenError = content.ForbiddenError

// allowEntries checks that the actor in ctx may take an action on a
// collection's entries.
func (c *CMS) allowEntries(ctx context.Context, action content.EntryAction, collection string) error {
	set, err := c.permissionsOf(ctx)
	if err != nil || set == nil || set.CanEntries(action, collection) {
		return err
	}

	return &ForbiddenError{Permission: content.EntryPermission(action, collection), Collection: collection, Action: string(action)}
}

// allowAssets checks that the actor in ctx has an asset permission.
func (c *CMS) allowAssets(ctx context.Context, permission string) error {
	set, err := c.permissionsOf(ctx)
	if err != nil || set == nil || set.CanAssets(permission) {
		return err
	}
	action, _, _ := strings.Cut(permission, " ")
	if permission == content.PermManageAssetFolders {
		action = "manage folders"
	}

	return &ForbiddenError{Permission: permission, Action: action}
}

// allowSuper checks that the actor in ctx may do everything, as an action
// that no narrower permission allows needs.
func (c *CMS) allowSuper(ctx context.Context, action string) error {
	set, err := c.permissionsOf(ctx)
	if err != nil || set == nil {
		return err
	}

	return &ForbiddenError{Permission: content.PermSuper, Action: action}
}

// allowSave checks that the actor in ctx may save e: create (a new entry)
// or edit (an existing one) on its collection, and publish as well when
// the entry is published before or after the save. A new entry without a
// status is published, as storage treats it.
func (c *CMS) allowSave(ctx context.Context, e *content.Entry) error {
	set, err := c.permissionsOf(ctx)
	if err != nil || set == nil || e == nil {
		return err
	}
	collection := e.Collection
	sites, _, _ := c.siteConfig()
	site := targetSite(ctx, sites, e.Site)
	action := content.ActionCreate
	published := e.Status == "" || e.Status == content.StatusPublished
	if e.ID != "" && content.ValidID(e.ID) {
		s, err := c.Store()
		if err != nil {
			return err
		}
		existing, err := s.Entries().Find(ctx, e.ID)
		switch {
		case err == nil:
			action = content.ActionEdit
			collection = existing.Collection
			site = c.siteHandle(existing.Site)
			published = published || existing.Status == "" || existing.Status == content.StatusPublished
		case !errors.Is(err, storage.ErrNotFound):
			return err
		}
	}
	if err := c.allowEntries(ctx, action, collection); err != nil {
		return err
	}
	if err := c.allowSite(ctx, site); err != nil {
		return err
	}
	if published {
		return c.allowEntries(ctx, content.ActionPublish, collection)
	}

	return nil
}

// problemsAllowed reports whether the actor in ctx may see the content's
// problems.
func (c *CMS) problemsAllowed(ctx context.Context) bool {
	set, err := c.permissionsOf(ctx)

	return err == nil && (set == nil || set.CanViewProblems())
}

// roleProblems lists what is wrong with the roles, for [CMS.Problems]: a
// roles file that cannot be read (kind unreadable: no role allows
// anything), and permissions that are not permissions or name a collection
// or taxonomy that does not exist (kind invalid). A nil list of handles
// checks none.
func (c *CMS) roleProblems(ctx context.Context, collections, taxonomies []string) []Problem {
	if c.roles == nil {
		return nil
	}
	roles, err := c.roles.Roles(ctx)
	if err != nil {
		return []Problem{{Path: c.rolesPath(), Kind: ProblemUnreadable, Message: err.Error() + ": until it is fixed, no role allows anything"}}
	}
	var out []Problem
	for _, r := range roles {
		msgs := append(r.CheckWith(collections, taxonomies), r.CheckSites(c.siteHandleList())...)
		for _, msg := range msgs {
			out = append(out, Problem{Path: c.rolesPath(), Kind: ProblemInvalid, Message: msg})
		}
	}

	return out
}

// mcpActor returns the actor of MCP requests: none, unless
// [Config.MCPRole] names a role. Their changes are recorded in revisions as
// made by "MCP".
func (c *CMS) mcpActor(ctx context.Context) context.Context {
	ctx = WithRevisionAuthor(ctx, mcpAuthor)
	if c.cfg.MCPRole == "" {
		return ctx
	}

	return WithActor(ctx, Actor{ID: "mcp", Name: "MCP", Roles: []string{c.cfg.MCPRole}})
}

// checkMCPRole checks that [Config.MCPRole], when set, names a role.
func (c *CMS) checkMCPRole() error {
	if c.cfg.MCPRole == "" {
		return nil
	}
	roles, err := c.roles.Roles(context.Background())
	if err != nil {
		return fmt.Errorf("skriveri: SKRIVERI_MCP_ROLE is %q, but the roles can't be read: %w", c.cfg.MCPRole, err)
	}
	handles := make([]string, len(roles))
	for i, r := range roles {
		if r.Handle == c.cfg.MCPRole {
			return nil
		}
		handles[i] = r.Handle
	}
	if len(handles) == 0 {
		return fmt.Errorf("skriveri: SKRIVERI_MCP_ROLE is %q, but %s defines no roles: define the role there (see skriveri:make:role), or unset SKRIVERI_MCP_ROLE to let agents do everything", c.cfg.MCPRole, c.rolesPath())
	}

	return fmt.Errorf("skriveri: SKRIVERI_MCP_ROLE is %q, which is not a role in %s: use one of %s, or define it there", c.cfg.MCPRole, c.rolesPath(), strings.Join(handles, ", "))
}
