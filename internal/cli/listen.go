package cli

import (
	"context"
	"errors"
	"fmt"

	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/service"
)

func init() {
	register("listen", "Answer questions in one game until you quit or hit a limit", listenCommand)
}

func listenCommand(ctx context.Context, args []string) error {
	flags := optionsFor("listen")
	if err := flags.parse(ctx, args); err != nil {
		return err
	}
	if flags.limit < 0 {
		return errors.New("use zero for unlimited calls or a positive limit")
	}
	r, err := model.LoadForListen(flags.models, flags.limit)
	if err != nil {
		return err
	}
	description, err := r.Describe(model.Hints)
	if err != nil {
		return err
	}
	lock, err := service.Claim(flags.profile)
	if err != nil {
		return err
	}
	defer lock.Close()
	out := output(ctx)
	fmt.Fprintln(out, out.paint("36", description))
	b, _, err := openBoard(ctx, flags.profile)
	if err != nil {
		return err
	}
	defer b.Close()
	if flags.game == "" {
		flags.game, err = flags.choose(ctx, "game", b.ListenGames())
		if err != nil {
			return err
		}
	}
	return b.Listen(ctx, flags.game, r, flags.limit, func(m string) { fmt.Fprintln(out, out.paint("32", m)) })
}
