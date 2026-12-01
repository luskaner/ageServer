package bsManagerConfig

import "testing"

func TestDefaultsAreTheManagerDefaults(t *testing.T) {
	configuration := Defaults()
	if configuration.Region != Auto || configuration.Name != Auto {
		t.Fatalf("identity defaults = %+v", configuration)
	}
	if configuration.Host != Auto || configuration.CertsPath != Auto {
		t.Fatalf("network defaults = %+v", configuration)
	}
	if configuration.Executable.Path != Auto {
		t.Fatalf("executable default = %q", configuration.Executable.Path)
	}
	if configuration.Executable.ExtraArgs == nil || len(configuration.Executable.ExtraArgs) != 0 {
		t.Fatalf("extra args default = %#v, want an empty list", configuration.Executable.ExtraArgs)
	}
	if configuration.Ports != (Ports{}) {
		t.Fatalf("ports default = %+v, want zero (auto)", configuration.Ports)
	}
}

func TestOwnedFlagsCoverTheExecutorArguments(t *testing.T) {
	for _, flag := range []string{
		"-region", "-name", "-publicPort", "-relaybroadcastPort",
		"-simulationPeriod", "-bsPort", "-webSocketPort", "-sslCert",
		"-sslKey", "-outOfBandPort",
	} {
		if name, ok := IsOwnedFlag(flag); !ok || name != flag {
			t.Errorf("IsOwnedFlag(%q) = (%q, %v), want it owned", flag, name, ok)
		}
		if name, ok := IsOwnedFlag(flag + "=value"); !ok || name != flag {
			t.Errorf("IsOwnedFlag(%q=value) = (%q, %v), want it owned", flag, name, ok)
		}
	}
	if _, ok := IsOwnedFlag("-custom"); ok {
		t.Error("IsOwnedFlag accepted an argument the manager does not own")
	}
}
