package main

import (
	i "scripts/internal"
)

func main() {
	// The window owns the launcher's resources; the build layout still keeps them
	// under build/launcher, where the helpers and the binary sit.
	i.CopyGameConfigs(i.LauncherModule)
	i.CopyMainConfig(i.LauncherModule)
}
