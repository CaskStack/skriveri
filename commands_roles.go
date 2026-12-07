package skriveri

import (
	"context"
	"flag"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/caskstack/skriveri/content"
)

// The role commands: skriveri:roles, skriveri:permissions, and
// skriveri:make:role.

// roleJSON presents a role: {handle, title, permissions}.
func roleJSON(r *content.Role) map[string]any {
	perms := r.Permissions
	if perms == nil {
		perms = []string{}
	}

	return map[string]any{"handle": r.Handle, "title": r.RoleTitle(), "permissions": perms}
}

// rolesCommand lists the roles.
type rolesCommand struct {
	cms  *CMS
	json bool
}

func (*rolesCommand) Name() string { return "skriveri:roles" }
func (*rolesCommand) Description() string {
	return "List the roles in roles.yaml and their permissions (--json for machine-readable output)"
}

func (cmd *rolesCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON array of {handle, title, permissions}`)
}

func (cmd *rolesCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *rolesCommand) run(ctx context.Context, con *console.Console) error {
	roles, err := cmd.cms.Roles(ctx)
	if err != nil {
		return err
	}
	list := make([]map[string]any, len(roles))
	rows := make([][]string, len(roles))
	for i, r := range roles {
		list[i] = roleJSON(r)
		rows[i] = []string{r.Handle, r.RoleTitle(), strings.Join(r.Permissions, ", ")}
	}
	if cmd.json {
		return writeJSON(con, list)
	}
	if len(roles) == 0 {
		con.Infof("There are no roles yet. Define them in %s, or create one with skriveri:make:role.", cmd.cms.rolesPath())
		return nil
	}
	con.Table([]string{"Handle", "Title", "Permissions"}, rows)

	return nil
}

// permissionsCommand lists the valid permissions.
type permissionsCommand struct {
	cms  *CMS
	json bool
}

func (*permissionsCommand) Name() string { return "skriveri:permissions" }
func (*permissionsCommand) Description() string {
	return "List every permission a role in roles.yaml may have, for the current collections (--json for machine-readable output)"
}

func (cmd *permissionsCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON array of {permission, description}`)
}

func (cmd *permissionsCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *permissionsCommand) run(ctx context.Context, con *console.Console) error {
	perms, err := cmd.cms.Permissions(ctx)
	if err != nil {
		return err
	}
	list := make([]map[string]any, len(perms))
	rows := make([][]string, len(perms))
	for i, s := range perms {
		d := permissionDescription(s)
		list[i] = map[string]any{"permission": s, "description": d}
		rows[i] = []string{s, d}
	}
	if cmd.json {
		return writeJSON(con, list)
	}
	con.Table([]string{"Permission", "Allows"}, rows)

	return nil
}

// permissionDescription says what a valid permission allows.
func permissionDescription(s string) string {
	p, err := content.ParsePermission(s)
	if err != nil {
		return ""
	}
	if p.IsEntry() {
		which := "every collection's entries"
		if p.Collection != "" {
			which = "the " + p.Collection + " collection's entries"
		}
		switch p.Action {
		case content.ActionView:
			return "Read " + which
		case content.ActionCreate:
			return "Create draft entries in " + strings.TrimSuffix(which, "'s entries") + "; implies view"
		case content.ActionEdit:
			return "Change draft entries in " + strings.TrimSuffix(which, "'s entries") + "; implies view"
		case content.ActionDelete:
			return "Delete " + which + "; implies view"
		case content.ActionPublish:
			return "Publish and unpublish " + which + ", and change published ones, with create or edit; implies view"
		}
	}
	if p.IsTerm() {
		which := "every taxonomy's terms"
		if p.Taxonomy != "" {
			which = "the " + p.Taxonomy + " taxonomy's terms"
		}
		switch p.TermAction {
		case content.TermView:
			return "Read " + which + " and how many entries use each"
		case content.TermEdit:
			return "Create and change " + which + ", and rename and merge them in every entry; implies view"
		case content.TermDelete:
			return "Delete " + which + ", and remove them from every entry; implies view"
		}
	}
	if p.IsGlobals() {
		which := "every global set's values"
		if p.Global != "" {
			which = "the " + p.Global + " global set's values"
		}
		if p.GlobalAction == content.ActionEdit {
			return "Change " + which + "; implies view"
		}
		return "Read " + which
	}
	switch p.Name {
	case content.PermSuper:
		return "Everything"
	case content.PermViewAssets:
		return "List and look up assets"
	case content.PermUploadAssets:
		return "Upload assets; implies view assets"
	case content.PermDeleteAssets:
		return "Delete assets; implies view assets"
	case content.PermManageAssetFolders:
		return "Create and delete asset folders, and upload into new ones; implies view assets"
	case content.PermViewProblems:
		return "See what is wrong with the content (the dashboard's problems, content_problems)"
	}

	return ""
}

// makeRoleCommand creates or updates a role in roles.yaml.
type makeRoleCommand struct {
	cms         *CMS
	json        bool
	title       string
	permissions []string
	permSet     bool
}

func (*makeRoleCommand) Name() string { return "skriveri:make:role" }
func (*makeRoleCommand) Description() string {
	return "Create or update a role in roles.yaml, with a --title and a --permission for each permission (--json for machine-readable output)"
}

func (cmd *makeRoleCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print the role as a JSON object {handle, title, permissions}`)
	flags.StringVar(&cmd.title, "title", "", "The role's `title`; made from the handle for a new role, and kept for an existing one, when unset")
	flags.Func("permission", "A `permission`, such as \"edit blog entries\"; repeat it for more. Given, they replace an existing role's permissions; see skriveri:permissions", func(s string) error {
		cmd.permSet = true
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				cmd.permissions = append(cmd.permissions, p)
			}
		}
		return nil
	})
}

func (*makeRoleCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "handle", Description: "The role's handle, such as editor (required)"}}
}

func (cmd *makeRoleCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *makeRoleCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "handle", `skriveri:make:role editor --title=Editor --permission="edit blog entries"`); err != nil {
		return err
	}
	handle := con.Args[0]
	if !content.ValidHandle(handle) {
		return usageError("handle", "skriveri: the handle %q is invalid: %s", handle, content.HandleRule)
	}
	for _, s := range cmd.permissions {
		if _, err := content.ParsePermission(s); err != nil {
			valid, verr := cmd.cms.Permissions(ctx)
			if verr != nil {
				return verr
			}
			return usageError("permission", "skriveri: %q is not a permission: use one of %s", s, strings.Join(valid, ", "))
		}
	}
	existing, err := cmd.cms.Role(ctx, handle)
	if err != nil {
		return err
	}
	role := &content.Role{Handle: handle, Title: strings.TrimSpace(cmd.title), Permissions: cmd.permissions}
	if existing != nil {
		if role.Title == "" {
			role.Title = existing.Title
		}
		if !cmd.permSet {
			role.Permissions = existing.Permissions
		}
	} else if role.Title == "" {
		role.Title = titleize(handle)
	}
	if err := cmd.cms.SaveRole(ctx, role); err != nil {
		return err
	}
	saved, err := cmd.cms.Role(ctx, handle)
	if err != nil {
		return err
	}
	if saved == nil {
		saved = role
	}
	if cmd.json {
		return writeJSON(con, roleJSON(saved))
	}
	if existing != nil {
		con.Successf("Updated role %q in %s.", handle, cmd.cms.rolesPath())
	} else {
		con.Successf("Created role %q in %s.", handle, cmd.cms.rolesPath())
	}

	return nil
}
