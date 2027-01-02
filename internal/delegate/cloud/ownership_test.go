package cloud

import (
	"github.com/shakestzd/wipnote/core/claimledger"
	"os"
	"testing"
)

func TestCloudCloseClaims(t *testing.T) {
	for _, dead := range []bool{false, true} {
		svc, r := newService(t, newEnv(t, ""))
		var closed string
		svc.Deps.CloseClaims = func(sid string, outcome claimledger.Outcome) { closed = sid + "/" + string(outcome) }
		want := r.ID + "/released"
		if dead {
			if err := svc.own(r.ID, true); err != nil {
				t.Fatal(err)
			}
			host, err := os.Hostname()
			if err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, svc.ownerFile(r.ID), `{"process":"1999999999@1","host":"`+host+`","one_shot":true}`)
			if _, err := svc.releaseDead(r); err != nil {
				t.Fatal(err)
			}
			want = r.ID + "/expired"
		} else if err := svc.end(r.ID, 0); err != nil {
			t.Fatal(err)
		}
		if closed != want {
			t.Errorf("closed %q want %q", closed, want)
		}
	}
}
