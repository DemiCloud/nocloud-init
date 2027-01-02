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

func TestUnitTemplateCanRenameInterfaces(t *testing.T) {
	if strings.Contains(systemdServiceTemplate, "\nPrivateNetwork=") {
		t.Error("PrivateNetwork hides the host interfaces")
	}
	if !strings.Contains(systemdServiceTemplate, " CAP_NET_ADMIN ") {
		t.Error("CAP_NET_ADMIN is required to rename interfaces")
	}
}
