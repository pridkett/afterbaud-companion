package service

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateControl(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	path, err := address("default")
	if err != nil {
		t.Fatal(err)
	}
	// Leave a stale socket behind, as a killed service would.
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	stale.Close()
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, "default", func(ctx context.Context, report func(string)) error {
			report("available")
			close(started)
			<-ctx.Done()
			return ctx.Err()
		})
	}()
	select {
	case err := <-done:
		t.Fatal(err)
	case <-started:
	}
	for file, want := range map[string]os.FileMode{path: 0600, filepath.Dir(path): 0700} {
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != want {
			t.Fatalf("permissions: %s", file)
		}
	}
	first, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	first.Close()
	if state, err := Control(ctx, "", "status"); err != nil || state != "available" {
		t.Fatal(state, err)
	}
	if state, err := Control(ctx, "other", "status"); err != nil || state != "stopped" {
		t.Fatal(state, err)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("socket left on shutdown")
	}
}
