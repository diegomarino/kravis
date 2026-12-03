package main

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/diegomarino/kravis/internal/domain"
	"github.com/diegomarino/kravis/internal/storage"
	"github.com/diegomarino/kravis/internal/workspace"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// buildVersion is the injected version, else the module version of the build
// info (go install …@vX.Y.Z), else dev; without the leading v.
func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	return versionOf(version, info, ok)
}

// versionOf picks the version from the injected one and the build info.
func versionOf(injected string, info *debug.BuildInfo, ok bool) string {
	v := injected
	if v == "" || v == "dev" {
		v = "dev"
		if ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
			v = info.Main.Version
		}
	}
	if v == "dev" {
		return v
	}
	return strings.TrimPrefix(v, "v")
}

// deps is what the CLI runs on. Tests swap them to force conflicts,
// failures and a fixed clock in process.
type deps struct {
	// connect opens the storage of the workspace root: a folder, or a
	// bucket URL.
	connect func(root string) (storage.Connector, error)
	// now is the clock of every write.
	now func() time.Time
	// isTTY says whether w is a terminal.
	isTTY func(w io.Writer) bool
}

func defaultDeps() deps {
	return deps{
		connect: connect,
		now:     time.Now,
		isTTY: func(w io.Writer) bool {
			f, ok := w.(*os.File)
			return ok && term.IsTerminal(int(f.Fd()))
		},
	}
}

// connect opens a bucket for an s3:// URL and a local folder otherwise.
func connect(root string) (storage.Connector, error) {
	if strings.HasPrefix(root, storage.S3Scheme) {
		return storage.S3FromEnv(root)
	}
	return storage.NewLocal(root), nil
}

// app holds the state of one run of the CLI.
type app struct {
	deps
	// Persistent flags.
	actorFlag     string
	workspaceFlag string
	output        string
	verbose       bool

	stdout io.Writer
	log    *slog.Logger
	// conn is the storage the command opened.
	conn storage.Connector
	// location and source are the folder or bucket URL find resolved, and
	// where it took it from.
	location, source string
	// started is set once a command's own code runs: an error before that is
	// the parser's.
	started bool
	// exit is the exit code of a successful run; check sets 6.
	exit int
}

func newApp(d deps) *app {
	return &app{deps: d, log: slog.New(slog.DiscardHandler)}
}

// run executes the CLI in process and returns its exit code. Every test
// calls it, or runWith; main only forwards the process arguments and streams.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runWith(defaultDeps(), args, stdin, stdout, stderr)
}

// runWith is run on the given dependencies.
func runWith(d deps, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	a := newApp(d)
	return a.execute(a.root(), args, stdin, stdout, stderr)
}

// execute runs root and turns every failure into one error object on
// stderr and an exit code: usage errors, domain errors and panics alike.
func (a *app) execute(root *cobra.Command, args []string, stdin io.Reader, stdout, stderr io.Writer) (code int) {
	root.SetArgs(args)
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	a.stdout = stdout
	defer func() {
		if r := recover(); r != nil {
			code = writeError(stderr, &domain.Error{Code: domain.CodeInternal, Message: fmt.Sprint("unexpected failure: ", r)})
		}
	}()

	if err := root.Execute(); err != nil {
		if !a.started {
			err = parserError(root, err)
		}
		return writeError(stderr, err)
	}
	return a.exit
}

// root builds the command tree; commands reach storage only through a.
func (a *app) root() *cobra.Command {
	root := &cobra.Command{
		Use:           "kravis",
		Short:         "A CRM for agents",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			a.started = true
			return a.configure(cmd)
		},
	}
	root.SetVersionTemplate("") // the version is printed as JSON below
	root.CompletionOptions.DisableDefaultCmd = true
	// Only --help prints text: the help command and cobra's completion
	// protocol, which would print text wherever the flags stand, are usage
	// errors.
	noText := func(name string) *cobra.Command {
		return &cobra.Command{
			Use: name, Hidden: true, DisableFlagParsing: true,
			RunE: func(*cobra.Command, []string) error {
				return domain.UsageError("there is no "+name+" command", "use --help, as in kravis init --help")
			},
		}
	}
	root.SetHelpCommand(noText("help"))
	root.AddCommand(noText("__complete"), noText("__completeNoDesc"))
	flags := root.PersistentFlags()
	flags.StringVar(&a.actorFlag, "actor", "", "the user who performs a write (default: KRAVIS_ACTOR, then the local configuration)")
	flags.StringVar(&a.workspaceFlag, "workspace", "", "the workspace: a folder or s3://<bucket>/<prefix> (default: KRAVIS_WORKSPACE, then the nearest folder with kravis.json)")
	flags.StringVar(&a.output, "output", "", "output format: json forces JSON on a terminal (default: a table there, JSON otherwise)")
	flags.BoolVar(&a.verbose, "verbose", false, "log what Kravis does on stderr")
	root.Flags().Bool("version", false, "print the version")
	root.RunE = func(cmd *cobra.Command, _ []string) error {
		if v, _ := cmd.Flags().GetBool("version"); v {
			return a.emit(cmd, reply{Data: map[string]any{"version": buildVersion()}})
		}
		return domain.UsageError("a command is required", "run kravis --help")
	}
	root.AddCommand(a.initCommand(), a.workspaceCommand(), a.checkCommand(), a.organizationCommand(), a.personCommand(), a.userCommand(), a.interactionCommand(), a.taskCommand(), a.dealCommand(), a.projectCommand(), a.noteCommand(), a.searchCommand(), a.changesCommand(), a.dailyCommand(), a.logCommand(), a.schemaCommand(), a.treeCommand())
	applyHelp(root)
	return root
}

// configure validates the global flags and turns logging on.
func (a *app) configure(cmd *cobra.Command) error {
	if v := os.Getenv("KRAVIS_OUTPUT"); a.output == "" && v != "" {
		a.output = v
	}
	if a.output != "" && a.output != "json" {
		return domain.InvalidFlag("output", []string{"json"}, "%q is not an output format", a.output)
	}
	if f := cmd.Flags().Lookup("workspace"); f != nil && f.Changed && a.workspaceFlag == "" {
		return &domain.Error{Code: domain.CodeInvalidValue, Message: "--workspace is empty",
			Hint: "pass a folder or s3://<bucket>/<prefix>", Details: map[string]any{"field": "workspace"}}
	}
	// The flag and KRAVIS_WORKSPACE take the same values, and fail alike.
	if given := a.given(); strings.HasPrefix(given, storage.S3Scheme) {
		if _, _, ok := storage.ParseS3URL(given); !ok {
			return &domain.Error{Code: domain.CodeInvalidValue, Message: fmt.Sprintf("%q is not a bucket URL", given),
				Hint: "use s3://<bucket>/<prefix> in --workspace or KRAVIS_WORKSPACE", Details: map[string]any{"field": "workspace"}}
		}
	}
	if a.verbose || os.Getenv("KRAVIS_LOG") == "debug" {
		a.log = slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	return nil
}

// given is the workspace named on the command line or in the environment:
// --workspace, then KRAVIS_WORKSPACE, with a folder made absolute; "" when
// neither is set.
func (a *app) given() string {
	g := a.workspaceFlag
	if g == "" {
		g = os.Getenv("KRAVIS_WORKSPACE")
	}
	if g != "" && !strings.HasPrefix(g, storage.S3Scheme) {
		if abs, err := filepath.Abs(g); err == nil {
			return abs
		}
	}
	return g
}

// find returns the folder or bucket URL of the workspace the command runs
// on, and records it and where it came from in a.location and a.source.
func (a *app) find() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	root, source, ok := workspace.Find(cwd, a.workspaceFlag, os.Getenv("KRAVIS_WORKSPACE"))
	if !ok {
		return "", domain.NoWorkspace()
	}
	a.location, a.source = root, source
	a.log.Debug("workspace folder", "root", root, "source", source)
	return root, nil
}

// open finds and opens the workspace the command runs on.
func (a *app) open() (*domain.Workspace, error) {
	root, err := a.find()
	if err != nil {
		return nil, err
	}
	c, err := a.connect(root)
	if err != nil {
		return nil, err
	}
	a.conn = c
	ws, err := domain.Open(c, a.now)
	if err != nil {
		return nil, err
	}
	a.log.Debug("workspace opened", "workspace", ws.Marker.Workspace, "timezone", ws.Config.Timezone)
	return ws, nil
}

// globalBucket warns, after a write, when the workspace is in a Global
// bucket: Tigris checks conditions against the latest version only within
// one region there, so writers far apart could lose a change. A failure to
// read the location is only logged.
func (a *app) globalBucket() []domain.Warning {
	s, ok := a.conn.(*storage.S3)
	if !ok {
		return nil
	}
	loc, err := s.Location()
	if err != nil {
		a.log.Debug("bucket location unknown", "error", err)
		return nil
	}
	if loc != "global" {
		return nil
	}
	return []domain.Warning{{Code: domain.WarnGlobalBucket,
		Message: "the workspace is in a Global bucket, where conditional writes hold only within one region: with writers in several regions, move it to a Single-region or Multi-region bucket",
		Details: map[string]any{"location": loc}}}
}

// Where an actor came from.
const (
	sourceFlag          = "flag"
	sourceEnvironment   = "environment"
	sourceConfiguration = "configuration"
)

// actor is the resolved actor of a command.
type actor struct {
	User   *domain.User
	Source string
}

// actor resolves the actor: --actor, then KRAVIS_ACTOR, then the local
// configuration of the workspace. A write passes required: with no actor it
// fails with MISSING_ACTOR. A read passes false and gets nil when there is
// none. The actor must exist and be live.
func (a *app) actor(ws *domain.Workspace, required bool) (*actor, error) {
	id, source := a.actorFlag, sourceFlag
	if id == "" {
		id, source = os.Getenv("KRAVIS_ACTOR"), sourceEnvironment
	}
	if id == "" {
		var err error
		if id, err = workspace.DefaultActor(ws.Marker.Workspace); err != nil {
			return nil, err
		}
		source = sourceConfiguration
	}
	if id == "" {
		if required {
			return nil, &domain.Error{
				Code:    domain.CodeMissingActor,
				Message: "this command writes, and no actor was given",
				Hint:    "pass --actor <user>, or set KRAVIS_ACTOR, or store a default with kravis workspace --set-actor <user>",
			}
		}
		return nil, nil
	}
	user, err := ws.Actor(id)
	if err != nil {
		return nil, err
	}
	a.log.Debug("actor", "user", user.ID, "from", source, "holder", user.Holder)
	return &actor{User: user, Source: source}, nil
}

// synonyms are flags that other products use, with a hint to Kravis's own
// term (docs/cli.md, Naming for agents).
var synonyms = map[string]string{
	"owner":    "Kravis calls the human who answers for a task its assignee: use --assignee on task commands",
	"delegate": "Kravis calls the agent that carries out a task its assigned agent: use --agent on task commands",
}

// parserError turns what cobra reports before a command runs into a usage
// error: an unknown flag is UNKNOWN_FIELD, everything else INVALID_VALUE.
func parserError(root *cobra.Command, err error) error {
	msg := err.Error()
	for _, prefix := range []string{"unknown flag: --", "unknown shorthand flag: '"} {
		if rest, ok := strings.CutPrefix(msg, prefix); ok {
			field, _, _ := strings.Cut(rest, "'")
			field, _, _ = strings.Cut(field, "=")
			hint := "run kravis --help"
			if h, ok := synonyms[field]; ok {
				hint = h
			}
			return &domain.Error{
				Code: domain.CodeUnknownField, Message: msg, Hint: hint,
				Details: map[string]any{"field": field},
			}
		}
	}
	e := &domain.Error{Code: domain.CodeInvalidValue, Message: msg, Hint: "run kravis --help"}
	if _, rest, ok := strings.Cut(msg, ` for "--`); ok {
		field, _, _ := strings.Cut(rest, `"`)
		e.Details = map[string]any{"field": field}
	}
	if strings.HasPrefix(msg, "unknown command") {
		var names []string
		for _, c := range root.Commands() {
			if !c.Hidden {
				names = append(names, c.Name())
			}
		}
		e.Details = map[string]any{"allowed": names}
	}
	return e
}
