// Command kubectl-wild is a kubectl plugin that matches resource names by pattern.
package main

import (
	"os"
	"runtime/debug"

	"github.com/alex-vee-sh/kube-wild/internal/wild"
)

// Set at build time with -ldflags "-X main.version=v1.2.3 -X main.commit=... -X main.date=...".
var (
	version = ""
	commit  = ""
	date    = ""
)

func versionText() string {
	v := version
	if v == "" {
		v = "dev"
		// "go install" records the module version
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
			v = info.Main.Version
		}
	}
	switch {
	case commit != "" && date != "":
		return v + " (" + commit + ", " + date + ")"
	case commit != "":
		return v + " (" + commit + ")"
	}
	return v
}

func main() {
	os.Exit(wild.Run(os.Args[1:], versionText()))
}
