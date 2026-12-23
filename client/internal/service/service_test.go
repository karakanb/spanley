package service

import (
	"strings"
	"testing"
)

func TestServiceDefinitionsCarryAutoUpdateChoice(t *testing.T) {
	for name, render := range map[string]func(string, string, Options) string{
		"launchd": launchdPlist,
		"systemd": systemdUnit,
	} {
		if def := render("/opt/spanley", "/logs", Options{AutoUpdate: true}); strings.Contains(def, "--no-auto-update") {
			t.Errorf("%s: auto-update on, but definition disables it:\n%s", name, def)
		}
		def := render("/opt/spanley", "/logs", Options{AutoUpdate: false})
		if !strings.Contains(def, "--no-auto-update") {
			t.Errorf("%s: auto-update off, but definition does not pass --no-auto-update:\n%s", name, def)
		}
		if strings.Contains(def, "--no-telemetry") || !strings.Contains(render("/opt/spanley", "/logs", Options{NoTelemetry: true}), "--no-telemetry") {
			t.Errorf("%s: definition does not follow the telemetry choice", name)
		}
		if !strings.Contains(def, "/logs/daemon.log") || !strings.Contains(def, "/opt/spanley") {
			t.Errorf("%s: binary or log path missing:\n%s", name, def)
		}
	}
}
