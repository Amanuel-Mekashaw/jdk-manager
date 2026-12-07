package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"jdkm/internal/archive"
	"jdkm/internal/config"
	jenv "jdkm/internal/env"
	"jdkm/internal/link"
	"jdkm/internal/localjdk"
	"jdkm/internal/provider"
	"jdkm/internal/shell"
	"jdkm/internal/version"
)

func (a *App) cmdInstall(args []string) error {
	var rawSpec, vendorFlag, osFlag, archFlag, libcFlag string
	var ltsOnly, reinstall, useAfter, noCache bool

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--lts":
			ltsOnly = true
		case arg == "--reinstall" || arg == "-f":
			reinstall = true
		case arg == "--use":
			useAfter = true
		case arg == "--no-cache":
			noCache = true
		case arg == "--vendor" && i+1 < len(args):
			i++
			vendorFlag = args[i]
		case strings.HasPrefix(arg, "--vendor="):
			vendorFlag = strings.TrimPrefix(arg, "--vendor=")
		case arg == "--os" && i+1 < len(args):
			i++
			osFlag = args[i]
		case strings.HasPrefix(arg, "--os="):
			osFlag = strings.TrimPrefix(arg, "--os=")
		case arg == "--arch" && i+1 < len(args):
			i++
			archFlag = args[i]
		case strings.HasPrefix(arg, "--arch="):
			archFlag = strings.TrimPrefix(arg, "--arch=")
		case arg == "--libc" && i+1 < len(args):
			i++
			libcFlag = args[i]
		case strings.HasPrefix(arg, "--libc="):
			libcFlag = strings.TrimPrefix(arg, "--libc=")
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown flag %q", arg)
		default:
			if rawSpec != "" {
				return fmt.Errorf("unexpected extra argument %q", arg)
			}
			rawSpec = arg
		}
	}

	unlock, err := a.Store.AcquireLock()
	if err != nil {
		return err
	}
	defer unlock()

	cfg, err := a.Store.LoadConfig()
	if err != nil {
		return err
	}
	if err := a.Store.EnsureDirs(); err != nil {
		return err
	}

	if rawSpec == "" && !ltsOnly {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		if fPath, fSpec, ok := version.FindProjectVersionFile(cwd); ok {
			fmt.Fprintf(a.Out, "Found %s (%s)\n", fPath, fSpec)
			rawSpec = fSpec
		} else {
			return fmt.Errorf("specify a JDK version (e.g. 'jdkm install 21', 'jdkm install corretto@17', or 'jdkm install --lts')")
		}
	}

	spec := version.ParseSpec(rawSpec, cfg.DefaultVendor)
	if vendorFlag != "" {
		if info, ok := version.NormalizeVendor(vendorFlag); ok {
			spec.Vendor = info.Canonical
		} else {
			spec.Vendor = strings.ToLower(vendorFlag)
		}
	}
	if ltsOnly {
		spec.IsLTS = true
		if rawSpec == "" {
			spec.Query = "lts"
		}
	}

	fmt.Fprintf(a.Out, "Resolving %s JDK (%s)...\n", spec.Vendor, spec.Query)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	rel, err := a.Providers.ResolveRelease(ctx, provider.Query{
		Vendor:  spec.Vendor,
		Pattern: spec.Query,
		OS:      osFlag,
		Arch:    archFlag,
		LibC:    libcFlag,
		LTSOnly: ltsOnly,
	})
	if err != nil {
		return err
	}

	destDir := a.Store.VersionDir(rel.Vendor, rel.Version)
	if !reinstall {
		if _, err := os.Stat(config.JavaExecutablePath(destDir)); err == nil {
			fmt.Fprintf(a.Out, "%s@%s is already installed at %s\n", rel.Vendor, rel.Version, destDir)
			if useAfter {
				return a.activateGlobal(rel.Vendor+"@"+rel.Version, destDir)
			}
			return nil
		}
	}

	filename := rel.Filename
	if filename == "" {
		ext := "tar.gz"
		if rel.ArchiveType == "zip" {
			ext = "zip"
		}
		filename = fmt.Sprintf("%s-%s-%s-%s.%s", rel.Vendor, rel.Version, rel.OS, rel.Arch, ext)
	}
	cachePath := filepath.Join(a.Store.CacheDir, filename)

	fmt.Fprintf(a.Out, "Installing %s@%s (%s/%s)\n", rel.Vendor, rel.Version, rel.OS, rel.Arch)
	dlCtx, dlCancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer dlCancel()

	if err := archive.DownloadAndVerify(dlCtx, provider.NewHTTPClient(), rel.DownloadURL, cachePath, rel.SHA256, a.Out); err != nil {
		return err
	}
	if rel.SHA256 != "" {
		fmt.Fprintln(a.Out, "Verified SHA-256 checksum.")
	}

	fmt.Fprintf(a.Out, "Extracting to %s...\n", destDir)
	if err := archive.Extract(cachePath, rel.ArchiveType, destDir); err != nil {
		return err
	}
	if noCache {
		_ = os.Remove(cachePath)
	}

	installedID := rel.Vendor + "@" + rel.Version
	fmt.Fprintf(a.Out, "Installed %s\n", installedID)

	// Automatically set default alias & current link on first install.
	aliases, err := a.Store.LoadAliases()
	if err == nil {
		if _, hasDefault := aliases["default"]; !hasDefault {
			_ = a.Store.SetAlias("default", installedID)
			fmt.Fprintf(a.Out, "Set default alias -> %s\n", installedID)
			useAfter = true
		}
	}
	if curTarget, _ := link.ReadCurrentTarget(a.Store.CurrentLink); curTarget == "" {
		useAfter = true
	}

	if useAfter {
		return a.activateGlobal(installedID, destDir)
	}
	return nil
}

func (a *App) cmdUninstall(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: jdkm uninstall <version>")
	}
	unlock, err := a.Store.AcquireLock()
	if err != nil {
		return err
	}
	defer unlock()

	jdk, isSystem, err := a.resolveInstalled(args[0])
	if err != nil {
		return err
	}
	if isSystem {
		return fmt.Errorf("cannot uninstall system JDK")
	}

	curTarget, _ := link.ReadCurrentTarget(a.Store.CurrentLink)
	if curTarget == filepath.Clean(jdk.Path) {
		if err := link.RemoveLink(a.Store.CurrentLink); err != nil {
			return err
		}
	}

	if jdk.Linked {
		if err := link.RemoveLink(jdk.Path); err != nil {
			return err
		}
	} else {
		if err := os.RemoveAll(jdk.Path); err != nil {
			return err
		}
	}
	// Remove empty vendor dir if applicable.
	vendorDir := filepath.Dir(jdk.Path)
	if entries, err := os.ReadDir(vendorDir); err == nil && len(entries) == 0 {
		_ = os.Remove(vendorDir)
	}

	// Clean up aliases pointing directly to this version.
	aliases, err := a.Store.LoadAliases()
	if err == nil {
		changed := false
		for name, target := range aliases {
			if strings.EqualFold(target, jdk.ID()) {
				delete(aliases, name)
				changed = true
				fmt.Fprintf(a.Out, "Removed alias %q (pointed to %s)\n", name, jdk.ID())
			}
		}
		if changed {
			_ = a.Store.SaveAliases(aliases)
		}
	}

	fmt.Fprintf(a.Out, "Uninstalled %s\n", jdk.ID())
	return nil
}

func (a *App) cmdUse(args []string) error {
	var rawSpec, shellFlag string
	var globalFlag, evalFlag, silentFlag bool

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--global" || arg == "-g":
			globalFlag = true
		case arg == "--eval":
			evalFlag = true
		case arg == "--silent" || arg == "-s":
			silentFlag = true
		case arg == "--shell" && i+1 < len(args):
			i++
			shellFlag = args[i]
		case strings.HasPrefix(arg, "--shell="):
			shellFlag = strings.TrimPrefix(arg, "--shell=")
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown flag %q", arg)
		default:
			if rawSpec != "" {
				return fmt.Errorf("unexpected argument %q", arg)
			}
			rawSpec = arg
		}
	}

	jdk, isSystem, err := a.resolveInstalled(rawSpec)
	if err != nil {
		if silentFlag {
			return nil
		}
		return err
	}

	activeID := jdk.ID()
	if isSystem {
		activeID = "system"
	}

	if evalFlag {
		sh := shellFlag
		if sh == "" {
			sh = shell.Detect()
		}
		script, err := shell.EvalUse(sh, jdk.Path, activeID)
		if err != nil {
			return err
		}
		fmt.Fprint(a.Out, script)
		if !silentFlag {
			fmt.Fprintf(a.Err, "Using %s (%s)\n", activeID, jdk.Path)
		}
		return nil
	}

	if isSystem {
		return fmt.Errorf("global 'current' link cannot point to 'system'; use shell hook ('jdkm env') for per-shell system switching")
	}

	unlock, err := a.Store.AcquireLock()
	if err != nil {
		return err
	}
	defer unlock()

	_ = globalFlag
	return a.activateGlobal(activeID, jdk.Path)
}

func (a *App) activateGlobal(id, jdkPath string) error {
	if err := link.SetCurrent(a.Store.CurrentLink, jdkPath); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "Now using %s (global: %s -> %s)\n", id, a.Store.CurrentLink, jdkPath)

	expectedBin := filepath.Join(a.Store.CurrentLink, "bin")
	firstJava, shadowed := a.checkPathShadowing(expectedBin)
	jh := strings.TrimSpace(os.Getenv("JAVA_HOME"))
	jhMismatch := !strings.EqualFold(filepath.Clean(jh), filepath.Clean(a.Store.CurrentLink))

	if os.Getenv("JDKM_SHELL") != "1" && (len(shadowed) > 0 || firstJava == "" || jhMismatch) {
		if len(shadowed) > 0 {
			fmt.Fprintf(a.Out, "Note: In this terminal, 'java' still resolves to %s\n", shadowed[0])
		} else if jhMismatch {
			fmt.Fprintf(a.Out, "Note: In this terminal, JAVA_HOME is %q (expected %q).\n", jh, a.Store.CurrentLink)
		}
		if runtime.GOOS == "windows" {
			fmt.Fprintln(a.Out, "Run 'jdkm setup' and open a NEW terminal, or enable per-shell switching with:")
			fmt.Fprintln(a.Out, "  Invoke-Expression (& jdkm env pwsh --use-on-cd | Out-String)")
		} else {
			fmt.Fprintln(a.Out, "Run 'jdkm setup' (and open a new terminal), or enable per-shell switching with:")
			fmt.Fprintln(a.Out, "  eval \"$(jdkm env --use-on-cd)\"")
		}
	}
	return nil
}

func (a *App) checkPathShadowing(expectedBin string) (firstJava string, shadowed []string) {
	exeName := "java"
	if runtime.GOOS == "windows" {
		exeName = "java.exe"
	}
	seenExpected := false
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		cleanDir := filepath.Clean(dir)
		if strings.EqualFold(cleanDir, filepath.Clean(expectedBin)) {
			seenExpected = true
		}
		candidate := filepath.Join(cleanDir, exeName)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			if firstJava == "" {
				firstJava = candidate
			}
			if !seenExpected && !strings.EqualFold(cleanDir, filepath.Clean(expectedBin)) {
				shadowed = append(shadowed, candidate)
			}
		}
	}
	return firstJava, shadowed
}

func (a *App) cmdList(args []string) error {
	installed, err := a.Store.ListInstalled()
	if err != nil {
		return err
	}
	aliases, err := a.Store.LoadAliases()
	if err != nil {
		return err
	}

	_, activePath := a.activeJDKPath()
	if len(installed) == 0 {
		fmt.Fprintln(a.Out, "No JDKs installed. Run 'jdkm install 21' to get started.")
		return nil
	}

	// Build reverse alias map: id -> [aliasNames]
	revAliases := make(map[string][]string)
	for name, target := range aliases {
		revAliases[target] = append(revAliases[target], name)
	}

	for _, jdk := range installed {
		prefix := "  "
		if activePath != "" && strings.EqualFold(filepath.Clean(jdk.Path), filepath.Clean(activePath)) {
			prefix = "-> "
		}
		var tags []string
		if jdk.Linked {
			tags = append(tags, "linked")
		}
		if names := revAliases[jdk.ID()]; len(names) > 0 {
			tags = append(tags, strings.Join(names, ", "))
		}
		tag := ""
		if len(tags) > 0 {
			tag = fmt.Sprintf(" (%s)", strings.Join(tags, "; "))
		}
		fmt.Fprintf(a.Out, "%s%-24s %s%s\n", prefix, jdk.ID(), jdk.Path, tag)
	}
	return nil
}

func (a *App) cmdListRemote(args []string) error {
	var pattern, vendorFlag, osFlag, archFlag string
	var ltsOnly bool

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--lts":
			ltsOnly = true
		case arg == "--vendor" && i+1 < len(args):
			i++
			vendorFlag = args[i]
		case strings.HasPrefix(arg, "--vendor="):
			vendorFlag = strings.TrimPrefix(arg, "--vendor=")
		case arg == "--os" && i+1 < len(args):
			i++
			osFlag = args[i]
		case strings.HasPrefix(arg, "--os="):
			osFlag = strings.TrimPrefix(arg, "--os=")
		case arg == "--arch" && i+1 < len(args):
			i++
			archFlag = args[i]
		case strings.HasPrefix(arg, "--arch="):
			archFlag = strings.TrimPrefix(arg, "--arch=")
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown flag %q", arg)
		default:
			if pattern != "" {
				return fmt.Errorf("unexpected argument %q", arg)
			}
			pattern = arg
		}
	}

	cfg, err := a.Store.LoadConfig()
	if err != nil {
		return err
	}
	spec := version.ParseSpec(pattern, cfg.DefaultVendor)
	if vendorFlag != "" {
		spec.Vendor = vendorFlag
	}
	queryPattern := spec.Query
	if pattern == "" {
		queryPattern = ""
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	releases, err := a.Providers.ListReleases(ctx, provider.Query{
		Vendor:  spec.Vendor,
		Pattern: queryPattern,
		OS:      osFlag,
		Arch:    archFlag,
		LTSOnly: ltsOnly,
	})
	if err != nil {
		return err
	}
	if len(releases) == 0 {
		fmt.Fprintln(a.Out, "No matching remote JDK releases found.")
		return nil
	}

	installed, _ := a.Store.ListInstalled()
	instSet := make(map[string]bool, len(installed))
	for _, j := range installed {
		instSet[j.ID()] = true
	}

	for _, rel := range releases {
		id := rel.Vendor + "@" + rel.Version
		var badges []string
		if rel.LTS {
			badges = append(badges, "LTS")
		}
		if instSet[id] {
			badges = append(badges, "installed")
		}
		badgeStr := ""
		if len(badges) > 0 {
			badgeStr = " [" + strings.Join(badges, ", ") + "]"
		}
		fmt.Fprintf(a.Out, "  %-24s (%s/%s)%s\n", id, rel.OS, rel.Arch, badgeStr)
	}
	return nil
}

func (a *App) cmdAlias(args []string) error {
	aliases, err := a.Store.LoadAliases()
	if err != nil {
		return err
	}

	switch len(args) {
	case 0:
		if len(aliases) == 0 {
			fmt.Fprintln(a.Out, "No aliases defined.")
			return nil
		}
		for name, target := range aliases {
			fmt.Fprintf(a.Out, "%s -> %s\n", name, target)
		}
		return nil
	case 1:
		target, ok := aliases[args[0]]
		if !ok {
			return fmt.Errorf("alias %q is not set", args[0])
		}
		fmt.Fprintf(a.Out, "%s -> %s\n", args[0], target)
		return nil
	case 2:
		unlock, err := a.Store.AcquireLock()
		if err != nil {
			return err
		}
		defer unlock()

		name, rawVer := args[0], args[1]
		jdk, isSystem, err := a.resolveInstalled(rawVer)
		if err != nil {
			return err
		}
		target := jdk.ID()
		if isSystem {
			target = "system"
		}
		if err := a.Store.SetAlias(name, target); err != nil {
			return err
		}
		fmt.Fprintf(a.Out, "%s -> %s\n", name, target)
		if name == "default" && !isSystem {
			if cur, _ := link.ReadCurrentTarget(a.Store.CurrentLink); cur == "" {
				return link.SetCurrent(a.Store.CurrentLink, jdk.Path)
			}
		}
		return nil
	default:
		return fmt.Errorf("usage: jdkm alias [name] [version]")
	}
}

func (a *App) cmdUnalias(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: jdkm unalias <name>")
	}
	unlock, err := a.Store.AcquireLock()
	if err != nil {
		return err
	}
	defer unlock()
	removed, err := a.Store.RemoveAlias(args[0])
	if err != nil {
		return err
	}
	if !removed {
		return fmt.Errorf("alias %q not found", args[0])
	}
	fmt.Fprintf(a.Out, "Deleted alias %q\n", args[0])
	return nil
}

func (a *App) cmdCurrent(args []string) error {
	id, path := a.activeJDKPath()
	if id == "" {
		if sysHome, err := a.findSystemJavaHome(); err == nil {
			fmt.Fprintf(a.Out, "system (%s)\n", sysHome)
			return nil
		}
		fmt.Fprintln(a.Out, "none")
		return nil
	}
	fmt.Fprintf(a.Out, "%s (%s)\n", id, path)
	return nil
}

func (a *App) cmdWhich(args []string) error {
	var rawSpec string
	var homeOnly bool
	for _, arg := range args {
		switch arg {
		case "--home":
			homeOnly = true
		default:
			if strings.HasPrefix(arg, "-") {
				return fmt.Errorf("unknown flag %q", arg)
			}
			rawSpec = arg
		}
	}

	var jdkHome string
	if rawSpec == "" {
		_, path := a.activeJDKPath()
		if path == "" {
			sysHome, err := a.findSystemJavaHome()
			if err != nil {
				return fmt.Errorf("no active JDK")
			}
			jdkHome = sysHome
		} else {
			jdkHome = path
		}
	} else {
		jdk, _, err := a.resolveInstalled(rawSpec)
		if err != nil {
			return err
		}
		jdkHome = jdk.Path
	}

	if homeOnly {
		fmt.Fprintln(a.Out, jdkHome)
	} else {
		fmt.Fprintln(a.Out, config.JavaExecutablePath(jdkHome))
	}
	return nil
}

func (a *App) cmdExec(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(a.Err, "Usage: jdkm exec <version> [--] <command...>")
		return 1
	}
	ver := args[0]
	cmdArgs := args[1:]
	if cmdArgs[0] == "--" {
		cmdArgs = cmdArgs[1:]
	}
	if len(cmdArgs) == 0 {
		fmt.Fprintln(a.Err, "Usage: jdkm exec <version> [--] <command...>")
		return 1
	}

	jdk, _, err := a.resolveInstalled(ver)
	if err != nil {
		fmt.Fprintf(a.Err, "Error: %v\n", err)
		return 1
	}
	return RunCommandWithEnv(jdk.Path, cmdArgs)
}

func (a *App) cmdEnv(args []string) error {
	var sh string
	var useOnCD bool
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--use-on-cd":
			useOnCD = true
		case arg == "--shell" && i+1 < len(args):
			i++
			sh = args[i]
		case strings.HasPrefix(arg, "--shell="):
			sh = strings.TrimPrefix(arg, "--shell=")
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown flag %q", arg)
		default:
			sh = arg
		}
	}
	if sh == "" {
		sh = shell.Detect()
	}
	script, err := shell.InitScript(sh, a.Store.CurrentLink, useOnCD)
	if err != nil {
		return err
	}
	fmt.Fprint(a.Out, script)
	return nil
}

func (a *App) cmdSetup(args []string) error {
	if err := a.Store.EnsureDirs(); err != nil {
		return err
	}
	return jenv.Setup(a.Store.CurrentLink, a.Out)
}

func (a *App) cmdCache(args []string) error {
	if len(args) == 0 || args[0] == "dir" {
		fmt.Fprintln(a.Out, a.Store.CacheDir)
		return nil
	}
	if args[0] == "clear" {
		unlock, err := a.Store.AcquireLock()
		if err != nil {
			return err
		}
		defer unlock()
		if err := os.RemoveAll(a.Store.CacheDir); err != nil {
			return err
		}
		if err := os.MkdirAll(a.Store.CacheDir, 0o755); err != nil {
			return err
		}
		fmt.Fprintf(a.Out, "Cleared cache at %s\n", a.Store.CacheDir)
		return nil
	}
	return fmt.Errorf("usage: jdkm cache [dir|clear]")
}

func (a *App) cmdScan(args []string) error {
	var adoptAll bool
	for _, arg := range args {
		switch arg {
		case "--adopt":
			adoptAll = true
		default:
			return fmt.Errorf("unknown flag %q (usage: jdkm scan [--adopt])", arg)
		}
	}

	found := localjdk.Scan(a.Store.HomeDir)
	if len(found) == 0 {
		fmt.Fprintln(a.Out, "No external pre-installed JDKs found on this machine.")
		return nil
	}

	if adoptAll {
		unlock, err := a.Store.AcquireLock()
		if err != nil {
			return err
		}
		defer unlock()

		adopted := 0
		for _, d := range found {
			jdk, err := localjdk.Adopt(a.Store, d.Path, "")
			if err != nil {
				fmt.Fprintf(a.Out, "Skipped %s (%s): %v\n", d.Path, d.Vendor+"@"+d.Version, err)
				continue
			}
			adopted++
			fmt.Fprintf(a.Out, "Adopted %-22s -> %s\n", jdk.ID(), d.Path)
		}
		fmt.Fprintf(a.Out, "Adopted %d local JDK(s).\n", adopted)
		return nil
	}

	fmt.Fprintf(a.Out, "Discovered %d external JDK(s):\n", len(found))
	for _, d := range found {
		fmt.Fprintf(a.Out, "  %-22s [%-8s] %s\n", d.Vendor+"@"+d.Version, d.Source, d.Path)
	}
	fmt.Fprintln(a.Out, "\nRun 'jdkm scan --adopt' to register all, or 'jdkm adopt <path> [vendor@version]' for one.")
	return nil
}

func (a *App) cmdAdopt(args []string) error {
	var pathArg, specArg string
	var useAfter bool
	for _, arg := range args {
		switch arg {
		case "--use":
			useAfter = true
		default:
			if strings.HasPrefix(arg, "-") {
				return fmt.Errorf("unknown flag %q", arg)
			}
			if pathArg == "" {
				pathArg = arg
			} else if specArg == "" {
				specArg = arg
			} else {
				return fmt.Errorf("usage: jdkm adopt <path> [vendor@version] [--use]")
			}
		}
	}
	if pathArg == "" {
		return fmt.Errorf("usage: jdkm adopt <path> [vendor@version] [--use]")
	}

	unlock, err := a.Store.AcquireLock()
	if err != nil {
		return err
	}
	defer unlock()

	jdk, err := localjdk.Adopt(a.Store, pathArg, specArg)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "Adopted %s -> %s\n", jdk.ID(), pathArg)

	aliases, err := a.Store.LoadAliases()
	if err == nil {
		if _, hasDefault := aliases["default"]; !hasDefault {
			_ = a.Store.SetAlias("default", jdk.ID())
			fmt.Fprintf(a.Out, "Set default alias -> %s\n", jdk.ID())
			useAfter = true
		}
	}
	if useAfter {
		return a.activateGlobal(jdk.ID(), jdk.Path)
	}
	return nil
}

func (a *App) cmdDoctor(args []string) error {
	issues := 0
	warn := func(msg string) {
		issues++
		fmt.Fprintf(a.Out, "[WARN] %s\n", msg)
	}
	okLine := func(msg string) {
		fmt.Fprintf(a.Out, "[OK]   %s\n", msg)
	}

	fmt.Fprintf(a.Out, "jdkm home: %s\n", a.Store.HomeDir)

	installed, err := a.Store.ListInstalled()
	if err != nil {
		warn(fmt.Sprintf("failed to list installed JDKs: %v", err))
	} else {
		okLine(fmt.Sprintf("%d installed JDK(s) found", len(installed)))
	}

	curTarget, err := link.ReadCurrentTarget(a.Store.CurrentLink)
	if err != nil {
		warn(fmt.Sprintf("current link unreadable (%s): %v", a.Store.CurrentLink, err))
	} else if curTarget == "" {
		warn("no global 'current' JDK set (run 'jdkm use <version>' or 'jdkm install 21')")
	} else if _, statErr := os.Stat(config.JavaExecutablePath(curTarget)); statErr != nil {
		warn(fmt.Sprintf("current link target is missing bin/java: %s", curTarget))
	} else {
		okLine(fmt.Sprintf("current link: %s -> %s", a.Store.CurrentLink, curTarget))
	}

	jh := strings.TrimSpace(os.Getenv("JAVA_HOME"))
	if jh == "" {
		warn("JAVA_HOME is not set (run 'jdkm setup' or enable 'jdkm env')")
	} else if _, statErr := os.Stat(config.JavaExecutablePath(jh)); statErr != nil {
		warn(fmt.Sprintf("JAVA_HOME points to invalid JDK: %s", jh))
	} else if os.Getenv("JDKM_SHELL") != "1" && !strings.EqualFold(filepath.Clean(jh), filepath.Clean(a.Store.CurrentLink)) {
		warn(fmt.Sprintf("JAVA_HOME is %s instead of %s (run 'jdkm setup' and open a new terminal, or enable 'jdkm env')", jh, a.Store.CurrentLink))
	} else {
		okLine(fmt.Sprintf("JAVA_HOME=%s", jh))
	}

	// Check PATH ordering for shadowing java executables.
	expectedBin := filepath.Join(a.Store.CurrentLink, "bin")
	if activeBin := strings.TrimSpace(os.Getenv("JDKM_ACTIVE_BIN")); activeBin != "" {
		expectedBin = activeBin
	}
	firstJava, shadowed := a.checkPathShadowing(expectedBin)
	if len(shadowed) > 0 {
		warn(fmt.Sprintf("PATH resolves %s before %s (e.g. Machine PATH / system installer); reorder PATH or use 'jdkm env'", shadowed[0], expectedBin))
	} else if firstJava != "" {
		okLine(fmt.Sprintf("PATH first java: %s", firstJava))
	} else {
		warn("no java found on PATH (run 'jdkm setup' or 'jdkm env')")
	}

	// Check aliases for stale targets.
	aliases, err := a.Store.LoadAliases()
	if err == nil {
		for name, target := range aliases {
			if _, _, err := a.resolveInstalled(target); err != nil {
				warn(fmt.Sprintf("alias %q -> %q does not resolve to an installed JDK", name, target))
			}
		}
	}

	if os.Getenv("JDKM_SHELL") == "1" {
		okLine(fmt.Sprintf("shell hook active (%s)", os.Getenv("JDKM_SHELL_TYPE")))
	} else {
		fmt.Fprintln(a.Out, "[INFO] shell hook not active in this shell (optional: 'jdkm env --use-on-cd')")
	}

	if issues == 0 {
		fmt.Fprintln(a.Out, "\nAll checks passed.")
	} else {
		fmt.Fprintf(a.Out, "\nFound %d issue(s).\n", issues)
	}
	return nil
}
