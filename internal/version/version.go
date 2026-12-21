// Package version holds build metadata injected with -ldflags.
package version

// Set at build time:
//
//	-ldflags "-X github.com/Easy5GCore/EasyDNS/internal/version.Version=v0.1.0
//	          -X github.com/Easy5GCore/EasyDNS/internal/version.Commit=abc123"
var (
	Version = "dev"
	Commit  = "unknown"
)
