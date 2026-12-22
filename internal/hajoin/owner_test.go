package hajoin

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// Node b's owner travels in the authenticated hello reply: a changed owner
// fails node a's check of the reply.
func TestHelloReplyCarriesTheOwner(t *testing.T) {
	o := offer(t)
	s := sender(t, o.Code, fpB)
	b := nodeB
	b.Owner = &NodeOwner{InstanceID: "core-1", Name: "core-west"}
	h := s.Hello(nodeA, t0)
	r, err := o.AcceptHello(h, b, t0.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CheckReply(h, r); err != nil || r.Node.Owner == nil || r.Node.Owner.InstanceID != "core-1" {
		t.Fatalf("reply: %+v %v", r.Node.Owner, err)
	}
	r.Node.Owner = nil
	if err := s.CheckReply(h, r); !errors.Is(err, ErrBadProof) {
		t.Fatalf("a reply without its owner: %v", err)
	}
}

func TestCheckOwners(t *testing.T) {
	west := &NodeOwner{InstanceID: "core-1", Name: "core-west"}
	east := &NodeOwner{InstanceID: "core-2"}
	for _, c := range []struct {
		a, b *NodeOwner
		want string
	}{
		{nil, nil, ""},
		{west, &NodeOwner{InstanceID: "core-1"}, ""},
		{nil, west, "the joining node is managed by EasyOpen5GS core-west (core-1) and this node is not"},
		{west, nil, "this node is managed by EasyOpen5GS core-west (core-1) and the joining node is not"},
		{west, east, "the joining node by EasyOpen5GS core-2: one core must own both nodes"},
	} {
		err := CheckOwners(c.a, c.b)
		if (c.want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v %v: %v", c.a, c.b, err)
		}
	}
}
