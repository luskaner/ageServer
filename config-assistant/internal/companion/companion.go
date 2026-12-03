// Package companion locates the ageServerLauncherCompanion checkout: the
// library's templates render its README and verification compares its release
// key, but neither file lives in this repository.
package companion

import (
	"os"
	"path/filepath"
)

// Checkout is where the companion repository is checked out: beside this
// repository, or the directory CONFIG_ASSISTANT_COMPANION names.
func Checkout() string {
	if path := os.Getenv("CONFIG_ASSISTANT_COMPANION"); path != "" {
		return path
	}
	return filepath.Join("..", "..", "..", "ageLANServerLauncherCompanion")
}
