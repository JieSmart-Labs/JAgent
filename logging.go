package main

import (
	"io"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

// setupLogging writes the app's log to stderr and to a file under
// PathLogs: a packaged app's stderr goes nowhere, so the file is what
// remains after something goes wrong.
func setupLogging() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	dir, err := mygo.App.Path(mygo.PathLogs)
	if err != nil {
		log.Printf("logging: no log directory: %v", err)
		return
	}
	path := filepath.Join(dir, "jagent.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		log.Printf("logging: open %s: %v", path, err)
		return
	}
	if err := os.Chmod(path, 0o600); err != nil {
		log.Printf("logging: mode %s: %v", path, err)
	}
	log.SetOutput(io.MultiWriter(os.Stderr, f))
	log.Printf("logging: writing to %s", path)
}
