package internal

import (
	launcherCommon "github.com/luskaner/ageServer/launcher-common"
)

const (
	ErrUserCertRemove = iota + launcherCommon.ErrLast
	ErrUserCertAdd
	ErrUserCertAddParse
	ErrMetadataRestore
	ErrProfilesRestore
	ErrAdminRevert
	ErrMetadataBackup
	ErrProfilesBackup
	ErrStartAgent
	ErrStartAgentVerify
	ErrAdminSetup
	ErrRevertStopAgent
	ErrHostsAdd
	ErrMissingLocalCertData
	ErrGameCertAddParse
	ErrGameCertAdd
	ErrGameCertRestore
	ErrGameCertBackup
	ErrGamePathMissing
	ErrInvalidDataPath
	ErrAgentAlreadyStarted
	ErrMissingSigKeyData
	ErrSigKeyFileAdd
	// ErrFileRemove is the failure of deleting a file the setup wrote for the
	// game whose removal is not a "not exist" no-op. It is appended at the END of
	// the block: the existing codes keep their values (the GUI's exit-text table
	// and the config-admin mirrors depend on the numbering).
	ErrFileRemove
)
