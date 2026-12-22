package hapeer

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

// RoleFile records what named on this node of a pair was last made to
// serve (bind-role.json): the active node's view (its deployments and a
// promotion write it) or the standby's (the standby render writes it). The
// HA controller reads it to tell whether named matches the node's role;
// the API reads it at start to know whether this node still has to take
// the active role over. Tests point it elsewhere.
var RoleFile = filepath.Join(Dir, "bind-role.json")

// BindRole is the content of RoleFile.
type BindRole struct {
	// Role is dnsplan.NodeActive or dnsplan.NodeStandby: the view named
	// serves.
	Role string `json:"role"`
	// Version is the DNS version rendered (0: none was deployed yet).
	Version uint64 `json:"version"`
	// At is when named was made to serve it.
	At time.Time `json:"at"`
	// Error is the last attempt's failure ("" once one succeeded): named
	// keeps serving Role.
	Error string `json:"error,omitempty"`
}

// ReadBindRole reads the role file (ok false: no role was rendered yet).
func ReadBindRole(path string) (BindRole, bool, error) {
	var r BindRole
	ok, err := readJSON(path, &r)
	return r, ok, err
}

// WriteBindRole replaces the role file.
func WriteBindRole(path string, r BindRole) error { return writeJSON(path, r) }

// RemoveBindRole removes the role file (a single node has none).
func RemoveBindRole(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
