package skriveri

import (
	"context"
	"errors"
	"flag"
	"fmt"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/schedule"

	"github.com/caskstack/skriveri/internal/copyscan"
)

func (c *CMS) registerPublication(app *laravel.Registrar) {
	app.Schedule(func(_ context.Context, s *schedule.Schedule) {
		s.Call("skriveri.publish-due", func(ctx context.Context) error {
			_, err := c.PublishDue(ctx)
			if err == ErrWorkingCopiesUnavailable {
				return nil
			}
			return err
		}).EveryMinute()
	})
}

type publishDueCommand struct {
	cms  *CMS
	json bool
}

func (*publishDueCommand) Name() string { return "skriveri:publish-due" }
func (*publishDueCommand) Description() string {
	return "Publish working copies whose scheduled time has arrived"
}
func (cmd *publishDueCommand) Flags(f *flag.FlagSet) {
	f.BoolVar(&cmd.json, "json", false, "Print a JSON object with the published count")
}
func (cmd *publishDueCommand) Run(ctx context.Context, con *console.Console) error {
	n, err := cmd.cms.PublishDue(ctx)
	if err != nil {
		var unreadable copyscan.Unreadable
		if errors.As(err, &unreadable) {
			err = &CommandError{
				Code:    codeFailed,
				Message: fmt.Sprintf("skriveri: published %d. %v", n, err),
				Details: map[string]any{"published": n},
			}
		}
		return cmd.cms.finish(ctx, con, cmd.json, err)
	}
	if cmd.json {
		return writeJSON(con, map[string]int{"published": n})
	}
	con.Successf("Published %s.", plural(n, "working copy", "working copies"))
	return nil
}
