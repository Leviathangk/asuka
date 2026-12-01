package main

import (
	"bufio"
	"bytes"
	"io"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/egoist/asuka/internal/progress"
)

// toolOutput runs a build tool's command (swiftc, xcodebuild, Gradle...)
// and returns what it wrote, its output and errors together, for an
// error's message; while it runs it's a task in what asuka draws
// (progress), named as toolLabel names it. With line, each line it
// writes is given to line as it comes, to say more of it on the task
// (Gradle's tasks).
func toolOutput(cmd *exec.Cmd, line func(task *progress.Node, l string)) ([]byte, error) {
	task := progress.Start(toolLabel(cmd.Args[0], cmd.Args[1:]), 0)
	defer task.End()
	if line == nil {
		return cmd.CombinedOutput()
	}
	var out bytes.Buffer
	pr, pw := io.Pipe()
	// One writer for both: exec writes them from one goroutine, in order.
	cmd.Stdout, cmd.Stderr = pw, pw
	done := make(chan struct{})
	go func() {
		defer close(done)
		r := io.TeeReader(pr, &out)
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			line(task, sc.Text())
		}
		io.Copy(io.Discard, r) // a line too long to scan: the rest still kept
	}()
	err := cmd.Run()
	pw.Close()
	<-done
	return out.Bytes(), err
}

// toolLabel is how a tool's command is named while it runs: the tool
// (xcrun's, Gradle's wrapper as gradle) and what it's making: swiftc's
// module, xcodebuild's scheme, Gradle's tasks, another's -o.
func toolLabel(name string, args []string) string {
	tool := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(name), ".exe"), ".bat")
	if tool == "xcrun" {
		for len(args) > 0 && strings.HasPrefix(args[0], "-") {
			if args[0] == "--sdk" || args[0] == "-sdk" {
				args = args[1:]
			}
			args = args[1:]
		}
		if len(args) > 0 {
			tool, args = "xcrun "+args[0], args[1:]
		}
	}
	if tool == "gradlew" {
		label := "gradle"
		for _, a := range args {
			if !strings.HasPrefix(a, "-") {
				label += " " + a
			}
		}
		return label
	}
	for i := 0; i+1 < len(args); i++ {
		switch args[i] {
		case "-module-name", "-scheme":
			return tool + " " + args[i+1]
		}
	}
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-o" {
			return tool + " " + filepath.Base(args[i+1])
		}
	}
	return tool
}
