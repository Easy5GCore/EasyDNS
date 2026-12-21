package configengine

import (
	"errors"
	"testing"
)

func TestReservedSecretsRefused(t *testing.T) {
	for _, c := range []string{"db_url «secret:logship.3.ssh_key»", "key: «secret:network.routing.ospf_key»"} {
		if err := checkPlaceholders(c); !errors.Is(err, ErrReservedSecret) {
			t.Fatalf("%q: got %v", c, err)
		}
	}
	if err := checkPlaceholders("x «secret:hss.config.password» y"); err != nil {
		t.Fatal(err)
	}
}
