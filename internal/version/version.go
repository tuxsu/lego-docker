package version

import (
	"fmt"
	"runtime"
)

var Version = "dev"
var Commit = "unknown"
var BuildDate = "unknown"
var LegoVersion = "unknown"

func String() string {
	return fmt.Sprintf("lego-manager %s\ncommit: %s\nbuilt: %s\nlego: %s\ngo: %s", Version, Commit, BuildDate, LegoVersion, runtime.Version())
}
