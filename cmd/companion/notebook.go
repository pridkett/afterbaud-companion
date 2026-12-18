package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/shift"
)

func init() {
	register("notebook", "Prepare, import, edit or export a character notebook", func(ctx context.Context, args []string) error {
		err := manageNotebook(args, os.Stdin)
		out := output(ctx)
		if err == nil && out.interactive {
			fmt.Fprintln(out, out.paint("1;32", map[string]string{
				"prepare": "Notebook ready.", "import": "Notebook imported.", "dial": "Persona updated.", "export": "Private Markdown exported.",
			}[args[0]]))
		}
		return err
	})
}

func manageNotebook(args []string, in io.Reader) error {
	if len(args) == 0 || !slices.Contains(children["notebook"], args[0]) {
		return errors.New("choose notebook prepare, import, export or dial")
	}
	flags := optionsFor("notebook " + args[0])
	if err := parseFlags(flags.FlagSet, args[1:]); err != nil {
		return err
	}
	p, err := profile.Load(flags.profile)
	if err != nil {
		return err
	}
	book, err := notebook.Open(p, flags.game, shift.CharacterKey(flags.galaxy, flags.character))
	if err != nil {
		return err
	}
	switch args[0] {
	case "prepare":
		_, err := book.Prepare()
		return err
	case "import":
		return book.Import(in)
	case "export":
		if flags.out == "" {
			return errors.New("provide a new filename with -out")
		}
		return book.Export(flags.out)
	default:
		return book.SetDial(flags.dial, flags.value, flags.reason)
	}
}
