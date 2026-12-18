// Package service runs one controller per player profile. Local clients send
// a single verb and receive a status line, never credentials or game data.
package service

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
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

	"afterbaud-companion/internal/model"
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
	return RunWithModels(ctx, name, work, nil)
}

type Snapshot struct {
	State, Session string
	Models         []model.Choice
}

func RunWithModels(ctx context.Context, name string, work Worker, router *model.Router) error {
	session := rand.Text()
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
		cmd, err := bufio.NewReader(io.LimitReader(conn, 128)).ReadString('\n')
		if err != nil {
			conn.Close()
			continue
		}
		verb, args, _ := strings.Cut(strings.TrimSuffix(cmd, "\n"), " ")
		// Dashboard confirmations bind to this process. A restarted helper
		// may have different providers under the same profile names.
		if args != "" {
			id, tail, _ := strings.Cut(args, " ")
			if id != session {
				conn.Close()
				continue
			}
			args = tail
		}
		switch verb {
		case "dashboard":
			snapshot := Snapshot{State: state.Load().(string), Session: session}
			if router != nil {
				snapshot.Models = router.Choices()
			}
			conn.SetWriteDeadline(time.Now().Add(time.Second))
			json.NewEncoder(conn).Encode(snapshot)
			conn.Close()
			continue
		case "model":
			if router == nil || !router.CanSelectHints(args) {
				conn.Close()
				continue
			}
			running := pause != nil
			if running {
				pause()
				pause = nil
			}
			selected := router.SelectHints(args)
			if running {
				resume()
			}
			if !selected {
				conn.Close()
				continue
			}
		case "pause", "disconnect", "stop":
			if pause != nil {
				pause()
				pause = nil
			}
			state.Store(map[string]string{"pause": "paused", "disconnect": "disconnected", "stop": "stopped"}[verb])
		case "resume":
			resume()
		case "status":
		default:
			conn.Close()
			continue
		}
		conn.SetWriteDeadline(time.Now().Add(time.Second))
		fmt.Fprintln(conn, state.Load())
		conn.Close()
		if verb == "stop" {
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
		if (verb == "status" || verb == "dashboard") && (errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED)) {
			return "stopped", nil
		}
		return "", errors.New("cannot reach the local service for this profile")
	}
	defer c.Close()
	deadline := time.Now().Add(8 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	c.SetDeadline(deadline)
	if _, err = fmt.Fprintln(c, verb); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(io.LimitReader(c, 64<<10)).ReadString('\n')
	if err != nil {
		return "", errors.New("no service acknowledgement. Check status")
	}
	return strings.TrimSuffix(line, "\n"), nil
}

func Inspect(ctx context.Context, name string) (Snapshot, error) {
	line, err := Control(ctx, name, "dashboard")
	if err != nil {
		return Snapshot{}, err
	}
	if line == "stopped" {
		return Snapshot{State: "stopped"}, nil
	}
	var snap Snapshot
	if json.Unmarshal([]byte(line), &snap) != nil || snap.Session == "" {
		return Snapshot{}, errors.New("invalid dashboard response")
	}
	return snap, nil
}
