package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"unicode/utf8"

	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/report"
)

func init() {
	register("report", "companion report preview|show|file -id ID [-profile NAME]  Review or authorize a local checkout offline", func(_ context.Context, args []string) error {
		return manageReport(args, os.Stdin, os.Stdout)
	})
}

func manageReport(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || (args[0] != "preview" && args[0] != "show" && args[0] != "file") {
		return errors.New("choose report preview, show or file")
	}
	flags := flag.NewFlagSet("report", flag.ContinueOnError)
	name := flags.String("profile", "default", "saved player profile")
	id := flags.String("id", "", "local visit ID")
	remaining := flags.Int("remaining", report.DailyLimit, "remaining daily quota for this preview")
	if err := parseFlags(flags, args[1:]); err != nil {
		return err
	}
	p, err := profile.Load(*name)
	if err != nil {
		return err
	}
	var v report.Visit
	policy := report.Preview
	if args[0] == "preview" {
		raw, err := io.ReadAll(io.LimitReader(in, report.MaxBytes+1))
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err != nil || len(raw) > report.MaxBytes || !utf8.Valid(raw) || dec.Decode(&v) != nil || dec.Decode(new(any)) != io.EOF {
			return errors.New("provide one UTF-8 visit JSON object on stdin, up to 4 MiB")
		}
	} else {
		v, policy, err = report.Load(p, *id)
		if err != nil {
			return err
		}
	}
	plan, err := v.Build(*remaining)
	if err != nil {
		return err
	}
	switch args[0] {
	case "preview":
		if err := report.Save(p, *id, v, policy); err != nil {
			return err
		}
	case "file":
		if err := report.Approve(p, *id); err != nil {
			return err
		}
		policy = report.File
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(struct {
		Policy report.Policy `json:"local_policy"`
		Day    string        `json:"board_day,omitempty"`
		report.Plan
	}{policy, v.Day, plan})
}
