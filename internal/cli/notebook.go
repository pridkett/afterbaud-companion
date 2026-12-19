package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"

	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/shift"
)

func init() {
	register("notebook", "Prepare, import, edit or export a character notebook", func(ctx context.Context, args []string) error {
		err := manageNotebook(ctx, args, os.Stdin)
		out := output(ctx)
		if err == nil && out.interactive && args[0] != "persona" {
			fmt.Fprintln(out, out.paint("1;32", map[string]string{
				"prepare": "Notebook ready.", "import": "Notebook imported.", "dial": "Persona updated.", "export": "Private Markdown exported.",
			}[args[0]]))
		}
		return err
	})
}

func manageNotebook(ctx context.Context, args []string, in io.Reader) error {
	if len(args) == 0 || !slices.Contains(children["notebook"], args[0]) {
		return errors.New("choose notebook prepare, persona, import, export or dial")
	}
	flags := optionsFor("notebook " + args[0])
	if err := flags.parse(ctx, args[1:]); err != nil {
		return err
	}
	p, err := flags.loadPlayer(ctx)
	if err != nil {
		return err
	}
	book, err := notebook.Open(p, flags.game, shift.CharacterKey(flags.galaxy, flags.character))
	if err != nil {
		return err
	}
	switch args[0] {
	case "persona":
		var emptyPath bool
		flags.Visit(func(f *flag.Flag) {
			if (f.Name == "from" || f.Name == "out") && f.Value.String() == "" {
				emptyPath = true
			}
		})
		if emptyPath {
			return errors.New("provide a filename with --from or --out")
		}
		if flags.from != "" && flags.out != "" {
			return errors.New("choose either --from or --out")
		}
		if flags.from == "" && flags.reason != "" {
			return errors.New("--reason requires --from")
		}
		if flags.from != "" {
			if flags.from != "-" {
				f, err := os.Open(flags.from)
				if err != nil {
					return err
				}
				defer f.Close()
				in = f
			}
			if err := book.ApplyProfile(in, flags.reason); err != nil {
				return err
			}
		}
		notes, err := book.Prepare()
		if err != nil {
			return err
		}
		if flags.out != "" {
			return notes.Character.ExportProfile(flags.out)
		}
		return notes.Character.WriteProfile(output(ctx))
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
