package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/asuka/internal/progress"
)

func TestToolLabel(t *testing.T) {
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"xcrun", []string{"swiftc", "-target", "arm64-apple-ios16.0", "-module-name", "Asuka", "-c", "-o", "x.o"}, "xcrun swiftc Asuka"},
		{"xcrun", []string{"--sdk", "iphoneos", "clang", "-o", "/w/App.app/App", "a.o"}, "xcrun clang App"},
		{"xcrun", []string{"libtool", "-static", "-o", "/t/libX.a", "x.o"}, "xcrun libtool libX.a"},
		{"/usr/bin/xcodebuild", []string{"-scheme", "AsukaApp", "build"}, "xcodebuild AsukaApp"},
		{"/src/gradlew", []string{"--console=plain", ":app:assembleDebug"}, "gradle :app:assembleDebug"},
		{filepath.Join("src", "gradlew.bat"), []string{"--console=plain", ":app:bundleRelease"}, "gradle :app:bundleRelease"},
		{"codesign", []string{"--force", "--sign", "-"}, "codesign"},
	} {
		if got := toolLabel(c.name, c.args); got != c.want {
			t.Errorf("toolLabel(%s %v) = %q, want %q", c.name, c.args, got, c.want)
		}
	}
}

func TestGradleFailure(t *testing.T) {
	out := "> Task :app:preBuild UP-TO-DATE\n> Task :app:compileDebugKotlin FAILED\ne: app.kt:3: unresolved reference\n\nFAILURE: Build failed with an exception.\n\nBUILD FAILED in 3s\n12 actionable tasks: 2 executed, 10 up-to-date\n"
	got := string(gradleFailure([]byte(out)))
	if strings.Contains(got, "> Task") || strings.Contains(got, "actionable") || !strings.Contains(got, "e: app.kt:3: unresolved reference") || !strings.Contains(got, "FAILURE: Build failed") {
		t.Errorf("gradleFailure:\n%s", got)
	}
}

func TestGradleLine(t *testing.T) {
	task := progress.Start("gradle :app:assembleDebug", 0)
	defer task.End()
	// What it reads is drawn (progress's tests); here, that it reads
	// them without trouble, whatever comes.
	for _, l := range []string{"Downloading https://services.gradle.org/distributions/gradle-8.9-bin.zip", "> Task :app:preBuild UP-TO-DATE", "> Task :app:compileDebugKotlin", "w: a warning", ""} {
		gradleLine(task, l)
	}
}
