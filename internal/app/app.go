// Package app parses flags, wires the loader/aligner/inspector/printer, and
// orchestrates a structalign run.
package app

import (
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"github.com/peczenyj/structalign/internal/align"
	"github.com/peczenyj/structalign/internal/config"
	"github.com/peczenyj/structalign/internal/layout"
	"github.com/peczenyj/structalign/internal/loader"
	"github.com/peczenyj/structalign/internal/match"
	"github.com/peczenyj/structalign/internal/ui"
	"github.com/peczenyj/structalign/pkg/common"
)

// version is stamped at release time via -ldflags "-X ...app.version=...".
var version = "dev"

// resolveVersion returns the version to print for -version. A GoReleaser build
// stamps `version` via -ldflags; for a `go install <module>@vX.Y.Z` build that
// stamp is absent (still "dev"), so fall back to the module version embedded in
// the build info.
func resolveVersion() string {
	if version != "dev" {
		return version
	}

	if info, ok := debug.ReadBuildInfo(); ok {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}

	return version
}

// App holds the injectable dependencies and output streams.
type App struct {
	Loader    common.Loader
	Aligner   common.Aligner
	Inspector common.Inspector
	Stdout    io.Writer
	Stderr    io.Writer
}

// New returns an App wired with the production implementations.
func New(stdout, stderr io.Writer) *App {
	return &App{
		Aligner:   align.New(),
		Inspector: layout.New(),
		Stdout:    stdout,
		Stderr:    stderr,
	}
}

type options struct {
	diff            common.DiffStyle
	format          common.Format
	width           int
	colorize        common.Colorize
	typeFilter      string
	inspect         bool
	verbose         bool
	tags            bool
	showVersion     bool
	exclude         string
	tests           bool
	generated       bool
	skipCachePadded bool
	summary         bool
	sort            bool
	threshold       int
	showNolint      bool
	nolintLinters   string
	noRC            bool
}

// savings is the absolute bytes a finding saves, or 0 when sizes are unknown or
// the proposed layout is not smaller. Shared by -summary (and, later, -sort and
// -threshold).
func savings(f common.Finding) int64 {
	if f.OldSize > 0 && f.NewSize > 0 && f.NewSize < f.OldSize {
		return f.OldSize - f.NewSize
	}

	return 0
}

// Process exit codes.
const (
	exitOK       = 0 // nothing to report
	exitFindings = 1 // diff mode found at least one reordering
	exitUsage    = 2 // usage or load error
)

// Run parses args (excluding argv[0]) and executes. Returns the process exit
// code: 1 when diff-mode findings exist, 2 on usage/load error, else 0.
func (a *App) Run(args []string) int {
	var opt options

	fs := a.newFlagSet(&opt)

	if a.rejectFix(args) {
		return exitUsage
	}

	// Easter-egg theme flags: -cga/-green/-amber select a retro palette. Like
	// -fix, they are caught before parsing and stripped from args, so they stay
	// invisible in -help and never trip "flag provided but not defined".
	// Also peeks at -no-rc so RC loading (which precedes fs.Parse) can honor it;
	// the flag itself is still registered with fs so fs.Parse binds opt.noRC and
	// -h lists it like any other config flag.
	themeName, noRC, args := a.scanEarlyFlags(args)

	// Apply configuration layers as defaults.
	if !noRC {
		a.applyRC(fs)
	}

	a.applyEnv(fs)

	if err := fs.Parse(args); err != nil {
		return exitUsage
	}

	if opt.showVersion {
		fmt.Fprintln(a.Stdout, resolveVersion())

		return exitOK
	}

	if fs.NArg() == 0 {
		fs.Usage()

		return exitUsage
	}

	excludeRE, err := regexp.Compile(opt.exclude)
	if err != nil {
		fmt.Fprintf(a.Stderr, "structalign: invalid -exclude regexp: %v\n", err)

		return exitUsage
	}

	printer := a.newPrinter(&opt, themeName)

	targets, err := a.load(&opt, fs.Args())
	if err != nil {
		fmt.Fprintf(a.Stderr, "structalign: %v\n", err)

		return exitUsage
	}

	findings, layouts := a.analyze(targets, &opt, excludeRE)
	findings, layouts = refine(&opt, findings, layouts)

	total := a.render(printer, &opt, findings, layouts)
	if total > 0 && !opt.inspect {
		return exitFindings
	}

	return exitOK
}

// newFlagSet registers every flag on a fresh FlagSet bound to opt.
func (a *App) newFlagSet(opt *options) *flag.FlagSet {
	fs := flag.NewFlagSet("structalign", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)

	opt.diff = common.DiffUnified // zero value is DiffUnified; set for clarity
	fs.Var(&opt.diff, "diff", fmt.Sprintf("diff style: %s (default %q)", opt.diff.Type(), opt.diff.String()))

	opt.format = common.FormatText // zero value is FormatText; set for clarity
	fs.Var(&opt.format, "format",
		fmt.Sprintf("output format: %s (default %q)", opt.format.Type(), opt.format.String()))
	fs.IntVar(&opt.width, "width", 0, "column width per side for -diff=side (0 = auto from terminal)")

	opt.colorize = common.ColorizeAuto // zero value is ColorizeAuto; set for clarity
	fs.Var(&opt.colorize, "color",
		fmt.Sprintf("colorize: %s (default %q)", opt.colorize.Type(), opt.colorize.String()))
	fs.StringVar(&opt.typeFilter, "type", "",
		"only consider named structs matching this comma-separated list of glob patterns; empty means all")
	fs.BoolVar(&opt.inspect, "inspect", false, "inspect layout instead of diffing")
	fs.BoolVar(&opt.verbose, "verbose", false, "in -inspect mode, show padding on its own _ line")
	fs.BoolVar(&opt.tags, "tags", false, "preserve struct field tags in output (default: strip them)")
	fs.BoolVar(&opt.showVersion, "version", false, "print version and exit")
	fs.StringVar(&opt.exclude, "exclude", "^unsafe$|^builtin$", "exclude packages whose import path matches this regexp")
	fs.BoolVar(&opt.tests, "tests", false, "also analyze _test.go files")
	fs.BoolVar(&opt.generated, "generated", false,
		"also analyze generated files (// Code generated ... DO NOT EDIT.)")
	fs.BoolVar(&opt.skipCachePadded, "skip-cache-padded", false,
		"skip structs containing a golang.org/x/sys/cpu.CacheLinePad field")
	fs.BoolVar(&opt.summary, "summary", false, "in diff mode, print a one-line summary after the diffs")
	fs.BoolVar(&opt.sort, "sort", false,
		"present results largest-first (diff: by bytes saved; inspect: by struct size)")
	fs.IntVar(&opt.threshold, "threshold", 0, "in diff mode, only show structs that save at least this many bytes")
	fs.BoolVar(&opt.showNolint, "show-nolint", false,
		"show structs even when their type carries a recognized //nolint directive")
	fs.StringVar(&opt.nolintLinters, "nolint-linters", "fieldalignment",
		"comma-separated //nolint tokens that suppress a finding (bare //nolint always counts)")
	fs.BoolVar(&opt.noRC, "no-rc", false, "skip loading .structalignrc files")
	fs.Usage = func() { a.usage(fs) }

	return fs
}

// usage prints the -help text followed by the flag defaults.
func (a *App) usage(fs *flag.FlagSet) {
	fmt.Fprint(a.Stderr, //nolint:errcheck // usage text is best-effort, like the fmt.Fprintf/Fprintln writes
		"structalign: show how a struct's fields could be reordered to use less memory\n\n",
		"usage: structalign [flags] [packages]\n\n",
		"structalign is a read-only companion to fieldalignment: it prints the\n",
		"reordered struct plus a diff (or, with -inspect, a struct's memory layout)\n",
		"for review, and never edits files. The analysis matches fieldalignment\n",
		"exactly; for an in-place rewrite, use fieldalignment itself.\n\n",
		"packages are whatever the go tool understands: ./..., import paths,\n",
		"directories, or single .go files. Generated and _test.go files are skipped\n",
		"unless -generated / -tests are given; only named structs are considered (a\n",
		"non-empty -type also skips anonymous structs and struct literals).\n\n",
		"In diff mode structalign exits 1 when any reordering is found and 0\n",
		"otherwise, so it can gate CI; -inspect always exits 0. Note the most\n",
		"compact ordering is not always the most efficient — beware false sharing\n",
		"(see -skip-cache-padded).\n\n",
		"examples:\n",
		"  structalign ./...                          scan every package in the module\n",
		"  structalign -diff=side -summary ./...      side-by-side diff plus a total\n",
		"  structalign -inspect -type=Config ./pkg    one struct's per-field layout\n",
		"  structalign -format=json ./...             machine-readable findings\n\n",
		"flags:\n")
	fs.PrintDefaults()
}

// rejectFix reports whether args ask for -fix, after explaining why not.
//
// Easter egg: fieldalignment has -fix; structalign deliberately only prints
// suggestions and never edits files. Caught before parsing, so -fix is never
// a registered flag and stays invisible in -help.
func (a *App) rejectFix(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			break
		}

		if arg == "-fix" || arg == "--fix" {
			fmt.Fprintln(a.Stderr,
				"structalign: sorry, I don't do -fix — I only print the reordering, never touch your files.")
			fmt.Fprintln(a.Stderr, "For an in-place rewrite, use fieldalignment -fix.")

			return true
		}
	}

	return false
}

// applyRC applies the .structalignrc layers (home, then working directory) as
// flag defaults.
func (a *App) applyRC(fs *flag.FlagSet) {
	home, _ := os.UserHomeDir()

	cwd, _ := os.Getwd()
	for k, v := range config.Load(home, cwd) {
		// Silently ignore keys that don't map to a flag: this covers the
		// documented "theme is not an RC key" exclusion as well as typos,
		// so a stray key never surfaces a "no such flag" warning. A key
		// that *is* a flag but gets a bad value still warns below.
		if fs.Lookup(k) == nil {
			continue
		}

		if err := setLayer(fs, k, v); err != nil {
			fmt.Fprintf(a.Stderr, "structalign: config: %s: %v\n", k, err)
		}
	}
}

// applyEnv applies the STRUCTALIGN_* environment variables as flag defaults.
func (a *App) applyEnv(fs *flag.FlagSet) {
	fs.VisitAll(func(f *flag.Flag) {
		if val := os.Getenv(config.EnvName(f.Name)); val != "" {
			if err := setLayer(fs, f.Name, val); err != nil {
				fmt.Fprintf(a.Stderr, "structalign: env: %s: %v\n", f.Name, err)
			}
		}
	})
}

// newPrinter builds the printer from the parsed options and the theme chosen
// by an easter-egg flag (empty: STRUCTALIGN_THEME, else the default theme).
func (a *App) newPrinter(opt *options, themeName string) *ui.Printer {
	width := opt.width
	if width <= 0 {
		width = ui.ResolveWidth(stdoutFile(a.Stdout))
	}

	// Resolve the theme: egg flag wins over STRUCTALIGN_THEME, else default.
	if themeName == "" {
		themeName = os.Getenv("STRUCTALIGN_THEME")
	}

	theme := ui.DefaultTheme()

	if themeName != "" && themeName != "default" {
		if th, ok := ui.ThemeByName(themeName); ok {
			theme = th
		} else {
			fmt.Fprintf(a.Stderr, "structalign: unknown theme %q, using default\n", themeName)
		}
	}

	return &ui.Printer{
		Out:   a.Stdout,
		Err:   a.Stderr,
		Color: ui.WantColor(opt.colorize, stdoutFile(a.Stdout)),
		Width: width,
		Theme: theme,
	}
}

// load resolves the package patterns into targets, sorted by package path.
func (a *App) load(opt *options, patterns []string) ([]common.Target, error) {
	ld := a.Loader
	if ld == nil {
		ld = loader.New(opt.tests)
	}

	targets, err := ld.Load(patterns...)
	if err != nil {
		//nolint:wrapcheck // printed as is after "structalign: ": wrapping would change the CLI's error text
		return nil, err
	}

	slices.SortFunc(targets, func(a, b common.Target) int {
		return strings.Compare(a.PkgPath, b.PkgPath)
	})

	return targets, nil
}

// analyze runs the aligner (diff mode) or the inspector (-inspect) over every
// target that is not excluded, reporting per-package errors on Stderr.
func (a *App) analyze(
	targets []common.Target, opt *options, excludeRE *regexp.Regexp,
) (allFindings []common.Finding, allLayouts []common.Layout) {
	o := common.Options{
		Patterns:         match.ParsePatterns(opt.typeFilter),
		KeepTags:         opt.tags,
		IncludeGenerated: opt.generated,
		SkipCachePadded:  opt.skipCachePadded,
		RespectNolint:    !opt.showNolint,
	}

	for _, t := range targets {
		if opt.exclude != "" && excludeRE.MatchString(t.PkgPath) {
			continue
		}

		for _, e := range t.Errors {
			fmt.Fprintf(a.Stderr, "structalign: %s: %v\n", t.PkgPath, e)
		}

		if t.Types == nil || t.Sizes == nil {
			continue
		}

		// A fresh slice per target, as each call may keep its options.
		o.NolintLinters = match.SplitCSV(opt.nolintLinters)

		if opt.inspect {
			allLayouts = append(allLayouts, a.Inspector.Layouts(t, o)...)

			continue
		}

		findings, ferr := a.Aligner.Findings(t, o)
		if ferr != nil {
			fmt.Fprintf(a.Stderr, "structalign: %s: %v\n", t.PkgPath, ferr)

			continue
		}

		allFindings = append(allFindings, findings...)
	}

	return allFindings, allLayouts
}

// refine applies -threshold (diff mode only) and -sort to the results.
func refine(
	opt *options, findings []common.Finding, layouts []common.Layout,
) ([]common.Finding, []common.Layout) {
	if !opt.inspect && opt.threshold > 0 {
		minSavings := int64(opt.threshold)

		kept := findings[:0]
		for _, f := range findings {
			if savings(f) >= minSavings {
				kept = append(kept, f)
			}
		}

		findings = kept
	}

	if opt.sort {
		if opt.inspect {
			slices.SortStableFunc(layouts, func(a, b common.Layout) int {
				return cmp(b.Total, a.Total)
			})
		} else {
			slices.SortStableFunc(findings, func(a, b common.Finding) int {
				return cmp(savings(b), savings(a))
			})
		}
	}

	return findings, layouts
}

// render prints the results in the chosen format and returns how many structs
// were reported.
func (a *App) render(
	printer *ui.Printer, opt *options, findings []common.Finding, layouts []common.Layout,
) int {
	if opt.format == common.FormatJSON {
		if opt.inspect {
			printer.RenderJSON(resolveVersion(), true, nil, layouts, opt.tags)

			return len(layouts)
		}

		printer.RenderJSON(resolveVersion(), false, findings, nil, opt.tags)

		return len(findings)
	}

	var total int
	if opt.inspect {
		total = printer.RenderLayouts(layouts, opt.verbose, opt.tags)
	} else {
		total = printer.RenderFindings(findings, opt.diff)
	}

	if opt.summary && !opt.inspect {
		var bytesSaved int64
		for _, f := range findings {
			bytesSaved += savings(f)
		}

		printer.RenderSummary(total, bytesSaved)
	} else if total == 0 {
		if opt.inspect {
			fmt.Fprintln(a.Stderr, "structalign: no matching structs found")
		} else {
			fmt.Fprintln(a.Stderr, "structalign: no struct reorderings found")
		}
	}

	return total
}

// setLayer applies one configuration layer's value (RC file or environment) to
// the named flag. On an invalid value it restores the flag's previous value,
// because the flag.Value implementations (the standard ones and enumer's)
// assign before they report the error, which would otherwise reset a valid
// lower-layer value to the zero value.
func setLayer(fs *flag.FlagSet, name, value string) error {
	f := fs.Lookup(name)
	if f == nil {
		//nolint:wrapcheck // the flag package's message is printed as is: wrapping would change the CLI's warning text
		return fs.Set(name, value) // reports "no such flag"
	}

	prev := f.Value.String()
	if err := fs.Set(name, value); err != nil {
		_ = f.Value.Set(prev) // prev came from String, so it parses back

		//nolint:wrapcheck // the flag package's message is printed as is: wrapping would change the CLI's warning text
		return err
	}

	return nil
}

func cmp[T ~int | ~int64](a, b T) int {
	if a < b {
		return -1
	}

	if a > b {
		return 1
	}

	return 0
}

var eggRE = regexp.MustCompile(`^--?([^=]+)(?:=(.*))?$`)

// scanEarlyFlags peeks at args ahead of fs.Parse for two reasons: the
// retro-theme "easter egg" flags (-cga/-green/-amber) are not registered with
// the FlagSet (they stay invisible in -help) and must be stripped so fs.Parse
// doesn't reject them; and -no-rc must be known before RC loading runs.
// Returns the chosen theme name, whether RC loading is disabled, and the args
// slice. The egg flags are stripped; -no-rc is left in place so fs.Parse can
// also bind it to opt.noRC. Stops at the first "--" separator.
//
// Values are read as flag.Parse reads booleans (strconv.ParseBool), and an
// explicit -no-rc on the command line, true or false, overrides
// STRUCTALIGN_NO_RC, keeping the CLI > env precedence.
func (a *App) scanEarlyFlags(args []string) (theme string, noRC bool, filtered []string) {
	noRC, _ = strconv.ParseBool(os.Getenv("STRUCTALIGN_NO_RC"))
	filtered = make([]string, 0, len(args))

	afterDD := false
	for _, arg := range args {
		if afterDD || arg == "--" {
			afterDD = true

			filtered = append(filtered, arg)

			continue
		}

		if m := eggRE.FindStringSubmatch(arg); m != nil {
			name := m[1]

			on, set := boolArg(arg, m[2])
			if name == "no-rc" {
				if set {
					noRC = on
				}

				filtered = append(filtered, arg)

				continue
			}

			if name == "cga" || name == "green" || name == "amber" {
				if on {
					theme = name
				}

				continue
			}
		}

		filtered = append(filtered, arg)
	}

	return theme, noRC, filtered
}

// boolArg reads a boolean flag argument the way flag.Parse does: a bare
// "-name" is true, and "-name=value" takes strconv.ParseBool(value). set is
// false when the value does not parse (fs.Parse then reports the error).
func boolArg(arg, value string) (on, set bool) {
	if !strings.Contains(arg, "=") {
		return true, true
	}

	on, err := strconv.ParseBool(value)

	return on, err == nil
}

// stdoutFile returns the *os.File behind w for terminal queries, or nil when
// w is not a file (e.g. a test buffer); WantColor and ResolveWidth both
// handle nil by falling back to safe defaults (no color, 80-column width).
func stdoutFile(w io.Writer) *os.File {
	if f, ok := w.(*os.File); ok {
		return f
	}

	return nil
}
