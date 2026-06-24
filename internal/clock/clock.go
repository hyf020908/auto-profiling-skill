package clock

import "time"

type Anchor struct {
	Wall   time.Time
	MonoNS int64
}

func Now() (Anchor, error) {
	mono, err := monotonicNanos()
	return Anchor{Wall: time.Now(), MonoNS: mono}, err
}
