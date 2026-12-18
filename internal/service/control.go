// Package service runs one controller per player profile. Local clients send
// a single verb and receive a status line, never credentials or game data.
package service

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"afterbaud-companion/internal/profile"
)

// A short path also works with long macOS home/configuration directories.
// Directory ownership matters even on systems ignoring socket permissions.
func address(name string) (string, error) {
	dir, err := profile.Dir()
	if err != nil {
		return "", err
	}
	if name == "" {
		name = "default"
	}
	uid := os.Geteuid()
	root := fmt.Sprintf("/tmp/afterbaud-companion-%d", uid)
	if err := os.Mkdir(root, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 || int(info.Sys().(*syscall.Stat_t).Uid) != uid {
		return "", errors.New("need a private, user-owned companion runtime directory")
	}
	id := sha256.Sum256([]byte(dir + "\x00" + strings.ToLower(name)))
	return filepath.Join(root, fmt.Sprintf("%x.sock", id[:16])), nil
}

// Claim also excludes a simultaneous legacy listener. The lock survives
// socket replacement but is released by the kernel even after a crash.
func Claim(name string) (*os.File, error) {
	path, err := address(name)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("profile already has a controller or cannot be locked")
	}
	return f, nil
}

type Worker func(context.Context, func(string)) error

func Run(ctx context.Context, name string, work Worker) error {
	lock, err := Claim(name)
	if err != nil {
		return err
	}
	defer lock.Close()
	path := strings.TrimSuffix(lock.Name(), ".lock")
	// Only the lock holder can discard a socket left by an unclean exit.
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer listener.Close()
	if err := os.Chmod(path, 0600); err != nil {
		return err
	}

	ctx, shutdown := context.WithCancelCause(ctx)
	defer shutdown(nil)
	closeOnCancel := context.AfterFunc(ctx, func() { listener.Close() })
	defer closeOnCancel()
	var state atomic.Value
	var pause func()
	resume := func() {
		if pause != nil {
			return
		}
		child, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		state.Store("connecting")
		go func() {
			defer close(done)
			if err := work(child, func(s string) { state.Store(s) }); err != nil && child.Err() == nil {
				shutdown(err)
			}
		}()
		pause = func() { cancel(); <-done; state.Store("paused") }
	}
	resume()
	defer func() {
		if pause != nil {
			pause()
		}
	}()
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return context.Cause(ctx)
			}
			return err
		}
		conn.SetReadDeadline(time.Now().Add(time.Second))
		cmd, err := bufio.NewReader(io.LimitReader(conn, 16)).ReadString('\n')
		if err != nil {
			conn.Close()
			continue
		}
		switch cmd {
		case "pause\n":
			if pause != nil {
				pause()
				pause = nil
			}
		case "resume\n":
			resume()
		case "stop\n":
			if pause != nil {
				pause()
				pause = nil
			}
			state.Store("stopped")
		case "status\n":
		default:
			conn.Close()
			continue
		}
		conn.SetWriteDeadline(time.Now().Add(time.Second))
		fmt.Fprintln(conn, state.Load())
		conn.Close()
		if cmd == "stop\n" {
			return nil
		}
	}
}

func Control(ctx context.Context, name, verb string) (string, error) {
	path, err := address(name)
	if err != nil {
		return "", err
	}
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", path)
	if err != nil {
		if verb == "status" && (errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED)) {
			return "stopped", nil
		}
		return "", errors.New("cannot reach the local service for this profile")
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(8 * time.Second))
	if _, err = fmt.Fprintln(c, verb); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(io.LimitReader(c, 128)).ReadString('\n')
	if err != nil {
		return "", errors.New("no service acknowledgement. Check status")
	}
	return strings.TrimSuffix(line, "\n"), nil
}
