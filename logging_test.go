package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

// TestSetupLogging checks logs reach the PathLogs file with owner-only
// permissions, which is what a packaged app has left after a failure.
func TestSetupLogging(t *testing.T) {
	dir := t.TempDir()
	mygo.App.SetPath(mygo.PathLogs, dir)
	oldWriter := log.Writer()
	oldFlags := log.Flags()
	t.Cleanup(func() {
		mygo.App.SetPath(mygo.PathLogs, "")
		log.SetOutput(oldWriter)
		log.SetFlags(oldFlags)
	})

	setupLogging()
	log.Printf("logging test line")
	log.SetOutput(oldWriter)

	path := filepath.Join(dir, "jagent.log")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "logging test line") {
		t.Fatalf("log %q", data)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("log mode %o", got)
	}
}
