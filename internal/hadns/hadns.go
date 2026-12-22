// Package hadns renders the DNS configuration (BIND) on the standby node of
// an EasyDNS high-availability pair from the replicated database: the same
// plan the active node deployed, with this node's own listeners, its
// secondaries of the active's signed and dynamic zones over the pair link,
// and the serials of the replicated deploy state. It is called by easydns-api
// -ha-render-standby (easydns-ha-render.service) and must not write to the
// database (it is a read-only replica).
package hadns

import (
	"context"
	"database/sql"
	"log/slog"

	"github.com/Easy5GCore/EasyCore-HA/hanode"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/hapeer"
	_ "github.com/Easy5GCore/EasyDNS/internal/haprod" // the HA module's EasyDNS names
	"github.com/Easy5GCore/EasyDNS/internal/secretstore"
)

// Deps are what a standby render uses.
type Deps struct {
	// DB is the read-only replica of the pair's database.
	DB *sql.DB
	// Secrets is the secret store (with the key-encryption key): TSIG and
	// DNSSEC material is decrypted here and handed to the agent only.
	Secrets *secretstore.Store
	// Agent writes the files and runs BIND's checks and rndc as root.
	Agent *agentapi.Client
	// Log is the render's logger (never log a key or a secret).
	Log *slog.Logger
	// Node is this node's identity (node.yaml).
	Node hanode.Node
	// Request is the active node's request (zero for a timer run).
	Request hapeer.RenderRequest
	// Active reports whether this node became active meanwhile (the render
	// then stops: the active node's files come from deployments).
	Active func() bool
}

// Report is what a render did.
type Report struct {
	// Lines say what was done, one per step (no secret).
	Lines []string
	// Zones are the zones the standby serves now, with their serials.
	Zones []hapeer.ZoneSerial
}

// RenderStandby renders BIND's configuration for the standby. The BIND part
// is not wired yet: it reports so and changes nothing.
func RenderStandby(_ context.Context, d Deps) (*Report, error) {
	_ = d
	return &Report{Lines: []string{"DNS: the standby's BIND rendering is not wired yet; named keeps its current files"}, Zones: []hapeer.ZoneSerial{}}, nil
}
