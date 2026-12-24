package main

import (
	"runtime/debug"

	"github.com/brotherlogic/gramophile/selfupdate"
)

// Version is set at build time via -ldflags "-X main.Version=...".
var Version = "dev"

var readBuildInfo = debug.ReadBuildInfo

func resolveVersion() string {
	return selfupdate.ResolveVersion(Version, readBuildInfo)
}
