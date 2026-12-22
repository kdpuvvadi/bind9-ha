package override

import (
	"errors"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func rr(s string) dns.RR {
	r, err := dns.NewRR(s)
	if err != nil {
		panic(err)
	}
	return r
}

func TestDecideRaisesShortTTL(t *testing.T) {
	ans := Answer{Records: []dns.RR{rr("www.google.com. 300 IN A 142.250.77.36"), rr("www.google.com. 7200 IN AAAA ::1")}, MinTTL: 300}
	d := Decide(ans, nil, 3600, true, false, 0)
	if d.Action != ActionWrite || d.State != StateOverride || d.Next != time.Hour {
		t.Fatalf("got %+v", d)
	}
	if d.Records[0].Header().Ttl != 3600 || d.Records[1].Header().Ttl != 7200 {
		t.Fatalf("TTLs: %d %d", d.Records[0].Header().Ttl, d.Records[1].Header().Ttl)
	}
	if ans.Records[0].Header().Ttl != 300 {
		t.Fatal("input records must not be modified")
	}
}

func TestDecidePassesThroughLongTTL(t *testing.T) {
	ans := Answer{Records: []dns.RR{rr("example.com. 7200 IN A 10.0.0.1")}, MinTTL: 7200}
	d := Decide(ans, nil, 3600, true, true, 0)
	if d.Action != ActionRemove || d.State != StatePassthrough || d.Next != 2*time.Hour {
		t.Fatalf("got %+v", d)
	}
}

func TestDecideNXDomain(t *testing.T) {
	d := Decide(Answer{NXDomain: true}, nil, 3600, true, true, 0)
	if d.Action != ActionRemove || d.Next != maxBackoff {
		t.Fatalf("got %+v", d)
	}
}

func TestDecideUpstreamFailure(t *testing.T) {
	boom := errors.New("timeout")
	if d := Decide(Answer{}, boom, 3600, true, true, 0); d.Action != ActionKeep || d.State != StateStale || d.Next != minBackoff {
		t.Fatalf("serve-stale keep: %+v", d)
	}
	if d := Decide(Answer{}, boom, 3600, false, true, 2); d.Action != ActionRemove || d.State != StateError || d.Next != 2*time.Minute {
		t.Fatalf("no serve-stale: %+v", d)
	}
	if d := Decide(Answer{}, boom, 3600, true, false, 0); d.Action != ActionRemove {
		t.Fatalf("nothing to keep: %+v", d)
	}
}

func TestBackoff(t *testing.T) {
	want := []time.Duration{30 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 5 * time.Minute, 5 * time.Minute}
	for i, w := range want {
		if got := Backoff(i); got != w {
			t.Errorf("Backoff(%d) = %v, want %v", i, got, w)
		}
	}
}
