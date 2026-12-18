package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"afterbaud-companion/internal/deck"
	"afterbaud-companion/internal/link"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(ctx context.Context, args []string) error {
	cmd := "demo"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "demo":
		flags := flag.NewFlagSet("demo", flag.ContinueOnError)
		graphics := flags.Bool("kitty", false, "use Kitty graphics for the banner")
		if err := flags.Parse(args); err != nil {
			return err
		}
		return deck.Run(*graphics)
	case "scan", "listen":
		flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
		limit := flags.Int("limit", 10, "maximum model calls in this run")
		if err := flags.Parse(args); err != nil {
			return err
		}
		endpoint := os.Getenv("AFTERBAUD_MCP_URL")
		if endpoint == "" {
			return errors.New("set AFTERBAUD_MCP_URL to your board's /mcp endpoint")
		}
		initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		b, err := link.Connect(initCtx, endpoint, os.Getenv("AFTERBAUD_MCP_TOKEN"))
		if err != nil {
			return err
		}
		defer b.Close()
		if cmd == "scan" {
			for _, row := range b.Catalog() {
				fmt.Println(strings.Map(func(r rune) rune {
					if r < 32 || r > 126 {
						return '?'
					}
					return r
				}, row))
			}
			return nil
		}
		model := link.Model{URL: os.Getenv("COMPANION_MODEL_URL"), Name: os.Getenv("COMPANION_MODEL"), Key: os.Getenv("COMPANION_MODEL_KEY")}
		return b.Listen(ctx, model, *limit, func(m string) { fmt.Println(m) })
	default:
		fmt.Println("companion demo [-kitty]    Offline terminal study (default)\ncompanion scan             List board grants and tools\ncompanion listen [-limit 10]  Answer private Exultimate questions")
		if cmd != "help" && cmd != "-h" && cmd != "--help" {
			return errors.New("unknown command")
		}
		return nil
	}
}
