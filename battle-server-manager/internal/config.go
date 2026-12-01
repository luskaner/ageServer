package internal

import "github.com/luskaner/ageServer/common/bsManagerConfig"

// The manager and its editor edit the same document, so the types live in the
// common package; these aliases keep the manager's call sites unchanged.
type Executable = bsManagerConfig.Executable

type Ports = bsManagerConfig.Ports

type Configuration = bsManagerConfig.Configuration
