package service

import (
	"strings"
	"testing"
)

// network-pre.target is passive, so the unit must pull it in itself and must
// not rely on it to get started.
func TestUnitTemplateOrdering(t *testing.T) {
	for _, line := range []string{
		"\nWants=network-pre.target\n",
		"\nBefore=network-pre.target systemd-networkd.service\n",
		"\nWantedBy=multi-user.target\n",
	} {
		if !strings.Contains(systemdServiceTemplate, line) {
			t.Errorf("unit template is missing %q", line)
		}
	}
}
