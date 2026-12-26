package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Easy5GCore/EasyDNS/internal/auth"
)

func TestLiveTopicsHaveOperations(t *testing.T) {
	for _, tp := range liveTopics {
		if _, ok := operationAuth[tp.OpID]; !ok {
			t.Errorf("%s: no operation %s", tp.Topic, tp.OpID)
		}
		if tp.Period <= 0 || tp.Period > 5e9 {
			t.Errorf("%s: period %v must be within 5 s", tp.Topic, tp.Period)
		}
	}
}

func TestStatusTopicNeedsTheEndpointsPermission(t *testing.T) {
	viewer := &auth.Principal{Permissions: map[auth.Permission]bool{auth.PermServicesRead: true}}
	if !topicAllowed(viewer, "status:services") {
		t.Error("services.read must reach status:services")
	}
	if topicAllowed(viewer, "status:ha") {
		t.Error("status:ha needs ha.read")
	}
	if topicAllowed(viewer, "status:nope") || topicAllowed(nil, "status:services") {
		t.Error("unknown topic or no principal must be denied")
	}
}

func TestLocalGETRunsInProcessAndOutsidersAreNotInternal(t *testing.T) {
	s := NewServer(Deps{})
	h := s.Handler()
	v, err := s.localGET(context.Background(), "/ha/role")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(v); !strings.Contains(string(b), `"paired"`) {
		t.Fatalf("body: %s", b)
	}
	// A request from outside carries no internal context: no principal.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ha/status", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("outside request: %d", rec.Code)
	}
}
