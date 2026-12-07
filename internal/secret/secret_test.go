package secret

import (
	"context"
	"testing"
)

func TestSecret(t *testing.T) {
	UseMemoryBackend()
	ctx := context.Background()
	if _, ok, err := Get(ctx, "c1"); ok || err != nil {
		t.Fatalf("empty get: %v %v", ok, err)
	}
	if err := Set(ctx, "c1", "p@ss"); err != nil {
		t.Fatal(err)
	}
	if pw, ok, err := Get(ctx, "c1"); pw != "p@ss" || !ok || err != nil {
		t.Fatalf("get = %q %v %v", pw, ok, err)
	}
	if err := Delete(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if err := Delete(ctx, "c1"); err != nil {
		t.Fatalf("delete twice: %v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := Set(cctx, "c1", "x"); err == nil {
		t.Error("canceled ctx should fail")
	}
}
