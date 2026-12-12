package media

import (
	"testing"
	"time"
)

func TestCalibrationBeatDuration(t *testing.T) {
	if got := beatDuration(beat); got != 624*time.Millisecond {
		t.Fatalf("one calibration beat lasts %v", got)
	}
	if beatDuration(beat[:len(beat)-1]) != 0 {
		t.Fatal("a truncated frame must not start a calibration timer")
	}
}
