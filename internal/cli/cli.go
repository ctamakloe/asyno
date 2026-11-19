// Package cli is Acyno's command-line interface. It only parses arguments and formats
// results; every operation goes through application.Service.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"acyno/internal/application"
	"acyno/internal/server"
	"acyno/web"
)

const DefaultPort = 7676

// Env holds everything the CLI touches outside itself, so tests can substitute it.
type Env struct {
	Stdout, Stderr io.Writer
	// NewService builds the service; log receives protocol traces when --verbose is set.
	NewService  func(log *slog.Logger) *application.Service
	OpenBrowser func(url string) error
	Listen      func(network, addr string) (net.Listener, error) // default net.Listen
	Version     string
}

const usage = `Acyno configures programmable USB buttons.

Usage:
  acyno devices              List connected supported buttons
  acyno status               Show a button's status
  acyno bind <key>           Permanently bind a key to the button, e.g. acyno bind F13
  acyno keys                 List the keys a button can be bound to
  acyno open                 Open the Acyno workspace in your browser
  acyno version              Print the version

Flags:
  -d, --device <id>          Which button to use when more than one is connected
  -v, --verbose              Show protocol traces and underlying errors
      --port <n>             Workspace port for 'open' (default 7676)
      --no-browser           With 'open', don't launch a browser
`

type options struct {
	device    string
	verbose   bool
	port      int
	noBrowser bool
	portSet   bool
}

// Run executes one command and returns the process exit code: 0 success, 1 failure,
// 2 usage error.
func Run(ctx context.Context, args []string, env Env) int {
	if env.Listen == nil {
		env.Listen = net.Listen
	}
	if len(args) == 0 {
		fmt.Fprint(env.Stderr, usage)
		return 2
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(env.Stdout, usage)
		return 0
	case "version", "--version":
		fmt.Fprintln(env.Stdout, "acyno", env.Version)
		return 0
	}

	var opts options
	fs := flag.NewFlagSet("acyno "+cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&opts.device, "device", "", "")
	fs.StringVar(&opts.device, "d", "", "")
	fs.BoolVar(&opts.verbose, "verbose", false, "")
	fs.BoolVar(&opts.verbose, "v", false, "")
	fs.IntVar(&opts.port, "port", DefaultPort, "")
	fs.BoolVar(&opts.noBrowser, "no-browser", false, "")
	pos, err := parseInterspersed(fs, rest)
	if err != nil {
		fmt.Fprintf(env.Stderr, "✗ %v\n\nRun 'acyno help' for usage.\n", err)
		return 2
	}
	fs.Visit(func(f *flag.Flag) { opts.portSet = opts.portSet || f.Name == "port" })

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if opts.verbose {
		log = slog.New(slog.NewTextHandler(env.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	c := &command{env: env, svc: env.NewService(log), opts: opts, log: log}

	wantArgs := map[string]int{"devices": 0, "status": 0, "keys": 0, "open": 0, "bind": 1}
	n, known := wantArgs[cmd]
	if !known {
		fmt.Fprintf(env.Stderr, "✗ Unknown command %q.\n\nRun 'acyno help' for usage.\n", cmd)
		return 2
	}
	if len(pos) != n {
		if cmd == "bind" {
			fmt.Fprintln(env.Stderr, "✗ Tell Acyno which key to bind, e.g. acyno bind F13")
		} else {
			fmt.Fprintf(env.Stderr, "✗ 'acyno %s' takes no arguments.\n", cmd)
		}
		return 2
	}

	switch cmd {
	case "devices":
		err = c.devices()
	case "status":
		err = c.status()
	case "bind":
		err = c.bind(pos[0])
	case "keys":
		c.keys()
	case "open":
		err = c.open(ctx)
	}
	if err != nil {
		c.printError(err)
		return 1
	}
	return 0
}

// parseInterspersed lets flags appear before or after positional arguments.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

type command struct {
	env  Env
	svc  *application.Service
	opts options
	log  *slog.Logger
}

func (c *command) out(format string, a ...any) { fmt.Fprintf(c.env.Stdout, format, a...) }

func (c *command) devices() error {
	devs, err := c.svc.Devices()
	if err != nil {
		return err
	}
	if len(devs) == 0 {
		c.out("No supported buttons connected.\n")
		return nil
	}
	for _, d := range devs {
		last := "not set by Acyno"
		if d.LastSet != nil {
			last = "last set to " + d.LastSet.Key
		}
		c.out("%-20s %-16s %-10s %s\n", d.Name, d.ID, d.USBID, last)
	}
	return nil
}

func (c *command) status() error {
	st, err := c.svc.Status(c.opts.device)
	if err != nil {
		return err
	}
	c.out("%s\n", st.Device.Name)
	c.out("  ID        %s\n", st.Device.ID)
	c.out("  USB ID    %s\n", st.Device.USBID)
	fw := "responding"
	if st.Firmware != "" {
		fw += " (" + st.Firmware + ")"
	}
	c.out("  Firmware  %s\n", fw)
	switch {
	case st.Key != nil: // reported by the device itself
		c.out("  Key       %s\n", st.Key.Name)
	case st.Device.LastSet != nil:
		c.out("  Key       %s (last set by Acyno, %s)\n", st.Device.LastSet.Key,
			st.Device.LastSet.At.Local().Format("2 Jan 2006 15:04"))
	default:
		c.out("  Key       unknown (Acyno hasn't configured this button yet)\n")
	}
	return nil
}

func (c *command) bind(key string) error {
	res, err := c.svc.Bind(c.opts.device, key)
	if err != nil {
		return err
	}
	c.out("✓ %s\n  Button → %s\n", res.Device.Name, res.Key.Name)
	if res.Key.Notice != "" {
		c.out("  Note: %s\n", res.Key.Notice)
	}
	if res.Warning != "" {
		fmt.Fprintf(c.env.Stderr, "  Warning: %s\n", res.Warning)
	}
	return nil
}

func (c *command) keys() {
	var recommended []string
	groups := map[string][]string{}
	var order []string
	var notes []application.KeyInfo
	for _, k := range c.svc.Keys() {
		if k.Recommended {
			recommended = append(recommended, k.Name)
		}
		if _, seen := groups[k.Group]; !seen {
			order = append(order, k.Group)
		}
		groups[k.Group] = append(groups[k.Group], k.Name)
		if k.Notice != "" && k.Group == "Function keys" {
			notes = append(notes, k)
		}
	}
	c.out("Recommended  %s\n\n", strings.Join(recommended, " "))
	for _, g := range order {
		sep := " "
		if strings.Contains(strings.Join(groups[g], ""), " ") {
			sep = ", " // "Page Up Page Down" would read as four keys
		}
		c.out("%-14s %s\n", g, strings.Join(groups[g], sep))
	}
	c.out("\nmacOS side effects:\n")
	for _, k := range notes {
		c.out("  %-4s %s\n", k.Name, k.Notice)
	}
	c.out("  Letters, digits, Space, Enter, Tab and Backspace also type normally.\n")
	c.out("  Modifiers act like holding the real key: whatever you press with the button held\n")
	c.out("  becomes a shortcut.\n")
	c.out("\nQuote names with spaces: acyno bind \"Right Option\" (or RightOption, right alt).\n")
	c.out("Cmd, Option, Ctrl and Shift alone mean the left key.\n")
}

var errStoppedFromWorkspace = errors.New("stopped from the workspace")

func (c *command) open(ctx context.Context) error {
	ln, err := c.env.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", c.opts.port))
	if err != nil && !c.opts.portSet {
		ln, err = c.env.Listen("tcp", "127.0.0.1:0") // default port busy: take any free one
	}
	if err != nil {
		return fmt.Errorf("couldn't start the workspace on 127.0.0.1:%d: %w", c.opts.port, err)
	}
	// The workspace's Stop server button cancels this context, so it shuts down exactly
	// like Ctrl-C does.
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	srv := &http.Server{
		Handler:           server.New(c.svc, web.Assets, c.log, func() { stop(errStoppedFromWorkspace) }),
		ReadHeaderTimeout: 5 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	url := "http://" + ln.Addr().String() + "/"
	c.out("Acyno workspace running at %s\nPress Ctrl-C to stop.\n", url)
	if !c.opts.noBrowser && c.env.OpenBrowser != nil {
		if err := c.env.OpenBrowser(url); err != nil {
			fmt.Fprintf(c.env.Stderr, "Couldn't open a browser (%v). Open %s yourself.\n", err, url)
		}
	}

	select {
	case <-ctx.Done():
		if context.Cause(ctx) == errStoppedFromWorkspace {
			c.out("Stopped from the workspace.\n")
		}
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	case err := <-errc:
		return err
	}
}

func (c *command) printError(err error) {
	w := c.env.Stderr
	var e *application.Error
	if !errors.As(err, &e) {
		fmt.Fprintf(w, "✗ %v\n", err)
		return
	}
	fmt.Fprintf(w, "✗ %s\n", e.Message)
	hint := e.Hint
	switch e.Code {
	case application.CodeMultipleDevices:
		hint += " For example: acyno <command> --device <id>"
	case application.CodeUnknownDevice:
		hint = "Run 'acyno devices' to list connected buttons and their IDs."
	case application.CodeUnsupportedKey:
		hint = "Run 'acyno keys' to see the keys you can bind."
	}
	if hint != "" {
		fmt.Fprintf(w, "  %s\n", hint)
	}
	for _, d := range e.Devices {
		fmt.Fprintf(w, "    %-16s %s (%s)\n", d.ID, d.Name, d.USBID)
	}
	if c.opts.verbose && e.Err != nil {
		fmt.Fprintf(w, "  cause: %v\n", e.Err)
	}
}
