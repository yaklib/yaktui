// Command measure runs the benchmark apps in a 120x40 pseudo terminal, one at
// a time, and reports what each one costs (macOS only).
package main

import (
	"bytes"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"charm.land/cvt"
	"golang.org/x/sys/unix"
)

const width, height = 120, 40

var window = flag.Duration("window", 2*time.Second, "how long to measure each scenario")

var only = flag.String("only", "", "measure just this scenario: idle (and scroll), light or flood")

type proc struct {
	cmd *exec.Cmd
	pty *os.File

	mu   sync.Mutex
	out  []byte
	last time.Time // when the last output came
}

func start(bin string, env ...string) (*proc, error) {
	pty, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	fd := int(pty.Fd())
	if err := unix.IoctlSetInt(fd, unix.TIOCPTYGRANT, 0); err != nil {
		return nil, err
	}
	if err := unix.IoctlSetInt(fd, unix.TIOCPTYUNLK, 0); err != nil {
		return nil, err
	}
	name, err := ptsname(fd)
	if err != nil {
		return nil, err
	}
	tty, err := os.OpenFile(name, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	defer tty.Close()
	if err := unix.IoctlSetWinsize(int(tty.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: height, Col: width}); err != nil {
		return nil, err
	}
	p := &proc{cmd: exec.Command(bin), pty: pty}
	p.cmd.Env = append([]string{"TERM=xterm-256color", "COLORTERM=truecolor", "LANG=en_US.UTF-8", "HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH")}, env...)
	p.cmd.Stdin, p.cmd.Stdout, p.cmd.Stderr = tty, tty, tty
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := p.cmd.Start(); err != nil {
		return nil, err
	}
	go p.read()
	return p, nil
}

// Answers of a modern terminal to the queries that change how an app draws.
var replies = [][2]string{
	{"\x1b[?2026$p", "\x1b[?2026;2$y"},
	{"\x1b[c", "\x1b[?62;22c"},
	{"\x1b[6n", "\x1b[1;1R"},
}

func (p *proc) read() {
	buf := make([]byte, 64<<10)
	for {
		n, err := p.pty.Read(buf)
		now := time.Now()
		if n > 0 {
			p.mu.Lock()
			p.out = append(p.out, buf[:n]...)
			p.last = now
			p.mu.Unlock()
			for _, r := range replies {
				if bytes.Contains(buf[:n], []byte(r[0])) {
					p.send(r[1])
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (p *proc) send(s string) {
	if _, err := p.pty.WriteString(s); err != nil {
		log.Print(err)
	}
}

func (p *proc) state() (int, time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.out), p.last
}

func (p *proc) usage() usage {
	u, err := usageOf(p.cmd.Process.Pid)
	if err != nil {
		log.Fatalf("%s: %v", p.cmd.Path, err)
	}
	return u
}

func (p *proc) stop() {
	p.send("q")
	done := make(chan struct{})
	go func() { p.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		log.Printf("%s did not quit", p.cmd.Path)
		p.cmd.Process.Kill()
		<-done
	}
	p.pty.Close()
}

// screen is what a terminal shows after the output so far.
func (p *proc) screen() string {
	n, _ := p.state()
	e := cvt.NewEmulator(width, height)
	go func() { // discard the emulator's own replies
		b := make([]byte, 1024)
		for {
			if _, err := e.Read(b); err != nil {
				return
			}
		}
	}()
	defer e.Close()
	e.Write(p.out[:n])
	var b strings.Builder
	for y := range height {
		for x := range width {
			c := e.CellAt(x, y)
			if c == nil {
				b.WriteString("nil|")
				continue
			}
			s := c.Content
			if s == "" {
				s = " "
			}
			fg := c.Style.Fg
			if s == " " {
				fg = nil // cannot be seen
			}
			fmt.Fprint(&b, s, rgb(fg), rgb(c.Style.Bg), "|")
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func rgb(c interface{ RGBA() (r, g, b, a uint32) }) string {
	if c == nil {
		return "-"
	}
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("%02x%02x%02x", r>>8, g>>8, b>>8)
}

type result struct {
	app string
	usage
	bytes   int
	latency []time.Duration
	screen  string
}

// idle and scroll share a process, to save starting one.
func run(bin, scenario string) []result {
	r := result{app: bin[strings.LastIndexByte(bin, '/')+1:]}
	rate := map[string]int{"light": 10, "flood": 1000}[scenario]
	ticks := int(window.Seconds() * 0.95 * float64(rate))
	p, err := start(bin, fmt.Sprint("RATE=", rate), fmt.Sprint("TICKS=", ticks))
	if err != nil {
		log.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond) // start up, and settle down
	if n, _ := p.state(); n == 0 {
		log.Fatalf("%s drew nothing", bin)
	}
	measure := func(f func(r *result)) result {
		r := r
		bytes0, _ := p.state()
		usage0 := p.usage()
		f(&r)
		r.usage = p.usage().sub(usage0)
		bytes1, _ := p.state()
		r.bytes = bytes1 - bytes0
		r.screen = p.screen()
		return r
	}
	defer p.stop()
	if scenario != "idle" {
		return []result{measure(func(*result) {
			p.send("s")
			time.Sleep(*window)
		})}
	}
	idle := measure(func(*result) { time.Sleep(*window) })
	for range 45 { // past the end of the first page
		p.send("j")
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(700 * time.Millisecond)
	return []result{idle, measure(func(r *result) { r.latency = p.keys(120) })}
}

// keys presses j n times and returns how long each frame took to arrive.
func (p *proc) keys(n int) (took []time.Duration) {
	for range n {
		before, _ := p.state()
		sent := time.Now()
		p.send("j")
		// Uneven, so as not to run in step with a frame clock.
		time.Sleep(22*time.Millisecond + time.Duration(rand.IntN(6000))*time.Microsecond)
		if after, last := p.state(); after > before {
			took = append(took, last.Sub(sent))
		}
	}
	slices.Sort(took)
	return took
}

func main() {
	log.SetFlags(0)
	flag.Parse()
	results := map[string][]result{}
	for _, bin := range flag.Args() {
		if *only != "" && *only != "idle" {
			break
		}
		both := run(bin, "idle")
		results["idle"] = append(results["idle"], both[0])
		results["scroll"] = append(results["scroll"], both[1])
	}
	for _, scenario := range []string{"light", "flood"} {
		if *only != "" && *only != scenario {
			continue
		}
		for _, bin := range flag.Args() {
			results[scenario] = append(results[scenario], run(bin, scenario)...)
		}
	}
	for _, scenario := range []string{"idle", "light", "flood", "scroll"} {
		if len(results[scenario]) == 0 {
			continue
		}
		fmt.Printf("\n%s\n%-12s %9s %9s %9s %10s %10s %8s", scenario, "", "CPU ms", "Minstr", "wakeups", "energy mJ", "bytes", "MB")
		if scenario == "scroll" {
			fmt.Printf(" %9s %9s", "p50 µs", "p99 µs")
		}
		fmt.Println()
		first := results[scenario][0]
		for _, r := range results[scenario] {
			fmt.Printf("%-12s %9.2f %9.2f %9.0f %10.2f %10d %8.1f", r.app, r.cpuMS, r.instrM, r.wakeups, r.energyMJ, r.bytes, r.rssMB)
			if n := len(r.latency); n > 0 {
				fmt.Printf(" %9d %9d  (%d frames)", r.latency[n/2].Microseconds(), r.latency[n*99/100].Microseconds(), n)
			}
			if r.screen != first.screen {
				fmt.Printf("  SCREEN DIFFERS from %s", first.app)
				diff(first.screen, r.screen)
			}
			fmt.Println()
		}
	}
}

func diff(a, b string) {
	as, bs := strings.Split(a, "\n"), strings.Split(b, "\n")
	for y := range as {
		ac, bc := strings.Split(as[y], "|"), strings.Split(bs[y], "|")
		for x := range min(len(ac), len(bc)) {
			if ac[x] != bc[x] {
				fmt.Printf(" at %d,%d: %q, %q", x, y, ac[x], bc[x])
				return
			}
		}
	}
}
