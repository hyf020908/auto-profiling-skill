package profile

import (
	"strings"
	"testing"
)

func TestParsePerfScript(t *testing.T) {
	input := `worker 42/42 [003] 123.456789012: cycles:
        7f00 leaf+0x1 (/app/bin)
        7f01 caller+0x2 (/app/bin)

`
	samples, err := ParsePerfScript(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 1 {
		t.Fatalf("got %d samples", len(samples))
	}
	if got := strings.Join(samples[0].Frames, ";"); got != "caller;leaf" {
		t.Fatalf("frames: %s", got)
	}
	if samples[0].MonoNS != 123456789012 {
		t.Fatalf("timestamp: %d", samples[0].MonoNS)
	}
}

func TestStatsAndDeltas(t *testing.T) {
	target, baseline := newStats(), newStats()
	for i := 0; i < 8; i++ {
		target.add(Sample{Process: "app", PID: 1, Frames: []string{"main", "hot"}})
	}
	for i := 0; i < 2; i++ {
		target.add(Sample{Process: "app", PID: 1, Frames: []string{"main", "cold"}})
	}
	for i := 0; i < 10; i++ {
		baseline.add(Sample{Process: "app", PID: 1, Frames: []string{"main", "cold"}})
	}
	deltas := rankedDeltas(target, baseline, 3)
	if len(deltas) == 0 || deltas[0].Name != "hot" {
		t.Fatalf("unexpected deltas: %#v", deltas)
	}
}
