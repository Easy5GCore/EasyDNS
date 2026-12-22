package agent

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/dnsplan"
)

// The HA pair's BIND operations: a promoted node reads its standby copies
// of the zones only one node may write (signed and dynamic zones) before it
// serves them as their primary, and a standby node has named transfer its
// secondaries again after it took the standby role. The copy's path is
// derived here from the zone's name (dnsplan.StandbyDir): the caller names
// no file, and the directory is not on the agent's file allow-list.

var reLoadedSerial = regexp.MustCompile(`loaded serial (\d+)`)

// standbyCopyPath is a zone's standby copy: StandbyDir/db.<zone>[.<view>]
// ("root" for the root zone), as dnsplan names it.
func standbyCopyPath(zone, view string) string {
	n := zone
	if zone == "." {
		n = "root"
	}
	if view != "" {
		n += "." + view
	}
	return dnsplan.StandbyDir + "/db." + n
}

func checkZoneRef(ref agentapi.BindZoneRef) error {
	if !reBindZone.MatchString(ref.Zone) {
		return fmt.Errorf("zone %q: bad name: %w", ref.Zone, errInvalid)
	}
	if ref.View != "" && !reBindView.MatchString(ref.View) {
		return fmt.Errorf("view %q: bad name: %w", ref.View, errInvalid)
	}
	return nil
}

func zoneRefArgs(ref agentapi.BindZoneRef) []string {
	a := []string{ref.Zone}
	if ref.View != "" {
		a = append(a, "IN", ref.View)
	}
	return a
}

// seedStandbyCopy makes a zone's standby copy from this node's own primary
// data (a demotion: named still serves the zone as a primary): its zone
// file, or its signed copy, with the journal, converted to the raw format
// named keeps secondaries in. The copy's old journal goes (it belongs to
// the old copy). It says what it did; a seed that can't be made leaves the
// old copy (named transfers the zone from the active node either way).
func (b *bindOps) seedStandbyCopy(ctx context.Context, sd agentapi.BindSeed, gid int) string {
	src, format := sd.From, "text"
	if sd.Signed {
		src, format = sd.From+".signed", "raw"
	}
	dst := standbyCopyPath(sd.Zone, sd.View)
	what := "seed " + dst + " from " + src
	if _, err := os.Stat(b.host(src)); err != nil {
		return what + ": skipped (" + src + " does not exist)"
	}
	tmp := b.host(dst + ".seed")
	_ = os.Remove(tmp)
	defer func() { _ = os.Remove(tmp) }()
	if o, err := b.run(ctx, "named-compilezone", "-j", "-f", format, "-F", "raw", "-i", "none", "-k", "ignore", "-n", "ignore",
		"-o", tmp, sd.Zone, b.host(src)); err != nil {
		msg := strings.TrimSpace(RedactLogLine(o))
		if msg == "" {
			msg = err.Error()
		}
		return what + ": failed: " + firstLines(msg, 2)
	}
	c, err := os.ReadFile(tmp)
	if err == nil {
		err = b.atomicWrite(dst, c, 0o644, 0, gid)
	}
	if err != nil {
		return what + ": failed: " + err.Error()
	}
	if err := os.Remove(b.host(dst + ".jnl")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return what + ": done, but its old journal stays: " + err.Error()
	}
	return what
}

// ZoneCopy returns this standby node's copy of a zone as text: named
// writes the zone's journal into its file first (rndc sync -clean), then
// named-compilezone converts the file (raw, as named writes secondaries,
// else text) to fully qualified text. No copy: Exists false.
func (b *bindOps) ZoneCopy(ctx context.Context, ref agentapi.BindZoneRef) (*agentapi.BindZoneCopy, error) {
	if err := checkZoneRef(ref); err != nil {
		return nil, err
	}
	out := &agentapi.BindZoneCopy{Zone: ref.Zone, View: ref.View}
	src := b.host(standbyCopyPath(ref.Zone, ref.View))
	if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return out, nil
	} else if err != nil {
		return nil, err
	}
	if o, err := b.run(ctx, append([]string{"rndc", "sync", "-clean"}, zoneRefArgs(ref)...)...); err != nil {
		msg := strings.TrimSpace(RedactLogLine(o))
		if msg == "" {
			msg = err.Error()
		}
		out.Note = "rndc sync: " + firstLines(msg, 2)
	}
	base := b.host(b.stageBase)
	if err := os.MkdirAll(base, 0o700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(base, "zonecopy-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	dst := filepath.Join(dir, "zone.txt")
	var last string
	for _, format := range []string{"raw", "text"} {
		_ = os.Remove(dst)
		o, err := b.run(ctx, "named-compilezone", "-f", format, "-F", "text", "-s", "full", "-i", "none", "-k", "ignore", "-n", "ignore",
			"-o", dst, ref.Zone, src)
		if err != nil {
			last = strings.TrimSpace(RedactLogLine(o))
			if last == "" {
				last = err.Error()
			}
			continue
		}
		text, err := os.ReadFile(dst)
		if err != nil {
			return nil, err
		}
		serial, ok := copySerial(o, string(text))
		if !ok {
			return nil, fmt.Errorf("the copy of zone %s has no SOA serial", ref.Zone)
		}
		out.Exists, out.Serial, out.Text = true, serial, string(text)
		return out, nil
	}
	return nil, fmt.Errorf("the copy of zone %s can't be read: %s", ref.Zone, firstLines(last, 3))
}

// copySerial is the serial named-compilezone reports ("loaded serial N"),
// else the first SOA record's in the text.
func copySerial(msg, text string) (uint32, bool) {
	if m := reLoadedSerial.FindStringSubmatch(msg); m != nil {
		if n, err := strconv.ParseUint(m[1], 10, 32); err == nil {
			return uint32(n), true
		}
	}
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		// owner ttl class SOA mname rname serial ...
		for i := 0; i+3 < len(f); i++ {
			if strings.EqualFold(f[i], "SOA") {
				if n, err := strconv.ParseUint(f[i+3], 10, 32); err == nil {
					return uint32(n), true
				}
			}
		}
	}
	return 0, false
}

// Retransfer has named transfer each zone again (rndc retransfer); a
// failure is reported per zone.
func (b *bindOps) Retransfer(ctx context.Context, req agentapi.BindRetransferRequest) (*agentapi.BindRetransferResponse, error) {
	for _, ref := range req.Zones {
		if err := checkZoneRef(ref); err != nil {
			return nil, err
		}
	}
	out := &agentapi.BindRetransferResponse{Zones: []agentapi.BindRetransferResult{}}
	for _, ref := range req.Zones {
		r := agentapi.BindRetransferResult{Zone: ref.Zone, View: ref.View, OK: true}
		if o, err := b.run(ctx, append([]string{"rndc", "retransfer"}, zoneRefArgs(ref)...)...); err != nil {
			msg := strings.TrimSpace(RedactLogLine(o))
			if msg == "" {
				msg = err.Error()
			}
			r.OK, r.Error = false, firstLines(msg, 2)
		}
		out.Zones = append(out.Zones, r)
	}
	return out, nil
}
