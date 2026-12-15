package common

import (
	"slices"
	"testing"

	commonGame "github.com/luskaner/ageServer/common/game"
	gameProc "github.com/luskaner/ageServer/common/process/game"
)

func TestDoWHostsAndCertConfig(t *testing.T) {
	seedGeneratedDomains(t)

	hosts := GameHosts(commonGame.DoW, false)
	if !slices.Equal(hosts, []string{dowRelicDomain}) {
		t.Errorf("GameHosts(DoW) = %v, want [%s]", hosts, dowRelicDomain)
	}

	all := AllHosts(commonGame.DoW, false)
	if !slices.Equal(all, []string{dowRelicDomain}) {
		t.Errorf("AllHosts(DoW) = %v, want [%s]", all, dowRelicDomain)
	}

	if SelfSignedCertGame(commonGame.DoW) {
		t.Errorf("SelfSignedCertGame(DoW) = true, want false (uses CA-signed cert)")
	}

	if !slices.Contains(CertDomains(), dowRelicDomain) {
		t.Errorf("CertDomains() = %v, want to contain %q", CertDomains(), dowRelicDomain)
	}
	for _, forbidden := range []string{dowRelicDomain, "*." + RelicMainDomain + dotTld} {
		if slices.Contains(SelfSignedCertDomains, forbidden) {
			t.Errorf("SelfSignedCertDomains = %v, must not contain %q (would break existing self-signed certs on upgrade)", SelfSignedCertDomains, forbidden)
		}
	}
}

func TestDoWProcessConfig(t *testing.T) {
	procs := gameProc.Processes(commonGame.DoW, true, false, true)
	if !slices.Equal(procs, []string{"W40k.exe"}) {
		t.Errorf("Processes(DoW, steam=true, xbox=true) = %v, want [W40k.exe]", procs)
	}
}
