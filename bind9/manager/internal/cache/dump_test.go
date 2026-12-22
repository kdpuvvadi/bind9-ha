package cache

import (
	"strings"
	"testing"
)

const sampleDump = `;
; Start view _default
;
;
; Cache dump of view '_default' (cache _default)
;
; using a 86400 second stale ttl
$DATE 20261222044312
; authanswer
www.google.com.		245	A	142.250.77.36
			245	A	142.250.77.37
; answer
example.org.		3500	IN AAAA	2606:2800:21f:cb07:6820:80da:af6b:8b2c
; stale
old.example.net.	0	A	10.1.1.1
nothere.example.com.	10	\-AAAA	;-$NXRRSET
;
; Address database dump
;
;	ns1.google.com. [v4 TTL 1] [v6 TTL 1] [v4 success] [v6 nxrrset]
www.google.com.	99	A	1.2.3.4
; Dump complete
`

func TestParseDump(t *testing.T) {
	all, more := ParseDump(strings.NewReader(sampleDump), "", 100)
	if more || len(all) != 5 {
		t.Fatalf("got %d entries (more=%v): %+v", len(all), more, all)
	}
	if all[1].Name != "www.google.com." || all[1].Data != "142.250.77.37" {
		t.Fatalf("continuation line: %+v", all[1])
	}
	if all[2].Type != "AAAA" || all[2].TTL != 3500 {
		t.Fatalf("class field: %+v", all[2])
	}
	if !all[3].Stale {
		t.Fatalf("stale marker: %+v", all[3])
	}
	if !all[4].Negative || all[4].Type != "AAAA" || all[4].Data != "$NXRRSET" {
		t.Fatalf("negative entry: %+v", all[4])
	}

	google, _ := ParseDump(strings.NewReader(sampleDump), "GOOGLE.com.", 100)
	if len(google) != 2 {
		t.Fatalf("filter: %+v", google)
	}
	limited, more := ParseDump(strings.NewReader(sampleDump), "", 2)
	if len(limited) != 2 || !more {
		t.Fatalf("limit: %d %v", len(limited), more)
	}
}
