package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"

	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/profile"
)

func init() {
	register("notebook", "companion notebook prepare|import|export|dial -game ID -character NAME [-profile NAME]  Manage private notes", func(_ context.Context, args []string) error {
		return manageNotebook(args, os.Stdin)
	})
}

func manageNotebook(args []string, in io.Reader) error {
	if len(args) == 0 {
		return errors.New("choose notebook prepare, import, export or dial")
	}
	flags := flag.NewFlagSet("notebook", flag.ContinueOnError)
	name := flags.String("profile", "default", "saved player profile")
	game := flags.String("game", "", "enabled installation ID")
	character := flags.String("character", "", "exact in-game character name")
	var path, dial, reason string
	var value int
	switch args[0] {
	case "prepare", "import":
	case "export":
		flags.StringVar(&path, "out", "", "new private Markdown file")
	case "dial":
		flags.StringVar(&dial, "dial", "", "aggression, risk, greed, loyalty or chattiness")
		flags.IntVar(&value, "value", 0, "new value from 1 to 10")
		flags.StringVar(&reason, "reason", "", "reason for changing this dial")
	default:
		return errors.New("choose notebook prepare, import, export or dial")
	}
	if err := parseFlags(flags, args[1:]); err != nil {
		return err
	}
	p, err := profile.Load(*name)
	if err != nil {
		return err
	}
	book, err := notebook.Open(p, *game, *character)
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
		if path == "" {
			return errors.New("provide a new filename with -out")
		}
		return book.Export(path)
	default:
		return book.SetDial(dial, value, reason)
	}
}
