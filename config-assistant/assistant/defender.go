package assistant

import (
	"errors"
	"fmt"
	"strings"
)

// DefenderInfo is what the welcome page needs to offer the antivirus
// exclusion: whether Windows Defender is running, which folder the assistant
// ships in, and whether that folder is already excluded.
type DefenderInfo struct {
	Supported bool   `json:"supported"`
	Active    bool   `json:"active"`
	Folder    string `json:"folder"`
	Excluded  bool   `json:"excluded"`
	// Restricted reports that Windows hides the exclusion list from this
	// process because it is not elevated. A standard user cannot read the
	// current exclusions; the elevated add verifies the folder itself.
	Restricted bool `json:"restricted"`
}

// DefenderStatus reads Windows Defender's state. It is a separate call instead
// of part of State because it runs Windows PowerShell and would slow every page
// of the wizard.
func (s *Assistant) DefenderStatus() DefenderInfo {
	folder := ArchiveRoot()
	info := defenderStatus(folder)
	if info.Folder == "" {
		info.Folder = folder
	}
	return info
}

// AddDefenderExclusion adds the archive folder to Windows Defender's
// exclusions, asking Windows for elevation. The status it returns says whether
// the exclusion is there.
func (s *Assistant) AddDefenderExclusion() (DefenderInfo, error) {
	folder := strings.TrimSpace(ArchiveRoot())
	if folder == "" {
		return DefenderInfo{}, errors.New("the full archive folder could not be located")
	}
	addErr := addDefenderExclusion(folder)
	info := defenderStatus(folder)
	if info.Folder == "" {
		info.Folder = folder
	}
	return defenderAddResult(info, addErr)
}

// defenderBlocksDownload reports that Windows Defender is running and would
// scan the archive because its folder is not excluded.
func defenderBlocksDownload(info DefenderInfo) bool {
	return info.Supported && info.Active && !info.Excluded
}

// defenderNeedsExclusion is the state an automatic download has to avoid. A
// standard user cannot read the exclusion list (Get-MpPreference says "N/A:
// Must be an administrator to view exclusions"), so Restricted is not a
// refusal: the elevated add in AddDefenderExclusion already verified the
// folder, and treating the invisible list as "not excluded" produced the
// contradictory "already excludes / does not exclude" pair.
func defenderNeedsExclusion(info DefenderInfo) bool {
	return defenderBlocksDownload(info) && !info.Restricted
}

// verifyDefenderExclusion stops the automatic artifact download when Defender
// is active and the archive folder is visibly not excluded. The manual emulator
// button stays available: this guard only covers the automatic run.
func (s *Assistant) verifyDefenderExclusion() error {
	info := s.DefenderStatus()
	if !defenderNeedsExclusion(info) {
		return nil
	}
	return fmt.Errorf("Windows Defender is active and does not exclude %q; add the folder as an exclusion before downloading the emulator", info.Folder)
}

// defenderAddResult combines the status read after the add with the elevated
// add's own result. The elevated PowerShell verifies the exclusion before it
// exits, while a standard user cannot read the exclusion list with
// Get-MpPreference, so an apparently missing exclusion is not a failure when
// the add itself succeeded.
func defenderAddResult(info DefenderInfo, addErr error) (DefenderInfo, error) {
	if info.Excluded {
		return info, nil
	}
	if addErr != nil {
		return info, addErr
	}
	info.Excluded = true
	return info, nil
}
