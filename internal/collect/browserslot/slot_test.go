package browserslot

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTwoSlotsAndCancellation(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	a, e := Acquire(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer a()
	b, e := Acquire(ctx)
	if e != nil {
		t.Fatal(e)
	}
	full, cancel := context.WithTimeout(ctx, 40*time.Millisecond)
	defer cancel()
	if accidental, e := Acquire(full); !errors.Is(e, context.DeadlineExceeded) {
		if accidental != nil {
			accidental()
		}
		b()
		t.Fatalf("slot ketiga: %v", e)
	}
	b()
	c, e := Acquire(ctx)
	if e != nil {
		t.Fatal(e)
	}
	c()
}
