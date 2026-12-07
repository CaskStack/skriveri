package skriveri

import (
	"context"
	"errors"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Who acts, and what they may do. Users are the application's: Skriveri
// never stores them. [Config.User] says who the control panel's user is,
// and the panel puts them in each request's context as the actor, so the
// service layer knows who made a change (revisions record it). Whether
// the actor may make it is for the installed [Authorizer] extensions to
// decide; without one, every call is allowed.

// User is the control panel's current user, as [Config.User] describes
// them.
type User struct {
	// ID identifies the user, such as their primary key as text.
	ID string
	// Name is the user's name, shown in the control panel. Optional.
	Name string
	// Email is the user's email address, shown in the control panel.
	// Optional.
	Email string
}

// Actor is who a call to the service layer acts for, such as a control
// panel user. It has [User]'s fields, so skriveri.Actor(user) converts
// one.
type Actor User

// actorKey is the context key of the actor.
type actorKey struct{}

// WithActor returns a copy of ctx in which the service layer acts for a:
// revisions record a as the author of every change made with it, and an
// [Authorizer] may limit what a may do.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorFrom returns the actor ctx carries, and whether it carries one.
func ActorFrom(ctx context.Context) (Actor, bool) {
	if ctx == nil {
		return Actor{}, false
	}
	a, ok := ctx.Value(actorKey{}).(Actor)

	return a, ok
}

// ForbiddenError is returned by the service layer for a call that its
// context may not make. It names the permission that is missing; its
// code is "forbidden".
type ForbiddenError = content.ForbiddenError

// allowEntries checks that ctx may take an action on a collection's
// entries.
func (c *CMS) allowEntries(ctx context.Context, action content.EntryAction, collection string) error {
	return c.Authorize(ctx, EntryAbility(action, collection))
}

// allowTerms checks that ctx may take an action on a taxonomy's terms.
func (c *CMS) allowTerms(ctx context.Context, action content.TermAction, taxonomy string) error {
	return c.Authorize(ctx, TermAbility(action, taxonomy))
}

// allowGlobals checks that ctx may take an action (view or edit) on a
// global set's values.
func (c *CMS) allowGlobals(ctx context.Context, action content.EntryAction, set string) error {
	return c.Authorize(ctx, GlobalAbility(action, set))
}

// allowAssets checks that ctx may take an action (view, upload, or
// delete) on assets.
func (c *CMS) allowAssets(ctx context.Context, action string) error {
	return c.Authorize(ctx, Ability{Action: action, Kind: AbilityAssets})
}

// allowAssetFolders checks that ctx may manage asset folders.
func (c *CMS) allowAssetFolders(ctx context.Context) error {
	return c.Authorize(ctx, Ability{Action: "manage", Kind: AbilityAssetFolders})
}

// problemsAllowed reports whether ctx may see the content's problems.
func (c *CMS) problemsAllowed(ctx context.Context) bool {
	return c.Can(ctx, Ability{Action: "view", Kind: AbilityProblems})
}

// allowSave checks that ctx may save e: create (a new entry) or edit (an
// existing one) on its collection, and publish as well when the entry is
// published before or after the save (a new entry without a status is
// published, as storage treats it); and that it may work in the entry's
// site.
func (c *CMS) allowSave(ctx context.Context, e *content.Entry) error {
	if e == nil {
		return nil
	}
	collection := e.Collection
	action := content.ActionCreate
	published := e.Status == "" || e.Status == content.StatusPublished
	var existing *content.Entry
	if e.ID != "" && content.ValidID(e.ID) {
		s, err := c.Store()
		if err != nil {
			return err
		}
		found, err := s.Entries().Find(ctx, e.ID)
		switch {
		case err == nil:
			existing = found
			action = content.ActionEdit
			collection = existing.Collection
			published = published || existing.Status == "" || existing.Status == content.StatusPublished
		case !errors.Is(err, storage.ErrNotFound):
			return err
		}
	}
	if err := c.allowEntries(ctx, action, collection); err != nil {
		return err
	}
	if existing != nil {
		if err := c.checkSite(ctx, existing.Site); err != nil {
			return err
		}
	} else if _, err := c.scopeSite(ctx, e.Site); err != nil {
		// A site that does not exist is the save's validation error; one
		// the context may not work in is a refusal now.
		var ferr *ForbiddenError
		if errors.As(err, &ferr) {
			return err
		}
	}
	if published {
		return c.allowEntries(ctx, content.ActionPublish, collection)
	}

	return nil
}
