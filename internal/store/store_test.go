package store

import (
	"testing"
	"time"
)

func TestChunkOverlap(t *testing.T) {
	base := time.Unix(100, 0)
	c := Chunk{StartUnixNS: base.UnixNano(), EndUnixNS: base.Add(time.Minute).UnixNano()}
	if !c.Overlaps(base.Add(30*time.Second), base.Add(2*time.Minute)) {
		t.Fatal("expected overlap")
	}
	if c.Overlaps(base.Add(time.Minute), base.Add(2*time.Minute)) {
		t.Fatal("touching boundary is not overlap")
	}
}
