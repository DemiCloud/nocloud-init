package network

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/demicloud/nocloud-init/internal/types"
)

type fakeNIC struct {
	mac     string
	virtual bool
	up      bool
}

func fakeSysNet(t *testing.T, nics map[string]fakeNIC) string {
	t.Helper()
	dir := t.TempDir()
	for name, nic := range nics {
		d := filepath.Join(dir, name)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		flags := "0x1002\n"
		if nic.up {
			flags = "0x1003\n"
		}
		files := map[string]string{"address": nic.mac + "\n", "flags": flags}
		if !nic.virtual {
			files["device"] = ""
		}
		for f, content := range files {
			if err := os.WriteFile(filepath.Join(d, f), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dir
}

func TestRenameInterfaces(t *testing.T) {
	const a, b = "02:00:00:00:00:0a", "02:00:00:00:00:0b"
	tests := []struct {
		name string
		nics map[string]fakeNIC
		want map[string]string
		ops  []string
	}{
		{"rename ignores virtual twin",
			map[string]fakeNIC{"ens18": {mac: a}, "vlan5": {mac: a, virtual: true}},
			map[string]string{a: "eth0"},
			[]string{"ens18>ncrename0", "ncrename0>eth0"}},
		{"swap",
			map[string]fakeNIC{"eth0": {mac: a}, "eth1": {mac: b}},
			map[string]string{a: "eth1", b: "eth0"},
			[]string{"eth0>ncrename0", "eth1>ncrename1", "ncrename0>eth1", "ncrename1>eth0"}},
		{"already named", map[string]fakeNIC{"eth0": {mac: a}}, map[string]string{a: "eth0"}, nil},
		{"up", map[string]fakeNIC{"ens18": {mac: a, up: true}}, map[string]string{a: "eth0"}, nil},
		{"blocked chain",
			map[string]fakeNIC{"x0": {mac: a}, "x1": {mac: b}, "lan": {mac: "02:00:00:00:00:0c"}},
			map[string]string{a: "x1", b: "lan"},
			nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var ops []string
			err := renameInterfaces(tt.want, fakeSysNet(t, tt.nics), func(from, to string) error {
				ops = append(ops, fmt.Sprintf("%s>%s", from, to))
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(ops, tt.ops) {
				t.Errorf("ops = %v, want %v", ops, tt.ops)
			}
		})
	}
}

func TestRenameInterfacesRestoresOnFailure(t *testing.T) {
	var ops []string
	dir := fakeSysNet(t, map[string]fakeNIC{"ens18": {mac: "02:00:00:00:00:0a"}})
	err := renameInterfaces(map[string]string{"02:00:00:00:00:0a": "eth0"}, dir, func(from, to string) error {
		ops = append(ops, from+">"+to)
		if to == "eth0" {
			return os.ErrExist
		}
		return nil
	})
	want := []string{"ens18>ncrename0", "ncrename0>eth0", "ncrename0>ens18"}
	if err == nil || !reflect.DeepEqual(ops, want) {
		t.Errorf("err = %v, ops = %v, want %v", err, ops, want)
	}
}

func TestBondMemberSetNameWritesLink(t *testing.T) {
	dir := t.TempDir()
	var cfg types.NetworkConfig
	data := []byte(`version: 2
ethernets:
  nic0:
    match: {macaddress: "02:00:00:00:00:0a"}
    set-name: lan0
bonds:
  bond0:
    interfaces: [nic0]
    dhcp4: true
`)
	if err := types.UnmarshalNetworkConfig(data, &cfg, true); err != nil {
		t.Fatal(err)
	}
	if err := generateSystemdNetworkConfigTo(cfg, dir, filepath.Join(dir, "resolv.conf")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "10-cloud-init-lan0.link")); err != nil {
		t.Error(err)
	}
	want, err := desiredNames(cfg)
	if err != nil || want["02:00:00:00:00:0a"] != "lan0" {
		t.Errorf("desiredNames = %v, %v", want, err)
	}
}
