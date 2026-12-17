package main

import (
	"errors"
	"flag"
	"strings"
	"testing"
)

func TestDemoReportsInvalidInvocation(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("SHOP_HOST_PORT", "8080")
	t.Setenv("PROVIDER_HOST_PORT", "8081")
	if err := run([]string{"--case", "unknown"}); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("expected unknown scenario error, got %v", err)
	}
	if err := run([]string{"--help"}); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("help returned %v", err)
	}
	t.Setenv("DEMO_PORT", "bad")
	if err := run([]string{"--web"}); err == nil || !strings.Contains(err.Error(), "DEMO_PORT") {
		t.Fatalf("expected invalid port error, got %v", err)
	}
}
