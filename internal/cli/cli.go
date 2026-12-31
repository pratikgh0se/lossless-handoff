// Package cli runs the pa subcommands (LLD G.1).
package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pratikgh0se/lossless-handoff/internal/config"
	"github.com/pratikgh0se/lossless-handoff/internal/logx"
	"github.com/pratikgh0se/lossless-handoff/internal/owner"
	"github.com/pratikgh0se/lossless-handoff/internal/paths"
	"github.com/pratikgh0se/lossless-handoff/internal/store"
)

// Exit codes (G.1).
const (
	exitOK       = 0
	exitRefused  = 1
	exitUsage    = 2
	exitStore    = 3
	exitInternal = 4
)

// errRefused is a refused write; the command has printed its JSON object.
var errRefused = errors.New("refused")

// usageError carries the reason word of an exit 2.
type usageError string

func (e usageError) Error() string { return string(e) }

type app struct {
	home     string
	now      time.Time
	files    []string // store files that hold a schema
	stdout   io.Writer
	logEvent func(string, map[string]any)

	// Of a hook run.
	storeErr error          // of a hook or the doctor: the store cannot be used
	lockWait time.Duration  // busy_timeout of the event (1.2)
	readWait time.Duration  // busy_timeout of the reads of a per-message block (1.2); 0 means startWait
	queued   []store.Record // for the one spool file of the run (2.1)
}

// maskFields masks the log fields that can hold a secret in a file or folder
// name, and cuts them to 20 lines.
func maskFields(ev string, fields map[string]any) {
	cut := func(s string) string {
		lines := strings.Split(owner.Mask(s), "\n")
		return strings.Join(lines[:min(len(lines), 20)], "\n")
	}
	if ev == "error" {
		msg, _ := fields["message"].(string)
		fields["message"] = cut(msg)
	}
	if file, ok := fields["file"].(string); ok {
		fields["file"] = cut(file)
	}
}

// Run runs one command and returns the exit code. It bootstraps PA_HOME first,
// except for a run that writes nothing.
func Run(args []string, stdout, stderr io.Writer) (code int) {
	var logEvent func(string, map[string]any)
	isHook := len(args) > 0 && args[0] == "hook"
	if isHook { // a hook prints nothing and never fails (1.2 rule 3)
		stderr = io.Discard
		defer func() { code = exitOK }()
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "pa:", err)
		var usage usageError
		switch {
		case isHook: // logged below
		case errors.As(err, &usage):
			return exitUsage
		case errors.Is(err, store.ErrNewer), errors.Is(err, errNotBuilt), store.Busy(err):
			return exitStore
		}
		if logEvent != nil {
			logEvent("error", map[string]any{"message": err.Error()})
		}
		return exitInternal
	}
	defer func() {
		if r := recover(); r != nil { // an unrecovered panic would exit 2
			code = fail(fmt.Errorf("panic: %v", r))
		}
	}()

	home, err := paths.Home()
	if err != nil {
		return fail(err)
	}
	if writesNothing(args) {
		return readOnlyApp(home, stdout).dispatch(args, fail)
	}
	if err := paths.Ensure(home); err != nil {
		return fail(err)
	}
	now, ignored := paths.Now(home)
	logEvent = newLogger(home, now, stderr)
	if ignored {
		logEvent("pa_now_ignored", nil)
	}
	if err := config.Ensure(home); err != nil {
		return fail(err)
	}
	open := openStores
	if isHook {
		open = hookStores
	}
	files, err := open(args, home, now, logEvent)
	// A hook goes on and spools; the doctor reports a bad store file as a check.
	doctor := len(args) > 0 && args[0] == "doctor"
	if err != nil && !isHook && !doctor {
		return fail(err)
	}

	a := &app{home: home, now: now, files: files, stdout: stdout, logEvent: logEvent, storeErr: err}
	return a.dispatch(args, fail)
}

// dispatch runs the command that args name and returns the exit code.
func (a *app) dispatch(args []string, fail func(error) int) int {
	commands := a.commands()
	if len(args) == 0 || commands[args[0]] == nil {
		return fail(usageError("usage: pa " + strings.Join(slices.Sorted(maps.Keys(commands)), "|")))
	}
	err := commands[args[0]](args[1:])
	if syncsAfter(args) {
		a.syncChanged()
	}
	if errors.Is(err, errRefused) {
		return exitRefused
	} else if err != nil {
		return fail(err)
	}
	return exitOK
}

// newLogger returns the function that masks and writes one log line.
func newLogger(home string, now time.Time, stderr io.Writer) func(string, map[string]any) {
	return func(ev string, fields map[string]any) {
		maskFields(ev, fields)
		if err := logx.Write(home, now, ev, fields); err != nil {
			fmt.Fprintln(stderr, "pa: log:", err)
		}
	}
}

// openStores creates the common file if it is missing and returns the store files.
func openStores(args []string, home string, now time.Time, logEvent func(string, map[string]any)) ([]string, error) {
	// Uninstall opens no store file, so a damaged one never stops it (15.2).
	// --purge and --remove-md are not built; the work that builds them needs the files.
	if len(args) > 0 && args[0] == "uninstall" {
		return nil, nil
	}
	// Every file is checked before any file is written.
	if _, err := store.Files(home, logEvent); err != nil {
		return nil, err
	}
	if err := store.EnsureCommon(home, now); err != nil {
		return nil, err
	}
	return store.Files(home, logEvent)
}

// hookStores is openStores for a hook: a locked store file costs it one wait of
// its event, not 10 s (1.2). While a file is locked it makes and repairs
// nothing; the locked file stays in the list, so a read of it gives busy.
func hookStores(args []string, home string, now time.Time, logEvent func(string, map[string]any)) ([]string, error) {
	wait := hookWait
	if len(args) == 2 {
		wait = eventWait(args[1])
	}
	entries, err := os.ReadDir(filepath.Join(home, "stores"))
	if err != nil {
		return nil, err
	}
	var files []string
	locked := false
	var bad error
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".db" {
			continue
		}
		path := filepath.Join(home, "stores", e.Name())
		v, err := schemaOf(path, wait)
		switch {
		case store.Busy(err):
			locked = true
			files = append(files, path)
		case err != nil:
			bad = fmt.Errorf("%s: %w", e.Name(), err)
		case v > store.Version:
			return nil, store.ErrNewer
		case v > 0:
			files = append(files, path)
		}
	}
	if locked {
		// openStores does not run, so a bad file is reported here.
		if bad != nil {
			return nil, bad
		}
		return files, nil
	}
	// It reports a bad file.
	return openStores(args, home, now, logEvent)
}

func schemaOf(path string, wait time.Duration) (v int, err error) {
	db, err := store.OpenReadWait(path, wait)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	err = db.QueryRow("PRAGMA user_version").Scan(&v)
	return v, err
}

// parse reads flags before and after positional arguments.
func parse(fs *flag.FlagSet, args []string) (positional []string, err error) {
	fs.SetOutput(io.Discard)
	for {
		if err := fs.Parse(args); err != nil {
			return nil, usageError("usage: " + err.Error())
		}
		if fs.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func (a *app) printJSON(v any) error {
	enc := json.NewEncoder(a.stdout)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// commands maps each command name of `pa` to its function.
func (a *app) commands() map[string]func([]string) error {
	return map[string]func([]string) error{"list": a.list, "show": a.show, "nightly": a.nightly, "hook": a.hook, "save": a.save, "ask": a.ask,
		"answer": a.answer, "link": a.link, "migrate": a.migrateCmd, "changes": a.changes,
		"install": a.install, "uninstall": a.uninstall, "doctor": a.doctor,
		"job": a.job, "handoff": a.handoff, "done": a.done, "recall": a.recall, "search": a.recall, "open": a.open, "brief": a.brief,
		"statusline": a.statusline,
		"end":        a.end, "restore": a.restore, "confirm": a.confirm, "reject": a.reject, "set": a.set}
}
