package voiceio

import (
	"errors"
	"testing"
)

func TestErrorIdentity(t *testing.T) {
	errs := []error{ErrNotStandalone, ErrPermission, ErrNoDevice, ErrClosed}
	for i, a := range errs {
		if a == nil || a.Error() == "" {
			t.Fatalf("error %d empty", i)
		}
		for j, b := range errs {
			if i != j && errors.Is(a, b) {
				t.Fatalf("errors %d and %d unexpectedly match", i, j)
			}
		}
	}
}

func TestStreamOptionsDefaultsStruct(t *testing.T) {
	opts := StreamOptions{
		EnableCapture:  true,
		EnablePlayback: true,
		CaptureRate:    16000,
		FrameSamples:   512,
		EnableAEC:      true,
	}
	if !opts.EnableAEC || opts.CaptureRate != 16000 || opts.FrameSamples != 512 {
		t.Fatalf("unexpected opts: %+v", opts)
	}
}
