package internal

import (
	launcherCommon "github.com/luskaner/ageServer/launcher-common"
)

// Exit codes of this binary.
//
// No renumerar ni insertar constantes nuevas en medio: launcher-config/internal/cmd espeja estos valores para mapear el resultado del paso admin (ver PLAN Tarea 5).
const (
	ErrLocalCertRemove = iota + launcherCommon.ErrLast
	ErrIpMapRemove
	ErrIpMapRemoveRevert
	ErrLocalCertAdd
	ErrLocalCertAddParse
	ErrIpMapAdd
	ErrIpMapAddRevert
	ErrFlushCache
	ErrFlushCacheDNS
	ErrFlushCacheCerts
)
