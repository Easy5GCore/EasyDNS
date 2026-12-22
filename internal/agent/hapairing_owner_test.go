package agent

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/hajoin"
)

func sessionCheck(t *testing.T, sess agentapi.HAPairSession, name string) *agentapi.HACheck {
	t.Helper()
	for i := range sess.Checks {
		if sess.Checks[i].Name == name {
			return &sess.Checks[i]
		}
	}
	t.Fatalf("no check %q in %+v", name, sess.Checks)
	return nil
}

// Pair formation refuses nodes with different owners: one owned and one
// not, or two different cores. Node b's owner reaches node a in the
// authenticated hello reply.
func TestHAPairingOwners(t *testing.T) {
	west := &hajoin.NodeOwner{InstanceID: "8d5e0c1a-0000-4000-8000-000000000001", Name: "core-west"}
	east := &hajoin.NodeOwner{InstanceID: "8d5e0c1a-0000-4000-8000-000000000002", Name: "core-east"}
	for name, c := range map[string]struct {
		a, b *hajoin.NodeOwner
		ok   bool
		says string
	}{
		"neither":       {nil, nil, true, "neither node"},
		"the same core": {west, &hajoin.NodeOwner{InstanceID: west.InstanceID, Name: "renamed"}, true, "both are managed by EasyOpen5GS core-west"},
		"only node b":   {nil, west, false, "the joining node is managed by EasyOpen5GS core-west"},
		"only node a":   {west, nil, false, "and the joining node is not: let that core claim"},
		"two cores":     {west, east, false, "one core must own both nodes"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newPairRig(t)
			r.bOwner = c.b
			o := r.offer()
			req := r.request(o.Code, r.fp)
			req.Owner = c.a
			rr := r.call(r.s.handleHASessionStart, http.MethodPost, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("session: %d %s", rr.Code, rr.Body)
			}
			var sess agentapi.HAPairSession
			_ = json.Unmarshal(rr.Body.Bytes(), &sess)
			ck := sessionCheck(t, sess, "Both nodes have the same owner")
			if ck.OK != c.ok || ck.Warning || !strings.Contains(ck.Detail, c.says) {
				t.Fatalf("check: %+v", ck)
			}
			if (c.b == nil) != (sess.Peer.Owner == nil) {
				t.Errorf("the peer's owner: %+v", sess.Peer.Owner)
			}
			confirm := r.call(r.s.handleHASessionConfirm, http.MethodPost, nil)
			if c.ok {
				if confirm.Code != http.StatusOK {
					t.Fatalf("confirm: %d %s", confirm.Code, confirm.Body)
				}
				r.wait()
				return
			}
			if confirm.Code != http.StatusConflict || !strings.Contains(confirm.Body.String(), "same owner") {
				t.Fatalf("confirm: %d %s", confirm.Code, confirm.Body)
			}
			if len(r.adopts) != 0 {
				t.Fatal("adopt ran")
			}
		})
	}
}

// own and peer need only the addresses: the ids, the hostnames and the
// WireGuard keys are filled here; what the caller gives must match.
func TestHAPairingFillsIdentities(t *testing.T) {
	host, _ := os.Hostname()
	r := newPairRig(t)
	o := r.offer()
	rr := r.call(r.s.handleHASessionStart, http.MethodPost, r.request(o.Code, r.fp))
	var sess agentapi.HAPairSession
	_ = json.Unmarshal(rr.Body.Bytes(), &sess)
	if rr.Code != http.StatusOK || sess.Own.ID != "a" || sess.Own.Hostname != host || sess.PeerID.ID != "b" ||
		sess.PeerID.Hostname != host || sess.PeerID.WireGuardKey != r.bPub || blocking(sess.Checks) != "" {
		t.Fatalf("filled: %d %+v %+v %s", rr.Code, sess.Own, sess.PeerID, blocking(sess.Checks))
	}

	// Given and matching: accepted.
	req := r.request(o.Code, r.fp)
	req.Own.ID, req.Own.Hostname, req.Peer.ID, req.Peer.Hostname, req.Peer.WireGuardKey = "a", host, "b", host, r.bPub
	if rr := r.call(r.s.handleHASessionStart, http.MethodPost, req); rr.Code != http.StatusOK {
		t.Fatalf("matching: %d %s", rr.Code, rr.Body)
	}
	if b := blocking(r.pairing().Session.Checks); b != "" {
		t.Fatalf("matching: %s", b)
	}

	// Given and wrong: refused (before the hello), or a failed check.
	for name, bad := range map[string]func(*agentapi.HAPairRequest){
		"own.id":                   func(q *agentapi.HAPairRequest) { q.Own.ID = "b" },
		"peer.id":                  func(q *agentapi.HAPairRequest) { q.Peer.ID = "a" },
		"own.hostname":             func(q *agentapi.HAPairRequest) { q.Own.Hostname = "not-" + host },
		"own.wireguard_public_key": func(q *agentapi.HAPairRequest) { q.Own.WireGuardKey = r.aPub },
	} {
		q := r.request(o.Code, r.fp)
		bad(&q)
		if rr := r.call(r.s.handleHASessionStart, http.MethodPost, q); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), name) {
			t.Errorf("%s: %d %s", name, rr.Code, rr.Body)
		}
	}
	for name, bad := range map[string]func(*agentapi.HAPairRequest){
		"The joining node's hostname":      func(q *agentapi.HAPairRequest) { q.Peer.Hostname = "not-" + host },
		"The joining node's WireGuard key": func(q *agentapi.HAPairRequest) { q.Peer.WireGuardKey = r.aPub },
	} {
		q := r.request(o.Code, r.fp)
		bad(&q)
		rr := r.call(r.s.handleHASessionStart, http.MethodPost, q)
		var sess agentapi.HAPairSession
		_ = json.Unmarshal(rr.Body.Bytes(), &sess)
		if rr.Code != http.StatusOK || sessionCheck(t, sess, name).OK {
			t.Errorf("%s: %d %s", name, rr.Code, rr.Body)
		}
	}
}
