package nlp

import (
	"context"
	"errors"
	"testing"
)

func TestParseDevice(t *testing.T) {
	cases := map[string]Device{"cpu": DeviceCPU, "CUDA": DeviceCUDA, " gpu ": DeviceCUDA}
	for in, want := range cases {
		got, err := ParseDevice(in)
		if err != nil || got != want {
			t.Fatalf("ParseDevice(%q) = %q, %v; ingin %q", in, got, err, want)
		}
	}
	if _, err := ParseDevice("tpu"); err == nil {
		t.Fatal("ParseDevice(tpu) seharusnya galat")
	}
}

func TestStubButuhGPU(t *testing.T) {
	if Available {
		t.Skip("build gpu")
	}
	_, err := New(context.Background(), Options{})
	if !errors.Is(err, ErrButuhBuildGPU) {
		t.Fatalf("ingin ErrButuhBuildGPU, dapat %v", err)
	}
}

func TestPreCut(t *testing.T) {
	s := "aéb" // é = 2 byte
	if got := PreCut(s, 2); got != "a" {
		t.Fatalf("PreCut memecah rune: %q", got)
	}
	if got := PreCut(s, 3); got != "aé" {
		t.Fatalf("%q", got)
	}
	if got := PreCut(s, 10); got != s {
		t.Fatalf("%q", got)
	}
}
