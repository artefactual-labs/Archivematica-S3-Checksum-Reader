package main

import (
	"encoding/base64"
	"flag"
	"fmt"
	"hash/crc64"
	"io"
	"os"
	"sync/atomic"
	"time"

	"golang.org/x/term"
)

var useColor = true

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("crc64nvmesum", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	quiet := fs.Bool("quiet", false, "Suppress progress output")
	noColor := fs.Bool("no-color", false, "Disable colored progress output")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage:")
		fmt.Fprintln(os.Stderr, "  crc64nvmesum [--quiet] [--no-color] <file>")
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "Required:")
		fmt.Fprintln(os.Stderr, "  <file>              Local file to hash")
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "Optional:")
		fmt.Fprintln(os.Stderr, "  --quiet             Suppress progress output")
		fmt.Fprintln(os.Stderr, "  --no-color          Disable colored progress output")
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "Notes:")
		fmt.Fprintln(os.Stderr, "  - Outputs the CRC64/NVME checksum in base64, matching S3 checksum values.")
		fmt.Fprintln(os.Stderr, "  - Progress is shown by default.")
	}

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("a single file path is required; use --help for usage")
	}
	useColor = !*noColor && term.IsTerminal(int(os.Stderr.Fd()))

	filePath := fs.Arg(0)
	file, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer file.Close()

	h := crc64.New(crc64.MakeTable(0x9a6c9329ac4bc9b5))
	var stopProgress func()
	var state *progressState
	reader := io.Reader(file)
	if !*quiet {
		state = &progressState{startedAt: time.Now()}
		reader = &progressReader{r: file, state: state}
		stopProgress = startProgressReporter(file, state, "reading")
	}

	info, err := file.Stat()
	if err != nil {
		return err
	}

	if _, err := io.Copy(h, reader); err != nil {
		return err
	}

	calcStart := time.Now()
	checksum := base64.StdEncoding.EncodeToString(h.Sum(nil))
	calcElapsed := time.Since(calcStart)

	if !*quiet {
		stopProgress()
		readElapsed := time.Since(state.startedAt).Round(time.Second)
		fmt.Fprintf(os.Stderr, "\r%sreading: 100.0%% (%s/%s) avg %s MiB/s in %s%s\n", ansiGreen(), formatBytes(info.Size()), formatBytes(info.Size()), averageRate(info.Size(), state.startedAt, time.Now()), readElapsed, ansiReset())
		fmt.Fprintf(os.Stderr, "%scalculating: %s in %s%s\n", ansiYellow(), formatBytes(info.Size()), calcElapsed.Round(time.Millisecond), ansiReset())
		fmt.Fprintln(os.Stderr, checksum)
		return nil
	}

	fmt.Println(checksum)
	return nil
}

type progressState struct {
	startedAt time.Time
	read      atomic.Int64
}

type progressReader struct {
	r     io.Reader
	state *progressState
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if n > 0 {
		p.state.read.Add(int64(n))
	}
	return n, err
}

func startProgressReporter(file *os.File, state *progressState, label string) func() {
	info, err := file.Stat()
	if err != nil {
		return func() {}
	}

	start := time.Now()
	total := info.Size()

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				read := state.read.Load()
				percent := float64(0)
				if total > 0 {
					percent = float64(read) * 100 / float64(total)
				}
				fmt.Fprintf(os.Stderr, "\r%s%s: %.1f%% (%s/%s) %s MiB/s%s", ansiCyan(), label, percent, formatBytes(read), formatBytes(total), averageRate(read, start, time.Now()), ansiReset())
			case <-stop:
				return
			}
		}
	}()

	return func() {
		close(stop)
		<-done
	}
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for n >= div*unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func averageRate(bytesRead int64, start, end time.Time) string {
	elapsed := end.Sub(start).Seconds()
	if elapsed <= 0 {
		return "0.0"
	}
	return fmt.Sprintf("%.1f", float64(bytesRead)/elapsed/1024/1024)
}

func ansiReset() string {
	if !useColor {
		return ""
	}
	return "\033[0m"
}

func ansiGreen() string {
	if !useColor {
		return ""
	}
	return "\033[32m"
}

func ansiYellow() string {
	if !useColor {
		return ""
	}
	return "\033[33m"
}

func ansiCyan() string {
	if !useColor {
		return ""
	}
	return "\033[36m"
}
