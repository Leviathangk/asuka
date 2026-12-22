// Command Asuka makes, runs and builds Asuka apps.
//
//	asuka new [--bin] <dir>                     an app, or a program (fn main); asuka pkg new: a package
//	asuka dev --target ios <dir>           build, run on the iOS simulator or an iPhone, rebuild on save
//	asuka dev --target android <dir>       build, run on an Android emulator or device, rebuild on save
//	asuka dev --target mac <dir>           build, run on this Mac, rebuild on save
//	asuka dev --target windows <dir>       build, run on this PC, rebuild on save
//	asuka dev --target linux <dir>         build, run on this Linux machine, rebuild on save
//	asuka dev --target web <dir>           build, serve and open in the browser, rebuild on save
//	asuka dev <dir>                          on macOS, Windows or Linux: run on this computer
//	asuka test [dir]                         run an app's or a package's test blocks
//	asuka run [--bin name] [dir] [-- args]   run a program on the VM; a file's tests, or show its app
//	asuka fmt [-w] [-l] [paths]              format Asuka source (.asuka files)
//	asuka doc [package] [name]               a package's documentation, as Markdown
//	asuka check [--json] [dir]               report an Asuka package's problems, each with its code
//	asuka explain [code]                     a diagnostic code's page: why, how to fix, examples
//	asuka guide                              the language on one page, for coding agents
//	asuka lsp                                the language server, for editors
//	asuka doctor [-t target]                 what this computer can build for each target, and what to install
//	asuka cache stats|clean                  the build cache's size and hits; empty it
//	asuka upgrade [version]                  replace this asuka with its latest release
package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/egoist/asuka/internal/appbuild"
	"github.com/egoist/asuka/internal/ccache"
	"github.com/egoist/asuka/internal/progress"
	"github.com/egoist/asuka/internal/selfupdate"
)

// version is the CLI's release (-ldflags -X main.version=…;
// scripts/release sets it), "dev" for a build from source.
var version = "dev"

func usage() { fmt.Fprint(progress.Stderr, usageText) }

const usageText = `usage:
  asuka new [--bin] <dir>                   make an app, or a program (a command-line tool)
  asuka dev [-t target] [flags] [dir]       run, rebuilding on save, for target: ios (the
                                            simulator), android (an emulator or device), mac,
                                            windows, linux or web (the browser); default on
                                            macOS, Windows and Linux: this computer
  asuka build [-t target] [flags] [dir]     a release build for target, likewise; a program's
                                            executable (--bin name; --target os-arch: another desktop's)
  asuka test [-run pattern] [dir]           run the test blocks of an app or a package on the fake host;
                                            --bench times its benches, --fuzz fuzzes, --cover measures
  asuka run [--bin name] [dir] [-- args]    run a program's main, with its arguments; a file without
                                            one: its test blocks, and what its app shows
  asuka publish -t target [flags] [dir]
                                            a release build, uploaded to TestFlight or Google Play;
                                            mac, windows, linux: its update, to asuka.toml's updates
  asuka update keygen                       make the key pair that signs a desktop app's updates
  asuka linux keygen                        make the OpenPGP key that signs a Linux app's .rpm and repositories
  asuka platform generate [--check] [dir]   a platform package's glue to its targets' code (Swift, Kotlin, JavaScript, C)
  asuka platform add <target> [dir]         a target's project for a platform package that has others
  asuka generate [dir]                      write the functions of the app's catalogs
  asuka i18n init|add|check                 start, add languages to, and check the catalogs
  asuka fmt [-w] [-l] [paths]               format Asuka source (.asuka files) in its canonical form
  asuka doc [package] [name]                a package's documentation (std/time, platform/camera, ./util), as Markdown
  asuka add <repository>[@version]          add a package (its files' hash too), and say if it's pure
  asuka remove <name>                       remove dependencies
  asuka update [name] [--yes]               the dependencies' newer versions (--yes writes them)
  asuka fetch [dir]                         fetch every dependency into the build cache (CI)
  asuka pkg new|check|publish [dir]         make, check, or publish (tag and push) a package
  asuka cache stats|clean                   the build cache's size and hits; empty it
  asuka doctor [-t target] [--json]        what this computer can build and run for each target, and what to install
  asuka version                             print the CLI's version
  asuka upgrade [version]                   replace this asuka with its latest release (or version)
  asuka check [--json] [dir]                report an Asuka package's problems (file:line:col: error[code]: message)
  asuka explain [code]                      print a diagnostic code's page: why, how to fix, a wrong and a right program
  asuka guide                               print the language on one page, the workflow and every code, for coding agents
  asuka lsp                                 run the language server, for editors (LSP on stdio)

asuka <command> --help lists its flags.
`

func main() {
	stopProfile := startProfile()
	exit := func(code int) {
		stopProfile()
		os.Exit(code)
	}
	if runtime.GOOS == "darwin" && runtime.GOARCH == "amd64" {
		fmt.Fprintln(progress.Stderr, "asuka: Asuka develops on Macs with Apple silicon, not Intel Macs (the apps it builds run on both: asuka build --arch amd64)")
		exit(1)
	}
	if len(os.Args) < 2 {
		usage()
		exit(2)
	}
	tuneGC(os.Args[1])
	if os.Args[1] != "lsp" {
		// What it compiles and fetches, drawn while it does (a terminal's).
		progress.Enable(os.Stderr)
	}
	checker := startUpdateCheck(os.Args[1])
	var err error
	switch os.Args[1] {
	case "new":
		err = cmdNew(os.Args[2:])
	case "dev":
		err = cmdDev(os.Args[2:])
	case "build":
		err = cmdBuild(os.Args[2:])
	case "publish":
		err = cmdPublish(os.Args[2:])
	case "generate":
		err = cmdGenerate(os.Args[2:])
	case "i18n":
		err = cmdI18n(os.Args[2:])
	case "update":
		err = cmdUpdate(os.Args[2:])
	case "linux":
		err = cmdLinux(os.Args[2:])
	case "platform":
		err = cmdPlatform(os.Args[2:])
	case "test":
		err = cmdTest(os.Args[2:])
	case "run":
		err = cmdRun(os.Args[2:])
	case "fmt":
		err = cmdFmt(os.Args[2:])
	case "doc":
		err = cmdDoc(os.Args[2:])
	case "add":
		err = cmdAdd(os.Args[2:])
	case "remove":
		err = cmdRemove(os.Args[2:])
	case "fetch":
		err = cmdFetch(os.Args[2:])
	case "pkg":
		err = cmdPkg(os.Args[2:])
	case "version", "--version":
		fmt.Fprintln(progress.Stdout, "asuka", version)
		sayUpdate(checker)
		return
	case "upgrade":
		err = cmdUpgrade(os.Args[2:])
	case "_update-check":
		// The day's check, started by another asuka (startUpdateCheck).
		selfupdate.Check(updateCheckFile(), time.Now())
		return
	case "check":
		err = cmdCheck(os.Args[2:])
	case "explain":
		err = cmdExplain(os.Args[2:])
	case "doctor":
		err = cmdDoctor(os.Args[2:])
	case "guide":
		err = cmdGuide(os.Args[2:])
	case "cache":
		err = cmdCache(os.Args[2:])
	case "prebuilt":
		// A release's: what it carries prebuilt (scripts/release).
		err = cmdPrebuilt(os.Args[2:])
	case "lsp":
		err = cmdLSP(os.Args[2:])
	case "-h", "--help", "help":
		usage()
		stopProfile()
		return
	default:
		fmt.Fprintf(progress.Stderr, "asuka: there's no command %s%s; asuka --help lists them\n", os.Args[1], nearCommand(os.Args[1]))
		exit(2)
	}
	ccache.Flush() // the build cache's counts; it's trimmed to its cap
	sayUpdate(checker)
	if errors.Is(err, errHelp) {
		stopProfile()
		return
	}
	if errors.Is(err, errReported) {
		exit(1)
	}
	var code exitCode
	if errors.As(err, &code) {
		exit(int(code))
	}
	if err != nil {
		fmt.Fprintln(progress.Stderr, "asuka:", err)
		exit(1)
	}
	stopProfile()
}

// otherCommands are other tools' names of asuka's commands.
var otherCommands = map[string]string{
	"init": "new", "create": "new", "start": "dev", "serve": "dev", "watch": "dev",
	"format": "fmt", "lint": "check", "typecheck": "check", "docs": "doc",
	"install": "add", "get": "add", "uninstall": "remove", "rm": "remove", "deploy": "publish", "release": "publish",
}

// nearCommand is " (did you mean asuka build?)" for a name another
// tool's command has or close to one of asuka's, else "".
func nearCommand(name string) string {
	best, bestD := otherCommands[name], 3
	if best == "" {
		for _, l := range strings.Split(usageText, "\n") {
			c, ok := strings.CutPrefix(l, "  asuka ")
			if !ok {
				continue
			}
			c, _, _ = strings.Cut(c, " ")
			if d := editDistance(name, c); d < bestD && d < len(name) {
				best, bestD = c, d
			}
		}
	}
	if best == "" {
		return ""
	}
	return " (did you mean asuka " + best + "?)"
}

// tuneGC lets a command that runs once and exits (check, build, test,
// fmt, ...) leave its garbage: it collects only past a gigabyte of heap
// (a compile's is tens of megabytes), where collecting as it goes cost a
// check a third of its time. What runs on (dev, the language server)
// keeps Go's default, as does a GOGC or GOMEMLIMIT the user sets.
func tuneGC(cmd string) {
	if os.Getenv("GOGC") != "" || os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	switch cmd {
	case "dev", "lsp":
		return
	}
	debug.SetMemoryLimit(1 << 30)
	debug.SetGCPercent(-1)
}

// startProfile profiles the CLI as ASUKA_CPUPROFILE and ASUKA_MEMPROFILE
// name files to write (go tool pprof reads them): where asuka check,
// build, test and the language server spend their time and memory. What
// it returns writes them.
func startProfile() func() {
	cpu, mem := os.Getenv("ASUKA_CPUPROFILE"), os.Getenv("ASUKA_MEMPROFILE")
	if cpu == "" && mem == "" {
		return func() {}
	}
	var f *os.File
	if cpu != "" {
		var err error
		if f, err = os.Create(cpu); err == nil {
			err = pprof.StartCPUProfile(f)
		}
		if err != nil {
			fmt.Fprintln(progress.Stderr, "asuka: ASUKA_CPUPROFILE:", err)
		}
	}
	if mem != "" {
		runtime.MemProfileRate = 4096
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			if f != nil {
				pprof.StopCPUProfile()
				f.Close()
			}
			if mem != "" {
				if m, err := os.Create(mem); err == nil {
					pprof.Lookup("allocs").WriteTo(m, 0)
					m.Close()
				}
			}
		})
	}
}

type devOptions struct {
	platform  string
	port      int  // web: the dev server's port
	lan       bool // web: served to the network too, for phones
	noOpen    bool // web: don't open the browser
	device    string
	team      string // iOS: the team that signs for a device
	once      bool
	verbose   bool
	lang, dir string
	debugPort int    // the debug adapter's port (0: 8791, else a free one)
	bin       string // a program of asuka.toml's [bin.<name>]
	flows     []flow // asuka test --gui's: run once it's loaded, then stop
}

func devFlags(o *devOptions) *flagSet {
	fs := newFlagSet("dev", "[dir] [-- args...]")
	fs.about = "Runs the app, and runs it again with each change you save. A program (fn main,\n" +
		"or --bin) runs on the VM with the arguments after --, again with each change."
	fs.String(&o.bin, "bin", 0, "", "run the `program` asuka.toml's [bin.<name>] names, instead of the app")
	targetFlag(fs, &o.platform, []string{platformIOS, platformAndroid, platformMac, platformWindows, platformLinux, platformWeb, platformTVOS, platformWatchOS, platformWearOS,
		platformIOS + "," + platformAndroid, platformAndroid + "," + platformIOS},
		"the `target` to run on: ios (the simulator, or an iPhone with --device), android (a device or emulator, a TV's too), tvos (an Apple TV simulator), watchos (an Apple Watch simulator), wearos (a Wear OS emulator or watch), ios,android (both phones at once, each save on each), mac (this Mac), windows (this PC), linux (this Linux machine, or ASUKA_LINUX_RUN's), or web (the browser: the core as WebAssembly, the views the page's DOM); default on macOS, Windows and Linux: this computer")
	fs.Int(&o.port, "port", 0, 0, "web: the dev server's `port` (default 8790, or a free one)")
	fs.Bool(&o.lan, "lan", 0, "web: serve to this network too (a phone's browser), not only this machine")
	fs.Bool(&o.noOpen, "no-open", 0, "web: don't open the page in the browser")
	fs.String(&o.device, "device", 'd', "", "iOS: a simulator's or a connected iPhone's or iPad's name or UDID, or iphone for the one connected (default: the booted simulator, else the newest iPhone simulator); Android and Wear OS: adb serial or AVD name (default: the first running, else an AVD's, a watch's for Wear OS)")
	fs.String(&o.team, "team", 0, "", "iOS, on a device: the Apple Developer `team` ID that signs the player and the app (default: ASUKA_TEAM_ID, asuka.toml's ios.team, else the keychain's one Apple Development team)")
	fs.Bool(&o.once, "once", 0, "build and launch the app, and return once it runs (it keeps running), without watching for changes")
	fs.String(&o.lang, "lang", 0, "", "show this `language` for this run, as de or zh-Hans, or a pseudo locale: en-XA (accented, a third longer) or ar-XB (right to left)")
	fs.String(&o.dir, "dir", 0, "", "lay the app out in this `direction` for this run, rtl or ltr, whatever its language")
	fs.Int(&o.debugPort, "debug-port", 0, 0, "the `port` on this computer an editor's debugger attaches to (the Debug Adapter Protocol; default 8791, or a free one); not on the web")
	fs.Bool(&o.verbose, "verbose", 'v', "print the commands asuka runs")
	variantFlags(fs)
	return fs
}

func cmdDev(args []string) error {
	var o devOptions
	var progArgs []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, progArgs = args[:i], args[i+1:]
	}
	fs := devFlags(&o)
	if err := fs.parse(args); err != nil {
		return err
	}
	if err := setDevLocale(o.lang, o.dir); err != nil {
		return err
	}
	appbuild.Debug = true
	if err := useVariant(); err != nil {
		return err
	}
	dir := "."
	if fs.Arg(0) != "" {
		dir = fs.Arg(0)
	}
	stop := make(chan os.Signal, 1)
	// SIGHUP: its terminal closed (an editor's, which started it to
	// debug the app): it stops the player as Ctrl-C does.
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	if o.bin != "" || (o.platform == "" && isProgramDir(dir)) {
		return devProgram(dir, o.bin, progArgs, stop)
	}
	// An app reloads as it's saved: compiled as quickly as it can be.
	appbuild.DevNoOptimize = true
	if o.debugPort < 0 || o.debugPort > 65535 {
		return fmt.Errorf("--debug-port %d: a port, 1 to 65535", o.debugPort)
	}
	devDebugPort = o.debugPort
	if o.platform == "" {
		if o.platform = thisComputer(); o.platform == "" {
			return errors.New("pick a target: asuka dev --target ios|android|web <dir>")
		}
	}
	return devOn(dir, &o, stop)
}

// devOn runs the app on o's platform's player, as asuka dev does (the
// phones' together: ios,android).
func devOn(dir string, o *devOptions, stop chan os.Signal) error {
	if ps, err := phonePlatforms(o.platform); err != nil {
		return err
	} else if ps != nil {
		return devPhones(dir, o, ps, stop)
	}
	switch o.platform {
	case platformWeb:
		return devWeb(dir, o, stop)
	case platformMac, platformWindows, platformLinux:
		return devDesktop(dir, o, stop, o.platform)
	case platformAndroid:
		return devAndroid(dir, o, stop)
	case platformTVOS:
		return devTVOS(dir, o, stop)
	case platformWatchOS:
		return devWatchOS(dir, o, stop)
	case platformWearOS:
		return devWearOS(dir, o, stop)
	}
	return devIOS(dir, o, stop)
}
