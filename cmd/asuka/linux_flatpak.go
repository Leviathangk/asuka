package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/asuka/internal/progress"
)

// A Linux app's Flatpak: the manifest (flatpakManifest) packages the
// build's prefix on the GNOME runtime, and, where flatpak-builder is
// installed (on Linux, for this machine's architecture), asuka build
// builds it into a single-file bundle, <name>-<version>-linux-<arch>.flatpak,
// that flatpak install --user installs (the runtime from Flathub, which
// the bundle names). The bundle is built by flatpak-builder, not in Go as
// the other packages are: an app's packages may have modules of their own
// built from source in the GNOME SDK (linux.flatpakModules: Poppler for
// platform/pdf), which only flatpak-builder's sandbox builds, and a
// bundle is an OSTree commit (its objects' checksums over GVariants, a
// static delta) that flatpak's own tools write and check best. Without
// flatpak-builder the build writes the manifest and says how to build it.

// flathubRepo is Flathub's repository file: the runtime's remote, which
// the bundle names so that flatpak install finds the runtime.
const flathubRepo = "https://dl.flathub.org/repo/flathub.flatpakrepo"

// flatpakArch is Flatpak's name of a GOARCH.
func flatpakArch(goarch string) string {
	if goarch == "arm64" {
		return "aarch64"
	}
	return "x86_64"
}

// flatpakRuntimeVersion is the GNOME runtime's branch the manifest asks
// for.
func flatpakRuntimeVersion(app *asukaApp) string {
	if rt := strings.TrimSpace(app.cfg.Linux.FlatpakRuntime); rt != "" {
		return rt
	}
	return flatpakRuntime
}

// flatpakWhyNot says why this machine can't build the bundle for arch
// ("" when it can): flatpak-builder runs on Linux, for its own
// architecture.
func flatpakWhyNot(arch string) string {
	if runtime.GOOS != "linux" {
		return "flatpak-builder builds it on Linux"
	}
	for _, tool := range []string{"flatpak", "flatpak-builder"} {
		if _, err := exec.LookPath(tool); err != nil {
			return tool + " isn't installed (sudo apt install flatpak flatpak-builder; sudo dnf install flatpak flatpak-builder)"
		}
	}
	out, err := exec.Command("flatpak", "--default-arch").Output()
	if err == nil {
		if have := strings.TrimSpace(string(out)); have != flatpakArch(arch) {
			return "this machine's Flatpak builds for " + have + ", not " + flatpakArch(arch)
		}
	}
	return ""
}

// flatpakInstalled reports whether a ref (org.gnome.Sdk/x86_64/50) is in
// a Flatpak installation, the user's or the system's.
func flatpakInstalled(ref string) bool {
	return exec.Command("flatpak", "info", ref).Run() == nil
}

// writeFlatpakBundle builds the manifest (in base, beside the prefix)
// into the bundle with flatpak-builder, its work in the app's work
// directory, and returns the bundle; "" and why when this machine
// can't.
func writeFlatpakBundle(app *asukaApp, o *buildOptions, manifest, arch string) (string, string, error) {
	bundle := releaseFile(app, o, "linux", arch, ".flatpak")
	os.Remove(bundle)
	if why := flatpakWhyNot(arch); why != "" {
		return "", why, nil
	}
	work, err := workDir(app, "linux")
	if err != nil {
		return "", "", err
	}
	work = filepath.Join(work, "flatpak-"+arch)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return "", "", err
	}
	fa := flatpakArch(arch)
	rt := flatpakRuntimeVersion(app)
	run := func(name string, args ...string) error {
		if o.verbose {
			fmt.Fprintln(progress.Stdout, "+", name, strings.Join(args, " "))
		}
		c := exec.Command(name, args...)
		c.Dir = filepath.Dir(manifest)
		var out bytes.Buffer
		c.Stdout, c.Stderr = &out, &out
		if o.verbose {
			c.Stdout, c.Stderr = os.Stdout, os.Stderr
		}
		if err := c.Run(); err != nil {
			tail := out.String()
			if len(tail) > 4000 {
				tail = "…" + tail[len(tail)-4000:]
			}
			return fmt.Errorf("%s: %v\n%s", name, err, tail)
		}
		return nil
	}
	args := []string{"--force-clean", "--default-branch=stable", "--arch=" + fa,
		"--state-dir=" + filepath.Join(work, "state"), "--repo=" + filepath.Join(work, "repo")}
	if _, err := os.Stat("/dev/fuse"); err != nil {
		// rofiles-fuse needs FUSE (a container has none).
		args = append(args, "--disable-rofiles-fuse")
	}
	// The GNOME runtime and SDK from Flathub, for the user, the first
	// time.
	if !flatpakInstalled("org.gnome.Platform/"+fa+"/"+rt) || !flatpakInstalled("org.gnome.Sdk/"+fa+"/"+rt) {
		fmt.Fprintf(progress.Stdout, "asuka: installing the GNOME %s runtime and SDK from Flathub, for your user (once)\n", rt)
		if err := run("flatpak", "remote-add", "--user", "--if-not-exists", "flathub", flathubRepo); err != nil {
			return "", "", err
		}
		args = append(args, "--user", "--install-deps-from=flathub")
	}
	fmt.Fprintf(progress.Stdout, "asuka: building the Flatpak with flatpak-builder (%s)\n", fa)
	args = append(args, filepath.Join(work, "build"), manifest)
	if err := run("flatpak-builder", args...); err != nil {
		return "", "", err
	}
	if err := run("flatpak", "build-bundle", "--arch="+fa, "--runtime-repo="+flathubRepo, filepath.Join(work, "repo"), bundle, app.bundleID, "stable"); err != nil {
		return "", "", err
	}
	// The build's tree and its repository, which the next build makes
	// again: only the downloads' cache (the state's) is worth keeping.
	os.RemoveAll(filepath.Join(work, "build"))
	os.RemoveAll(filepath.Join(work, "repo"))
	return bundle, "", nil
}
