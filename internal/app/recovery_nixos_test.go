package app

import "testing"

type channelRecoverySource struct {
	fakeRecoverySource
	channel string
}

func (s channelRecoverySource) NixOSChannel(string) (string, bool) { return s.channel, s.channel != "" }

func TestOlderNixOSReleaseIsAnAdvisoryWarning(t *testing.T) {
	for channel, want := range map[string]bool{"nixos-26.05": true, "nixos-26.11": false, "nixos-27.05": false, "": false} {
		report := NewRecoveryInspector(channelRecoverySource{channel: channel}).Observe(t.Context(), "/lab")
		condition, found := report.Condition("nixos-outdated")
		if found != want {
			t.Fatalf("%q: warning = %v, want %v", channel, found, want)
		}
		if found && (condition.Blocks != "" || condition.Next.Code != "NIXOS-OUTDATED") {
			t.Fatalf("%q: the warning must be advisory: %+v", channel, condition)
		}
	}
}
