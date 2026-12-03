// Package logging writes the run's operation log.
//
// The log is for support: which versions were used, which files were copied or
// edited and where the backups went. It holds no account values and no game
// content, and it lives in the cache folder rather than next to the executable
// so it survives an update.
package logging

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Logger is one run's file log.
type Logger struct {
	mu   sync.Mutex
	file *os.File
	path string
	log  *log.Logger
}

// New opens `<dir>/config-assistant-YYYYMMDD-HHMMSS.log`.
func New(dir string) (*Logger, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create the log folder %s: %w", dir, err)
	}
	path := filepath.Join(dir, "config-assistant-"+time.Now().Format("20060102-150405")+".log")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open the log %s: %w", path, err)
	}
	return &Logger{
		file: file,
		path: path,
		log:  log.New(file, "", log.LstdFlags|log.LUTC),
	}, nil
}

// Path is the file the run writes to.
func (l *Logger) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// Infof writes an informational line.
func (l *Logger) Infof(format string, args ...any) {
	l.write("info", format, args...)
}

// Warnf writes a warning.
func (l *Logger) Warnf(format string, args ...any) {
	l.write("warn", format, args...)
}

// Errorf writes a failure.
func (l *Logger) Errorf(format string, args ...any) {
	l.write("error", format, args...)
}

func (l *Logger) write(level string, format string, args ...any) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.log == nil {
		return
	}
	l.log.Printf("%s %s", level, fmt.Sprintf(format, args...))
}

// Close flushes and closes the file.
func (l *Logger) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	file := l.file
	l.file = nil
	l.log = nil
	if file == nil {
		return nil
	}
	return file.Close()
}
