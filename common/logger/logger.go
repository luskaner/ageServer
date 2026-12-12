package commonLogger

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/luskaner/ageServer/common"
)

var logger *log.Logger
var file *os.File
var FileLogger *Root
var Buf bufferWrapper

// ioCopyFn is injectable for tests.
var ioCopyFn = io.Copy

var (
	filepathAbsFn = filepath.Abs
	osMkdirAllFn  = os.MkdirAll
)

type Root struct {
	root string
}

type bufferWrapper struct {
	buffer bytes.Buffer
	mu     sync.Mutex
}

func (b *bufferWrapper) Write(p []byte) (n int, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, err = b.buffer.Write(p)
	return n, err
}

func NewOwnFileLogger(name string, root string, gameId string, finalRoot bool) error {
	fileLogger, f, err := NewFileLogger(name, root, gameId, finalRoot)
	if err != nil {
		return err
	}
	FileLogger = fileLogger
	file = f
	return nil
}

func NewFileLogger(name string, root string, gameId string, finalRoot bool) (fileLogger *Root, f *os.File, err error) {
	err, fileLogger = NewFile(root, gameId, finalRoot)
	if err != nil {
		return
	}
	f, err = fileLogger.Open(name)
	return
}

func Initialize(writer io.Writer) {
	var flags int
	if writer == nil {
		writer = &Buf
	}
	if writer != os.Stdout || !common.Interactive() {
		// No log.LUTC on purpose. The stamp of a line is read next to the journal,
		// the file system and the game's own logs, which all run on the local wall
		// clock; with LUTC every line ran the machine's UTC offset behind them
		// (02:47 in the log of a session the journal dated 03:47+01:00).
		flags = log.Lmicroseconds | log.Ltime | log.Lmsgprefix
	}
	logger = log.New(writer, "", flags)
}

func Prefix(name string) {
	logger.SetPrefix("|" + strings.ToUpper(name) + "| ")
}

func CloseFileLog() {
	if file != nil {
		Buf.mu.Lock()
		buffer := Buf.buffer
		Buf.buffer = bytes.Buffer{}
		Buf.mu.Unlock()
		if _, err := file.Write(buffer.Bytes()); err != nil {
			_ = file.Close()
			return
		}
		_ = file.Sync()
		_ = file.Close()
	}
}

func PrefixPrintf(name string, format string, a ...any) {
	if logger != nil {
		Prefix(name)
		Printf(format, a...)
	}
}

func Printf(format string, a ...any) {
	if logger != nil {
		logger.Printf(format, a...)
	}
}

func PrefixPrintln(name string, a ...any) {
	if logger != nil {
		Prefix(name)
		Println(a...)
	}
}

func Println(a ...any) {
	if logger != nil {
		logger.Println(a...)
	}
}

func logRootPrefix(root string) string {
	return filepath.Join(root, "logs")
}

func LogRootDate(root string) string {
	return filepath.Join(logRootPrefix(root), date())
}

// date names a log folder after the local wall clock, which is the clock the
// journal, the file system and the game's logs use: a folder stamped an offset
// away from the run it belongs to is one nobody finds by date. Fixed width and
// free of separators the file systems dislike, so the name sorts as it reads.
func date() string {
	t := time.Now()
	return fmt.Sprintf("%d-%02d-%02dT%02d-%02d-%02d", t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second())
}

func NewFile(root string, gameId string, finalRoot bool) (err error, l *Root) {
	folder := root
	if !finalRoot {
		folder = filepath.Join(logRootPrefix(root), gameId, date())
	}
	folder, err = filepathAbsFn(folder)
	if err != nil {
		return err, nil
	}
	err = osMkdirAllFn(folder, 0755)
	if err != nil {
		return err, nil
	}
	return nil, &Root{root: folder}
}

func (l *Root) Open(name string) (f *os.File, err error) {
	if l == nil {
		return
	}
	return os.OpenFile(
		filepath.Join(l.root, name+".txt"),
		os.O_CREATE|os.O_WRONLY|os.O_TRUNC,
		0666,
	)
}

func (l *Root) Folder() string {
	if l == nil {
		return ""
	}
	return l.root
}

func (l *Root) Buffer(name string, fn func(writer io.Writer)) error {
	if l == nil {
		fn(nil)
		return nil
	}
	var buff bytes.Buffer
	fn(&buff)
	if buff.Len() > 0 {
		f, err := l.Open(name)
		if err != nil {
			return err
		}
		defer func(f *os.File) {
			_ = f.Close()
		}(f)
		_, err = ioCopyFn(f, &buff)
		if err != nil {
			return err
		}
	}
	return nil
}
