package cli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"jdkm/internal/config"
	"jdkm/internal/link"
	"jdkm/internal/localjdk"
	"jdkm/internal/provider"
	"jdkm/internal/version"
)

// BuildInfo holds release metadata injected at build time via ldflags.
type BuildInfo struct {
	Version string
	Commit  string
	Date    string
}

// App wires together jdkm's store, provider manager, and I/O streams.
type App struct {
	Store     *config.Store
	Providers *provider.Manager
	Out       io.Writer
	Err       io.Writer
	Build     BuildInfo
}

// NewApp constructs a default App using real OS environment & stdout/stderr.
func NewApp(build BuildInfo) (*App, error) {
	store, err := config.NewStore("")
	if err != nil {
		return nil, err
	}
	return &App{
		Store:     store,
		Providers: provider.NewManager(),
		Out:       os.Stdout,
		Err:       os.Stderr,
		Build:     build,
	}, nil
}

// Run executes the CLI with the given arguments (excluding argv[0]).
func (a *App) Run(args []string) int {
	if len(args) == 0 {
		a.printHelp()
		return 0
	}

	cmd := args[0]
	rest := args[1:]

	var err error
	switch cmd {
	case "help", "--help", "-h":
		a.printHelp()
		return 0
	case "version", "--version", "-v":
		a.cmdVersion()
		return 0
	case "install", "i":
		err = a.cmdInstall(rest)
	case "uninstall", "rm", "remove", "un":
		err = a.cmdUninstall(rest)
	case "use":
		err = a.cmdUse(rest)
	case "ls", "list":
		err = a.cmdList(rest)
	case "ls-remote", "list-remote":
		err = a.cmdListRemote(rest)
	case "alias":
		err = a.cmdAlias(rest)
	case "unalias":
		err = a.cmdUnalias(rest)
	case "current":
		err = a.cmdCurrent(rest)
	case "which":
		err = a.cmdWhich(rest)
	case "exec", "run":
		return a.cmdExec(rest)
	case "env":
		err = a.cmdEnv(rest)
	case "setup":
		err = a.cmdSetup(rest)
	case "scan":
		err = a.cmdScan(rest)
	case "adopt", "import":
		err = a.cmdAdopt(rest)
	case "doctor":
		err = a.cmdDoctor(rest)
	case "vendors":
		a.cmdVendors()
		return 0
	case "cache":
		err = a.cmdCache(rest)
	default:
		fmt.Fprintf(a.Err, "Unknown command %q. Run 'jdkm --help' for usage.\n", cmd)
		return 1
	}

	if err != nil {
		fmt.Fprintf(a.Err, "Error: %v\n", err)
		return 1
	}
	return 0
}

func (a *App) resolveInstalled(rawSpec string) (config.InstalledJDK, bool /*isSystem*/, error) {
	cfg, err := a.Store.LoadConfig()
	if err != nil {
		return config.InstalledJDK{}, false, err
	}
	aliases, err := a.Store.LoadAliases()
	if err != nil {
		return config.InstalledJDK{}, false, err
	}

	specStr := strings.TrimSpace(rawSpec)
	if specStr == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return config.InstalledJDK{}, false, err
		}
		_, fileSpec, ok := version.FindProjectVersionFile(cwd)
		if !ok {
			return config.InstalledJDK{}, false, fmt.Errorf("no version specified and no .java-version or .jdkrc found")
		}
		specStr = fileSpec
	}

	// Follow alias chain with cycle protection.
	for range 8 {
		target, ok := aliases[specStr]
		if !ok {
			break
		}
		specStr = target
	}

	spec := version.ParseSpec(specStr, cfg.DefaultVendor)
	if spec.IsSystem {
		sysHome, err := a.findSystemJavaHome()
		if err != nil {
			return config.InstalledJDK{}, false, err
		}
		return config.InstalledJDK{Vendor: "system", Version: "system", Path: sysHome}, true, nil
	}

	installed, err := a.Store.ListInstalled()
	if err != nil {
		return config.InstalledJDK{}, false, err
	}
	if len(installed) == 0 {
		return config.InstalledJDK{}, false, fmt.Errorf("no JDKs installed yet (run 'jdkm install 21')")
	}

	match := findBestInstalled(installed, spec)
	if match == nil && !spec.ExplicitVendor {
		// Fall back to any vendor when the default vendor didn't match.
		anySpec := spec
		anySpec.Vendor = ""
		match = findBestInstalled(installed, anySpec)
	}
	if match == nil {
		return config.InstalledJDK{}, false, fmt.Errorf("JDK %q is not installed (run 'jdkm install %s')", rawSpec, specStr)
	}
	return *match, false, nil
}

func findBestInstalled(installed []config.InstalledJDK, spec version.Spec) *config.InstalledJDK {
	var candidates []config.InstalledJDK
	for _, jdk := range installed {
		if spec.Vendor != "" && !strings.EqualFold(jdk.Vendor, spec.Vendor) {
			continue
		}
		if spec.IsLatest || spec.IsLTS {
			candidates = append(candidates, jdk)
			continue
		}
		if version.Matches(jdk.Version, spec.Query) {
			candidates = append(candidates, jdk)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.Slice(candidates, func(i, j int) bool {
		return version.Compare(candidates[i].Version, candidates[j].Version) > 0
	})
	return &candidates[0]
}

func (a *App) findSystemJavaHome() (string, error) {
	pathEnv := os.Getenv("PATH")
	homeClean := filepath.Clean(a.Store.HomeDir) + string(os.PathSeparator)
	exeName := "java"
	if runtime.GOOS == "windows" {
		exeName = "java.exe"
	}

	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			continue
		}
		cleanDir := filepath.Clean(dir)
		if strings.HasPrefix(strings.ToLower(cleanDir), strings.ToLower(homeClean)) {
			continue
		}
		candidate := filepath.Join(cleanDir, exeName)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return localjdk.ResolveJavaHomeFromExe(candidate)
		}
	}
	return "", fmt.Errorf("no system java found on PATH outside %s", a.Store.HomeDir)
}

func (a *App) activeJDKPath() (id string, path string) {
	if active := strings.TrimSpace(os.Getenv("JDKM_ACTIVE")); active != "" {
		if jh := strings.TrimSpace(os.Getenv("JAVA_HOME")); jh != "" {
			return active, filepath.Clean(jh)
		}
	}
	target, err := link.ReadCurrentTarget(a.Store.CurrentLink)
	if err == nil && target != "" {
		rel, relErr := filepath.Rel(a.Store.VersionsDir, target)
		if relErr == nil && !strings.HasPrefix(rel, "..") {
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) == 2 {
				return parts[0] + "@" + parts[1], target
			}
		}
		return target, target
	}
	return "", ""
}

func (a *App) cmdVersion() {
	fmt.Fprintf(a.Out, "jdkm %s (%s/%s)\n", a.Build.Version, runtime.GOOS, runtime.GOARCH)
	if a.Build.Commit != "" && a.Build.Commit != "none" {
		fmt.Fprintf(a.Out, "commit: %s (%s)\n", a.Build.Commit, a.Build.Date)
	}
}

func (a *App) cmdVendors() {
	fmt.Fprintln(a.Out, "Supported JDK vendors:")
	for _, v := range version.SupportedVendors {
		fmt.Fprintf(a.Out, "  %-12s %-28s (aliases: %s)\n", v.Canonical, v.DisplayName, strings.Join(v.Aliases, ", "))
	}
}

func (a *App) printHelp() {
	fmt.Fprint(a.Out, `jdkm - Cross-platform JDK version manager (nvm-style)

Usage:
  jdkm <command> [arguments] [flags]

Commands:
  install [version]     Download and install a JDK (reads .java-version if omitted)
  uninstall <version>   Remove an installed JDK
  use [version]         Switch active JDK (per-shell with hook, or global junction/symlink)
  ls                    List installed JDKs and aliases
  ls-remote [pattern]   List available remote JDK releases
  alias [name] [ver]    List, inspect, or set aliases (including 'default')
  unalias <name>        Remove an alias
  current               Show the currently active JDK
  which [version]       Print path to java binary (or --home for JAVA_HOME)
  exec <ver> -- <cmd>   Run a command using a specific JDK without switching
  env [shell]           Print shell integration script (pwsh, powershell, bash, zsh, fish, cmd)
  setup                 Configure user JAVA_HOME and PATH for global switching
  scan                  Discover locally pre-installed JDKs on this machine
  adopt <path> [spec]   Register an existing local JDK without re-downloading
  doctor                Diagnose JAVA_HOME, PATH shadowing, and link health
  vendors               List supported JDK distributions (temurin, corretto, zulu, graalvm, ...)
  cache [dir|clear]     Show or clear the download cache
  version               Print jdkm version

Examples:
  jdkm install 21                   Install latest Eclipse Temurin JDK 21
  jdkm install corretto@17          Install latest Amazon Corretto JDK 17
  jdkm install lts                  Install latest LTS release
  jdkm use 21                       Switch to JDK 21
  jdkm alias default 21             Set JDK 21 as default
  jdkm exec 17 -- mvn test          Run Maven with JDK 17
`)
}

// RunCommandWithEnv runs an executable with JAVA_HOME and PATH updated.
func RunCommandWithEnv(jdkHome string, argv []string) int {
	binDir := filepath.Join(jdkHome, "bin")
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	env := os.Environ()
	filtered := make([]string, 0, len(env)+2)
	var oldPath string
	for _, kv := range env {
		key, val, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if strings.EqualFold(key, "JAVA_HOME") {
			continue
		}
		if strings.EqualFold(key, "PATH") {
			oldPath = val
			continue
		}
		filtered = append(filtered, kv)
	}
	newPath := binDir
	if oldPath != "" {
		newPath = binDir + string(os.PathListSeparator) + oldPath
	}
	filtered = append(filtered, "JAVA_HOME="+jdkHome, "PATH="+newPath)
	cmd.Env = filtered

	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return exitErr.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "Error running %s: %v\n", argv[0], err)
		return 1
	}
	return 0
}
