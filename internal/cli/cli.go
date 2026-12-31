// Package cli implements the mdlinkguard command-line interface.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/ashswin-git/mdlinkguard/internal/checker"
)

const usage = `mdlinkguard checks Markdown files for broken links, anchors and images.

Usage:
  mdlinkguard [options] [path ...]

Paths may be Markdown files or directories. The default is the current directory.

Options:
  --exclude glob       skip matching files or directories; repeatable
  --format text|json   output format (default text)
  --check-external     check HTTP(S) links over the network
  --timeout duration   timeout per external URL, e.g. 5s or 500ms (default 5s)
  --concurrency n      maximum parallel external requests (default 8)
  -h, --help           show this help
  --version            show version

Exit codes:
  0  all checked links are valid
  1  broken links were found
  2  invalid usage or a file system error
`

// Version is the released version of mdlinkguard.
const Version = "1.0.0"

type listFlag []string

func (l *listFlag) String() string { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error {
	if strings.TrimSpace(v) == "" {
		return errors.New("exclude pattern cannot be empty")
	}
	*l = append(*l, v)
	return nil
}

type durationFlag time.Duration

func (d *durationFlag) String() string { return time.Duration(*d).String() }
func (d *durationFlag) Set(v string) error {
	var parsed time.Duration
	var err error
	if secs, e := strconv.ParseFloat(v, 64); e == nil {
		parsed = time.Duration(secs * float64(time.Second))
	} else {
		parsed, err = time.ParseDuration(v)
	}
	if err != nil || parsed <= 0 {
		return fmt.Errorf("invalid timeout %q: use a positive duration such as 5s", v)
	}
	*d = durationFlag(parsed)
	return nil
}

// Run executes the CLI and returns a process exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mdlinkguard", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }

	opts := checker.Options{}
	var excludes listFlag
	timeout := durationFlag(5 * time.Second)
	var format string
	var version bool
	fs.Var(&excludes, "exclude", "skip matching files or directories")
	fs.StringVar(&format, "format", "text", "output format: text or json")
	fs.BoolVar(&opts.CheckExternal, "check-external", false, "check external links")
	fs.Var(&timeout, "timeout", "external request timeout")
	fs.IntVar(&opts.Concurrency, "concurrency", 8, "parallel external requests")
	fs.BoolVar(&version, "version", false, "show version")

	// Accept flags before, between and after positional paths.
	var flags, paths []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			paths = append(paths, args[i+1:]...)
			break
		}
		if len(a) > 1 && a[0] == '-' {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if !strings.Contains(name, "=") {
				if def := fs.Lookup(name); def != nil {
					if bf, ok := def.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
						if i+1 < len(args) {
							i++
							flags = append(flags, args[i])
						}
					}
				}
			}
			continue
		}
		paths = append(paths, a)
	}
	if err := fs.Parse(flags); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if version {
		fmt.Fprintln(stdout, "mdlinkguard "+Version)
		return 0
	}
	if format != "text" && format != "json" {
		fmt.Fprintf(stderr, "mdlinkguard: invalid format %q (expected text or json)\n", format)
		return 2
	}
	if opts.Concurrency < 1 || opts.Concurrency > 1024 {
		fmt.Fprintln(stderr, "mdlinkguard: --concurrency must be between 1 and 1024")
		return 2
	}
	opts.Paths = paths
	opts.Excludes = excludes
	opts.Timeout = time.Duration(timeout)

	report, err := checker.Run(ctx, opts)
	if err != nil {
		fmt.Fprintln(stderr, "mdlinkguard:", err)
		return 2
	}
	if format == "json" {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		err = enc.Encode(report)
	} else {
		err = writeText(stdout, report)
	}
	if err != nil {
		fmt.Fprintln(stderr, "mdlinkguard: writing output:", err)
		return 2
	}
	if len(report.Issues) > 0 {
		return 1
	}
	return 0
}

func writeText(w io.Writer, r *checker.Report) error {
	var b strings.Builder
	for _, issue := range r.Issues {
		fmt.Fprintf(&b, "%s:%d:%d: [%s] %s: %s\n", issue.File, issue.Line, issue.Column, issue.Kind, issue.Target, issue.Message)
	}
	fmt.Fprintf(&b, "Scanned %d file(s), checked %d link(s), skipped %d link(s): %d broken link(s).\n",
		r.FilesScanned, r.LinksChecked, r.LinksSkipped, len(r.Issues))
	_, err := io.WriteString(w, b.String())
	return err
}
