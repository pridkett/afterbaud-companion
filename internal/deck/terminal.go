package deck

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"afterbaud-companion/internal/service"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// Poll keeps resize and cancellation responsive without leaving an input
// goroutine reading from the shell after the user detaches.
func read(timeout int) (string, error) {
	fds := []unix.PollFd{{Fd: int32(os.Stdin.Fd()), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, timeout)
	if errors.Is(err, unix.EINTR) {
		return "", nil
	}
	if err != nil || n == 0 {
		return "", err
	}
	var b [128]byte
	n, err = os.Stdin.Read(b[:])
	return string(b[:n]), err
}

func probe() bool {
	fmt.Print("\x1b_Gi=1908,a=q,t=d,f=24,s=1,v=1;AAAA\x1b\\")
	var reply string
	for until := time.Now().Add(350 * time.Millisecond); time.Now().Before(until); {
		data, err := read(50)
		if err != nil {
			return false
		}
		reply += data
		if strings.Contains(reply, "\x1b\\") {
			return strings.Contains(reply, "\x1b_Gi=1908;OK\x1b\\")
		}
	}
	return false
}

const removeArt = "\x1b_Ga=d,d=i,i=1907,q=2\x1b\\"

func Dashboard(ctx context.Context, profile string, graphics, contrast bool, load func(context.Context) Player) (string, error) {
	in, out := int(os.Stdin.Fd()), int(os.Stdout.Fd())
	if !term.IsTerminal(in) || !term.IsTerminal(out) {
		return "", errors.New("dashboard requires an interactive terminal")
	}
	old, err := term.MakeRaw(in)
	if err != nil {
		return "", err
	}
	d := panel{contrast: contrast}
	fmt.Print("\x1b[?1049h\x1b[?25l\x1b[?7l")
	defer func() {
		if graphics {
			fmt.Print("\x1b_Ga=d,d=I,i=1907,q=2\x1b\\")
		}
		fmt.Print("\x1b[0m\x1b[?7h\x1b[?25h\x1b[?1049l")
		term.Restore(in, old)
		if d.Home == nil && d.Helper.State != "" {
			fmt.Println("Dashboard closed.", d.exit())
		}
	}()
	graphics = graphics && probe()
	uploaded := false
	var previous frame
	var refresh time.Time
	width, height := -1, -1
	for ctx.Err() == nil {
		if !time.Now().Before(refresh) {
			d.refresh(load(ctx))
			refresh = time.Now().Add(time.Second)
		}
		w, h, err := term.GetSize(out)
		if err != nil {
			return "", err
		}
		small := w < 60 || h < 18
		if w != width || h != height {
			if graphics && width >= 60 && height >= 24 {
				fmt.Print(removeArt)
			}
			width, height = w, h
			fmt.Print("\x1b[2J\x1b[H")
			if small {
				quit := "Detach"
				if d.Home != nil {
					quit = "Quit"
					if d.Home.Owned {
						quit = "Stop helper and quit"
					}
				}
				fmt.Print("Resize to 60 x 18   [Q] " + quit)
				d.confirm = ""
			} else {
				d.width, d.height = w, h
				if h >= 24 {
					if graphics && uploaded {
						fmt.Printf("\x1b_Ga=p,i=1907,q=2,c=%d,r=6,C=1\x1b\\", w)
					} else {
						fmt.Print(sizedBanner(graphics, w))
						uploaded = graphics
					}
				}
			}
			previous = frame{}
		}
		if !small {
			next := d.frame()
			if change := next.diff(previous); change != "" {
				fmt.Print(change)
			}
			previous = next
		}
		keys, err := read(100)
		if err == io.EOF {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		keys = strings.NewReplacer("\x1b[A", "\x10", "\x1b[B", "\x0e", "\x1bOA", "\x10", "\x1bOB", "\x0e").Replace(keys)
		if strings.Contains(keys, "\x1b") {
			continue
		}
		for _, k := range []byte(keys) {
			if small && k != 'q' && k != 'Q' && k != 3 && k != 4 {
				continue
			}
			cmd, quit := d.key(k)
			if quit {
				return cmd, nil
			}
			if cmd != "" {
				d.notice = "Waiting for helper..."
				fmt.Print(d.frame().diff(previous))
				previous = d.frame()
				_, err := service.Control(ctx, profile, cmd)
				d.notice = "Helper acknowledged."
				if err != nil {
					d.notice = "No acknowledgement. Check helper status."
				}
				refresh = time.Time{}
				break
			}
		}
	}
	return "", ctx.Err()
}
