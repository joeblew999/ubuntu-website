package website

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestMise holds the mise files and the Go together, run by mise run root:check-mise (after mise's own check of them,
// mise tasks validate): a task that runs a binary of cmd/ names a command it has, and every task the Go names is there.
func TestMise(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(".mise", "tasks", "*.toml"))
	if len(files) == 0 {
		t.Fatal("no .mise/tasks/*.toml: did the task files move?")
	}
	t.Run("commands", func(t *testing.T) { checkCommands(t, files) })
	t.Run("task names in Go", func(t *testing.T) { checkTaskNames(t, append([]string{"mise.toml"}, files...)) })
}

// checkCommands: a task whose run starts with <binary> <command>, for a binary of cmd/ with a file per command, has
// cmd/<binary>/<command>.go (a dash in the command is an underscore in the file). A binary that is one main.go has no commands to check.
func checkCommands(t *testing.T, files []string) {
	run := regexp.MustCompile(`(?m)^run\s*=\s*['"]([a-z0-9-]+) ([a-z0-9][a-z0-9-]*)`)
	checked := 0
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range run.FindAllStringSubmatch(string(b), -1) {
			dir := filepath.Join("cmd", m[1])
			if src, _ := filepath.Glob(filepath.Join(dir, "*.go")); len(src) < 2 {
				continue
			}
			checked++
			src := filepath.Join(dir, strings.ReplaceAll(m[2], "-", "_")+".go")
			if _, err := os.Stat(src); err != nil {
				t.Errorf("%s runs %s %s, but there is no %s", file, m[1], m[2], src)
			}
		}
	}
	if checked == 0 {
		t.Error("no task runs a command of cmd/: did the task files change shape?")
	}
	t.Logf("%d commands", checked)
}

// checkTaskNames: every task the Go anywhere here names to run ("mise run translate:content", in a hint it prints, in
// internal/ as much as in cmd/) is a task, or an alias of one, of the mise files.
func checkTaskNames(t *testing.T, miseFiles []string) {
	header := regexp.MustCompile(`(?m)^\[(?:tasks\.)?"?([a-z0-9][a-z0-9:-]*)"?\]$`)
	alias := regexp.MustCompile(`(?m)^alias\s*=\s*"([^"]+)"`)
	tasks := map[string]bool{}
	for _, f := range miseFiles {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range header.FindAllStringSubmatch(string(b), -1) {
			tasks[m[1]] = true
		}
		for _, m := range alias.FindAllStringSubmatch(string(b), -1) {
			tasks[m[1]] = true
		}
	}
	named := regexp.MustCompile(`mise run ([a-z0-9][a-z0-9-]*:[a-z0-9][a-z0-9-]*)`)
	checked := 0
	for _, root := range []string{"cmd", "internal"} {
		filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			b, _ := os.ReadFile(path)
			for _, m := range named.FindAllStringSubmatch(string(b), -1) {
				checked++
				// vault:* are the machine-wide NodeWarden tasks (~/.config/mise/tasks/vault/, installed by the nodewarden
				// repo's setup), so they're no task of this repo: the Go hands secrets to them (mise run vault:set).
				if !tasks[m[1]] && !strings.HasPrefix(m[1], "vault:") {
					t.Errorf("%s names mise run %s, which isn't a task", path, m[1])
				}
			}
			return nil
		})
	}
	t.Logf("%d task names in the Go of cmd/ and internal/, against %d tasks", checked, len(tasks))
}
