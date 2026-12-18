package main

import "afterbaud-companion/internal/cli"

var version = "dev"
var revision = "unknown"

func main() {
	cli.Main(version, revision)
}
