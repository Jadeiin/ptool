package version

import (
	"strings"

	"github.com/sagan/ptool/internal/constants"
)

var (
	VersionSuffix = "" // e.g. DEV
	VersionTag    = "v0.2.0"
	Version       = ""
	Commit        = constants.NONE
	Date          = "unknown"
)

func init() {
	if Version == "" {
		if VersionSuffix == "" {
			Version = VersionTag
		} else {
			Version = VersionTag + "-" + VersionSuffix
		}
	} else if !strings.HasPrefix(Version, "v") {
		Version = "v" + Version
	}
}
