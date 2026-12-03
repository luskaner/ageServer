// Command readmegen rewrites the companion README's fenced game blocks from
// the embedded templates.
//
// It is run by `go generate ./...` from the config-assistant module, which
// executes it in the templates package directory. The README is the companion's
// manual, so it lives outside this repository: internal/companion locates the
// checkout beside this one, and CONFIG_ASSISTANT_COMPANION names a different
// one, which is how CI finds it in a temporary directory.
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/luskaner/ageServer/config-assistant/internal/companion"
	"github.com/luskaner/ageServer/config-assistant/templates"
)

func main() {
	path := filepath.Join(companion.Checkout(), "README.md")
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Printf("%s does not exist; the companion checkout is not beside this repository\n", path)
		return
	}
	if err != nil {
		fail("read %s: %v", path, err)
	}
	rendered, err := templates.RenderReadme(string(content))
	if err != nil {
		fail("%v", err)
	}
	if rendered == string(content) {
		fmt.Println("README.md is up to date")
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		fail("stat %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(rendered), info.Mode().Perm()); err != nil {
		fail("write %s: %v", path, err)
	}
	fmt.Println("README.md updated from config-assistant/templates/files")
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "readmegen: "+format+"\n", args...)
	os.Exit(1)
}
