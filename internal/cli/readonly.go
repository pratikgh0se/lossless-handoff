package cli

import (
	"io"

	"github.com/pratikgh0se/lossless-handoff/internal/paths"
)

// writesNothing reports a run that skips the bootstrap of Run: pa statusline
// (11.3), and a run with no command or an unknown one (G.1).
func writesNothing(args []string) bool {
	return len(args) == 0 || args[0] == "statusline" || new(app).commands()[args[0]] == nil
}

// readOnlyApp is the app of such a run. It makes and changes nothing: no folder,
// file or mode, no log line, no replay and no recovery. It lists no store file.
func readOnlyApp(home string, stdout io.Writer) *app {
	now, _ := paths.Now(home)
	return &app{home: home, now: now, stdout: stdout, logEvent: func(string, map[string]any) {}}
}
