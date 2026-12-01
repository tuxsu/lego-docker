package version

import (
	"fmt"
	"runtime"
	"runtime/debug"
)

var Version = "v1.0.0"
var Commit = "unknown"
var BuildDate = "unknown"
var LegoVersion = "unknown"

func init() {
	if info, ok := debug.ReadBuildInfo(); ok {
		Commit, BuildDate = resolveBuildMetadata(Commit, BuildDate, info.Settings)
	}
}

func resolveBuildMetadata(commit, buildDate string, settings []debug.BuildSetting) (string, string) {
	for _, setting := range settings {
		switch setting.Key {
		case "vcs.revision":
			if commit == "unknown" {
				commit = setting.Value
			}
		case "vcs.time":
			if buildDate == "unknown" {
				buildDate = setting.Value
			}
		}
	}
	return commit, buildDate
}

func String() string {
	return fmt.Sprintf("lego-manager %s\ncommit: %s\nbuilt: %s\nlego: %s\ngo: %s", Version, Commit, BuildDate, LegoVersion, runtime.Version())
}
