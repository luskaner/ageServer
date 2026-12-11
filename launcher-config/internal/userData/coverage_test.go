package userData

import (
	"os"
	"path/filepath"
	"testing"

	commonUserData "github.com/luskaner/ageServer/launcher-common/userData"
)

func TestIsolatedPathNonActive(t *testing.T) {
	// Transform should fail when Path is not TypeActive (e.g., .bak)
	d := Data{Path: "/tmp/foo.bak"}
	if got := d.isolatedPath(); got != "" {
		t.Fatalf("isolatedPath for .bak should be empty, got %q", got)
	}
	// Also .lan should fail
	d2 := Data{Path: "/tmp/foo.lan"}
	if got := d2.isolatedPath(); got != "" {
		t.Fatalf("isolatedPath for .lan should be empty, got %q", got)
	}
	// Active should succeed
	d3 := Data{Path: "/tmp/foo"}
	if got := d3.isolatedPath(); got != "/tmp/foo.lan" {
		t.Fatalf("isolatedPath for active = %q, want /tmp/foo.lan", got)
	}
}

func TestOriginalPathNonActive(t *testing.T) {
	d := Data{Path: "/tmp/foo.bak"}
	if got := d.originalPath(); got != "" {
		t.Fatalf("originalPath for .bak should be empty, got %q", got)
	}
	d2 := Data{Path: "/tmp/foo.lan"}
	if got := d2.originalPath(); got != "" {
		t.Fatalf("originalPath for .lan should be empty, got %q", got)
	}
	d3 := Data{Path: "/tmp/foo"}
	if got := d3.originalPath(); got != "/tmp/foo.bak" {
		t.Fatalf("originalPath for active = %q, want /tmp/foo.bak, got %q", "/tmp/foo.bak", got)
	}
}

func TestMetadataActiveFound(t *testing.T) {
	base := t.TempDir()
	p := commonUserData.NewPath(base, "age2")
	data := Metadata(p)
	expectedActive := filepath.Join(base, "Games", "Age of Empires 2 DE", "metadata")
	// Metadata() creates the directory when it is missing, because the backup is
	// the step that needs the original to move to .bak, and it then resolves the
	// active path it just created.
	if data.Path != expectedActive {
		t.Fatalf("Metadata Path = %q, want %q", data.Path, expectedActive)
	}
	// Also check that the directory was created
	if _, err := os.Stat(expectedActive); err != nil {
		t.Fatalf("expected metadata dir to exist: %v", err)
	}
}

func TestMetadataAoE1AndAom(t *testing.T) {
	for _, gameId := range []string{"age1", "athens"} {
		base := t.TempDir()
		p := commonUserData.NewPath(base, gameId)
		data := Metadata(p)
		if data.Path == "" {
			t.Fatalf("Metadata for %s returned empty", gameId)
		}
	}
}

func TestBackupProfilesAge1Success(t *testing.T) {
	base := t.TempDir()
	p := commonUserData.NewPath(base, "age1")
	// For age1, profileFolder is Users, baseDir = <path>/Users
	// Need to create a profile dir named anything (e.g., "player1")
	usersDir := filepath.Join(p.String(), "Users")
	if err := os.MkdirAll(usersDir, 0755); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(usersDir, "player1")
	if err := os.MkdirAll(profile, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "save.dat"), []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := BackupProfiles(p); !got.Success() {
		t.Fatal("BackupProfiles should succeed")
	}
	// After backup, active profile should be empty, backup should contain data
	if _, err := os.Stat(profile + ".bak"); err != nil {
		t.Fatalf("expected .bak after backup: %v", err)
	}
	if entries, _ := os.ReadDir(profile); len(entries) != 0 {
		t.Fatalf("expected active dir empty after backup, got %d entries", len(entries))
	}
	if got := RestoreProfiles(p, true); !got.Success() {
		t.Fatal("RestoreProfiles should succeed")
	}
	if _, err := os.Stat(filepath.Join(profile, "save.dat")); err != nil {
		t.Fatalf("expected save.dat after restore: %v", err)
	}
}

func TestBackupProfilesAge2Numeric(t *testing.T) {
	base := t.TempDir()
	p := commonUserData.NewPath(base, "age2")
	// For age2, profileFolder is "" (empty), baseDir = p.String()
	baseDir := p.String()
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		t.Fatal(err)
	}
	// Need numeric dirs
	for _, name := range []string{"123", "456"} {
		dir := filepath.Join(baseDir, name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dir, "file.txt"), []byte("x"), 0644)
	}
	// Non-numeric should be ignored
	_ = os.MkdirAll(filepath.Join(baseDir, "notNumeric"), 0755)

	if !BackupProfiles(p).Success() {
		t.Fatal("BackupProfiles for age2 should succeed")
	}
	// Check backups exist
	for _, name := range []string{"123", "456"} {
		if _, err := os.Stat(filepath.Join(baseDir, name+".bak")); err != nil {
			t.Fatalf("expected %s.bak: %v", name, err)
		}
	}
	// Restore with reverseFailed=false (still should succeed because all succeeded)
	if got := RestoreProfiles(p, false); !got.Success() {
		t.Fatal("RestoreProfiles false should succeed")
	}
}

func TestSetProfileDataFailure(t *testing.T) {
	base := t.TempDir()
	// Create a file where directory should be, to make Profiles() fail
	p := commonUserData.NewPath(base, "age1")
	usersFile := filepath.Join(p.String(), "Users")
	// Ensure parent exists
	_ = os.MkdirAll(p.String(), 0755)
	_ = os.WriteFile(usersFile, []byte("blocker"), 0644)
	// Now Profiles will try to ReadDir on a file, should error
	if got := setProfileData(p); got != profilesUnreadable {
		t.Fatalf("setProfileData = %v, want profilesUnreadable when Users is a file", got)
	}
	if got := BackupProfiles(p); got.Success() {
		t.Fatal("BackupProfiles should fail when setProfileData fails")
	}
	if got := RestoreProfiles(p, true); got.Success() {
		t.Fatal("RestoreProfiles should fail when setProfileData fails")
	}
}

// BackupProfiles is fail-fast: it stops at the first profile it cannot back up
// and returns false. There is no per-element rollback (runProfileMethod has no
// compensation): the profiles already backed up stay backed up, and a profile
// whose backup was refused or never attempted keeps its active data intact.
func TestBackupProfilesFailFastStopsAtFirstFailure(t *testing.T) {
	base := t.TempDir()
	p := commonUserData.NewPath(base, "age1")
	usersDir := filepath.Join(p.String(), "Users")
	if err := os.MkdirAll(usersDir, 0755); err != nil {
		t.Fatal(err)
	}
	// Two active profiles with content...
	for _, name := range []string{"a", "b"} {
		dir := filepath.Join(usersDir, name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "data.txt"), []byte("orig"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	// ...and a pre-existing .bak for "b", which makes its Backup fail
	// (refuseBackupOverExistingBackup). The profile iteration order is not
	// deterministic, so the fail-fast behavior is asserted order-independently:
	// the run fails, and every profile is either untouched (its data still
	// active, no .bak) or completely backed up (.bak holds the data, the active
	// path is empty) — never a broken half state.
	bAlreadyBak := filepath.Join(usersDir, "b.bak")
	if err := os.MkdirAll(bAlreadyBak, 0755); err != nil {
		t.Fatal(err)
	}
	if got := BackupProfiles(p); got.Success() {
		t.Fatal("BackupProfiles should fail when a profile's .bak already exists")
	}
	// Whatever the iteration order, no data may be lost or duplicated: every
	// profile holds its data.txt at exactly one of the active path or the .bak.
	for _, name := range []string{"a", "b"} {
		_, activeErr := os.Stat(filepath.Join(usersDir, name, "data.txt"))
		_, bakErr := os.Stat(filepath.Join(usersDir, name+".bak", "data.txt"))
		if (activeErr == nil) == (bakErr == nil) {
			t.Fatalf("profile %s: its data must be at exactly one of the active path or the .bak (active has data = %v, backup has data = %v)", name, activeErr == nil, bakErr == nil)
		}
	}
}

// The fail-fast itself is deterministic through runProfileMethod with a
// counting method: with stopOnFailed=true the first failing profile stops the
// run, so the method runs exactly once.
func TestRunProfileMethodFailFastStopsAtFirstFailure(t *testing.T) {
	base := t.TempDir()
	p := commonUserData.NewPath(base, "age1")
	usersDir := filepath.Join(p.String(), "Users")
	if err := os.MkdirAll(usersDir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"p1", "p2", "p3"} {
		if err := os.MkdirAll(filepath.Join(usersDir, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	if runProfileMethod(p, func(Data) bool { calls++; return false }, true) {
		t.Fatal("runProfileMethod should return false when every profile fails")
	}
	if calls != 1 {
		t.Fatalf("fail-fast stopped after %d calls, want 1", calls)
	}
}

func TestRunProfileMethodStopOnFailedFalseContinues(t *testing.T) {
	// This tests the continue branch when stopOnFailed false: RestoreProfiles with reverseFailed false should continue on failure
	base := t.TempDir()
	p := commonUserData.NewPath(base, "age2")
	baseDir := p.String()
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"10", "20"} {
		_ = os.MkdirAll(filepath.Join(baseDir, name), 0755)
	}
	// First do Backup so that active -> .bak, leaving active empty
	if !BackupProfiles(p).Success() {
		t.Fatal("initial BackupProfiles failed")
	}
	// Now exercise runProfileMethod with custom methods to cover the continue
	// branch directly.
	called := 0
	mainMethod := func(d Data) bool {
		called++
		if called == 2 {
			return false
		}
		return true
	}
	// Create profiles for age1 to have deterministic 3 entries
	base2 := t.TempDir()
	p2 := commonUserData.NewPath(base2, "age1")
	usersDir2 := filepath.Join(p2.String(), "Users")
	_ = os.MkdirAll(usersDir2, 0755)
	_ = os.MkdirAll(filepath.Join(usersDir2, "p1"), 0755)
	_ = os.MkdirAll(filepath.Join(usersDir2, "p2"), 0755)
	_ = os.MkdirAll(filepath.Join(usersDir2, "p3"), 0755)
	// stopOnFailed=false keeps going past the failed element, but the result is
	// false: there is no per element compensation anymore, so a failure is
	// reported and the remaining elements are still attempted.
	result := runProfileMethod(p2, mainMethod, false)
	if result {
		t.Fatal("runProfileMethod with stopOnFailed false should return false when one fails")
	}
	if called != 3 {
		t.Fatalf("expected 3 calls (continues past the failure), got %d", called)
	}
	// stopOnFailed=true is fail-fast: it stops at the failed element.
	called = 0
	result = runProfileMethod(p2, mainMethod, true)
	if result {
		t.Fatal("expected false when stopOnFailed true and a failure")
	}
	if called != 2 {
		t.Fatalf("expected 2 calls (stops at the failure), got %d", called)
	}
}

func TestBackupProfileAndRestoreProfileDirect(t *testing.T) {
	base := t.TempDir()
	active := filepath.Join(base, "profileX")
	d := Data{Path: active}
	_ = os.MkdirAll(active, 0755)
	_ = os.WriteFile(filepath.Join(active, "f.txt"), []byte("hi"), 0644)
	if !backupProfile(d) {
		t.Fatal("backupProfile failed")
	}
	if !restoreProfile(d) {
		t.Fatal("restoreProfile failed")
	}
}
