package network

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/demicloud/nocloud-init/internal/types"
)

func TestNetmaskToCIDR(t *testing.T) {
	tests := []struct {
		netmask string
		want    int
		wantErr bool
	}{
		{"255.255.255.0", 24, false},
		{"255.255.0.0", 16, false},
		{"255.0.0.0", 8, false},
		{"255.255.255.128", 25, false},
		{"255.255.255.252", 30, false},
		{"0.0.0.0", 0, false},
		{"255.255.255.255", 32, false},
		{"not-a-mask", 0, true},
		{"", 0, true},
		{"999.999.999.999", 0, true},
		// non-contiguous mask must be rejected
		{"255.0.255.0", 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.netmask, func(t *testing.T) {
			got, err := netmaskToCIDR(tt.netmask)
			if (err != nil) != tt.wantErr {
				t.Fatalf("netmaskToCIDR(%q) error = %v, wantErr %v", tt.netmask, err, tt.wantErr)
			}
			if err == nil && got != tt.want {
				t.Errorf("netmaskToCIDR(%q) = %d, want %d", tt.netmask, got, tt.want)
			}
		})
	}
}

func TestParseCIDRAddress(t *testing.T) {
	tests := []struct {
		input   string
		wantIP  string
		wantPfx int
		wantErr bool
	}{
		// RFC 5737 documentation addresses
		{"192.0.2.10/24", "192.0.2.10", 24, false},
		{"198.51.100.10/24", "198.51.100.10", 24, false},
		{"203.0.113.1/8", "203.0.113.1", 8, false},
		// netmask notation fallback
		{"192.0.2.10/255.255.255.0", "192.0.2.10", 24, false},
		// invalid
		{"not-an-address", "", 0, true},
		{"192.0.2.10", "", 0, true},
		// Invalid IP with valid CIDR prefix length.
		{"999.999.999.999/24", "", 0, true},
		// Valid IP with non-CIDR, non-dotted-netmask suffix.
		{"192.0.2.10/not-a-mask", "", 0, true},
		// Newline in the IP part of the netmask-notation fallback path must be
		// rejected; previously parseCIDRAddress returned the raw string verbatim,
		// allowing newline injection into generated .network files.
		{"\nevil/255.255.255.0", "", 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			ip, pfx, err := parseCIDRAddress(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseCIDRAddress(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if ip != tt.wantIP {
				t.Errorf("ip = %q, want %q", ip, tt.wantIP)
			}
			if pfx != tt.wantPfx {
				t.Errorf("prefix = %d, want %d", pfx, tt.wantPfx)
			}
		})
	}
}

func TestGenerateSystemdNetworkConfig_V1Static(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "52:54:00:ab:cd:ef",
				Subnets: []types.NetworkConfigV1Subnet{
					{Type: "static", Address: "192.0.2.10", Netmask: "255.255.255.0", Gateway: "192.0.2.1"},
				},
			},
			{
				Type:    "nameserver",
				Address: []string{"192.0.2.1"},
				Search:  []string{"example.com"},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "MACAddress=52:54:00:ab:cd:ef")
	assertFileContains(t, networkFile, "Address=192.0.2.10/24")
	assertFileContains(t, networkFile, "Gateway=192.0.2.1")
	assertFileNotContains(t, networkFile, "DHCP=ipv4")

	linkFile := filepath.Join(dir, "10-cloud-init-eth0.link")
	assertFileContains(t, linkFile, "MACAddress=52:54:00:ab:cd:ef")
	assertFileContains(t, linkFile, "Name=eth0")

	assertFileContains(t, resolvPath, "nameserver 192.0.2.1")
	assertFileContains(t, resolvPath, "search example.com")
}

func TestGenerateSystemdNetworkConfig_V1DHCP(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "aa:bb:cc:dd:ee:ff",
				Subnets: []types.NetworkConfigV1Subnet{
					{Type: "dhcp4"},
				},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "DHCP=ipv4")
	assertFileNotContains(t, networkFile, "\nAddress=")
	assertFileNotContains(t, networkFile, "Gateway=")

	// resolv.conf must not be created when no nameservers are specified.
	if _, err := os.Stat(resolvPath); !os.IsNotExist(err) {
		t.Errorf("resolv.conf should not be created when no nameservers are present")
	}
}

// TestGenerateSystemdNetworkConfig_V1SkipPhysicalWithNoSubnets verifies that a
// physical entry with an empty subnets list is silently skipped and no files
// are written for it, while subsequent entries are still processed.
func TestGenerateSystemdNetworkConfig_V1SkipPhysicalWithNoSubnets(t *testing.T) {
	dir := t.TempDir()

	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				// No subnets — must be silently skipped.
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "aa:bb:cc:dd:ee:ff",
			},
			{
				Type:       "physical",
				Name:       "eth1",
				MacAddress: "bb:cc:dd:ee:ff:00",
				Subnets:    []types.NetworkConfigV1Subnet{{Type: "dhcp4"}},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf")); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() unexpected error: %v", err)
	}

	// eth0 has no subnets and must produce no files.
	if _, err := os.Stat(filepath.Join(dir, "10-cloud-init-eth0.network")); !os.IsNotExist(err) {
		t.Errorf("eth0.network should not be created for an entry with no subnets")
	}
	if _, err := os.Stat(filepath.Join(dir, "10-cloud-init-eth0.link")); !os.IsNotExist(err) {
		t.Errorf("eth0.link should not be created for an entry with no subnets")
	}

	// eth1 must still be configured.
	assertFileContains(t, filepath.Join(dir, "10-cloud-init-eth1.network"), "DHCP=ipv4")
}

func TestGenerateSystemdNetworkConfig_V2Static(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "52:54:00:ab:cd:ef"},
				SetName:   "eth0",
				Addresses: []string{"192.0.2.10/24"},
				Gateway4:  "192.0.2.1",
				Nameservers: struct {
					Addresses []string `yaml:"addresses" json:"addresses"`
					Search    []string `yaml:"search" json:"search"`
				}{
					Addresses: []string{"192.0.2.1"},
					Search:    []string{"example.com"},
				},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "MACAddress=52:54:00:ab:cd:ef")
	assertFileContains(t, networkFile, "Address=192.0.2.10/24")
	assertFileContains(t, networkFile, "Gateway=192.0.2.1")
	assertFileNotContains(t, networkFile, "DHCP=ipv4")

	linkFile := filepath.Join(dir, "10-cloud-init-eth0.link")
	assertFileContains(t, linkFile, "MACAddress=52:54:00:ab:cd:ef")
	assertFileContains(t, linkFile, "Name=eth0")

	assertFileContains(t, resolvPath, "nameserver 192.0.2.1")
	assertFileContains(t, resolvPath, "search example.com")
}

func TestGenerateSystemdNetworkConfig_V2DHCP(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName: "eth0",
				DHCP4:   true,
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "DHCP=ipv4")
	assertFileNotContains(t, networkFile, "\nAddress=")
}

func TestGenerateSystemdNetworkConfig_V2SetNameFallback(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	// set-name omitted: map key should be used as interface name
	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"enp3s0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				DHCP4: true,
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	assertFileContains(t, filepath.Join(dir, "10-cloud-init-enp3s0.network"), "MACAddress=aa:bb:cc:dd:ee:ff")
	assertFileContains(t, filepath.Join(dir, "10-cloud-init-enp3s0.link"), "Name=enp3s0")
}

func TestGenerateSystemdNetworkConfig_V2MTU(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName: "eth0",
				DHCP4:   true,
				MTU:     9000,
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "[Link]")
	assertFileContains(t, networkFile, "MTUBytes=9000")
}

func TestGenerateSystemdNetworkConfig_V2NoMTU(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName: "eth0",
				DHCP4:   true,
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileNotContains(t, networkFile, "MTUBytes=")
}

func TestGenerateSystemdNetworkConfig_V2Optional(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName:  "eth0",
				DHCP4:    true,
				Optional: true,
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "RequiredForOnline=no")
}

func TestGenerateSystemdNetworkConfig_V2NotOptional(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName: "eth0",
				DHCP4:   true,
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileNotContains(t, networkFile, "RequiredForOnline=")
}

// TestGenerateSystemdNetworkConfig_V1MultiNIC verifies generation for a
// Proxmox-style config with two physical interfaces (eth0 DHCP, eth1 static)
// plus a shared nameserver entry.
func TestGenerateSystemdNetworkConfig_V1MultiNIC(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "52:54:00:11:22:33",
				Subnets:    []types.NetworkConfigV1Subnet{{Type: "dhcp4"}},
			},
			{
				Type:       "physical",
				Name:       "eth1",
				MacAddress: "52:54:00:44:55:66",
				Subnets: []types.NetworkConfigV1Subnet{
					{Type: "static", Address: "198.51.100.10", Netmask: "255.255.255.0", Gateway: "198.51.100.1"},
				},
			},
			{
				Type:    "nameserver",
				Address: []string{"192.0.2.1"},
				Search:  []string{"example.com"},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	// eth0 — DHCP
	eth0Net := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, eth0Net, "MACAddress=52:54:00:11:22:33")
	assertFileContains(t, eth0Net, "DHCP=ipv4")
	assertFileNotContains(t, eth0Net, "\nAddress=")
	assertFileContains(t, filepath.Join(dir, "10-cloud-init-eth0.link"), "Name=eth0")

	// eth1 — static
	eth1Net := filepath.Join(dir, "10-cloud-init-eth1.network")
	assertFileContains(t, eth1Net, "MACAddress=52:54:00:44:55:66")
	assertFileContains(t, eth1Net, "Address=198.51.100.10/24")
	assertFileContains(t, eth1Net, "Gateway=198.51.100.1")
	assertFileNotContains(t, eth1Net, "DHCP=ipv4")
	assertFileContains(t, filepath.Join(dir, "10-cloud-init-eth1.link"), "Name=eth1")

	// shared nameserver
	assertFileContains(t, resolvPath, "nameserver 192.0.2.1")
	assertFileContains(t, resolvPath, "search example.com")
}

// TestGenerateSystemdNetworkConfig_V1MultipleNameserverEntries verifies that
// two separate nameserver entries are merged rather than the last one winning.
func TestGenerateSystemdNetworkConfig_V1MultipleNameserverEntries(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "aa:bb:cc:dd:ee:ff",
				Subnets:    []types.NetworkConfigV1Subnet{{Type: "dhcp4"}},
			},
			{
				Type:    "nameserver",
				Address: []string{"192.0.2.1"},
				Search:  []string{"example.com"},
			},
			{
				Type:    "nameserver",
				Address: []string{"192.0.2.2"},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	// Both nameservers must appear — the second entry must not overwrite the first.
	assertFileContains(t, resolvPath, "nameserver 192.0.2.1")
	assertFileContains(t, resolvPath, "nameserver 192.0.2.2")
	// Search domain from the first nameserver entry must not be lost when a
	// second nameserver entry has no search domain.
	assertFileContains(t, resolvPath, "search example.com")
}

func TestGenerateSystemdNetworkConfig_V1InvalidMAC(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "not-a-mac",
				Subnets:    []types.NetworkConfigV1Subnet{{Type: "dhcp4"}},
			},
		},
	}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid MAC address, got nil")
	}
	if !strings.Contains(err.Error(), "invalid MAC address") {
		t.Errorf("error %q should mention invalid MAC address", err.Error())
	}
}

func TestGenerateSystemdNetworkConfig_V2InvalidMAC(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "gg:hh:ii:jj:kk:ll"},
				SetName: "eth0",
				DHCP4:   true,
			},
		},
	}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid MAC address, got nil")
	}
	if !strings.Contains(err.Error(), "invalid MAC address") {
		t.Errorf("error %q should mention invalid MAC address", err.Error())
	}
}

func TestIsValidMACAddress(t *testing.T) {
	valid := []string{
		"52:54:00:ab:cd:ef",
		"AA:BB:CC:DD:EE:FF",
		"01-23-45-67-89-ab",
		"0123.4567.89ab",
	}
	for _, mac := range valid {
		if !isValidMACAddress(mac) {
			t.Errorf("isValidMACAddress(%q) = false, want true", mac)
		}
	}

	invalid := []string{
		"not-a-mac",
		"gg:hh:ii:jj:kk:ll",
		"52:54:00:ab:cd",
		"52:54:00:ab:cd:ef:00:extra",
		"",
	}
	for _, mac := range invalid {
		if isValidMACAddress(mac) {
			t.Errorf("isValidMACAddress(%q) = true, want false", mac)
		}
	}
}

func TestIsValidInterfaceName(t *testing.T) {
	valid := []string{"eth0", "enp3s0", "eth0:1", "eth_0", "eth-0", "lo", "wlan0"}
	for _, name := range valid {
		if !isValidInterfaceName(name) {
			t.Errorf("isValidInterfaceName(%q) = false, want true", name)
		}
	}

	invalid := []string{"", "../etc/passwd", "eth0/bad", "eth0\x00null", "eth0.1", "eth 0", "eth0!"}
	for _, name := range invalid {
		if isValidInterfaceName(name) {
			t.Errorf("isValidInterfaceName(%q) = true, want false", name)
		}
	}
}

func TestGenerateSystemdNetworkConfig_V1InvalidInterfaceName(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "../evil",
				MacAddress: "aa:bb:cc:dd:ee:ff",
				Subnets:    []types.NetworkConfigV1Subnet{{Type: "dhcp4"}},
			},
		},
	}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid interface name, got nil")
	}
	if !strings.Contains(err.Error(), "invalid interface name") {
		t.Errorf("error %q should mention invalid interface name", err.Error())
	}
}

func TestGenerateSystemdNetworkConfig_V2InvalidInterfaceName(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"../evil": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				DHCP4: true,
			},
		},
	}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid interface name, got nil")
	}
	if !strings.Contains(err.Error(), "invalid interface name") {
		t.Errorf("error %q should mention invalid interface name", err.Error())
	}
}

func TestGenerateSystemdNetworkConfig_V2InvalidSetName(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName: "../../etc/cron.d/evil",
				DHCP4:   true,
			},
		},
	}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid set-name, got nil")
	}
	if !strings.Contains(err.Error(), "invalid interface name") {
		t.Errorf("error %q should mention invalid interface name", err.Error())
	}
}

func TestGenerateSystemdNetworkConfig_UnsupportedVersion(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{Version: 3}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for unsupported version, got nil")
	}
	if !strings.Contains(err.Error(), "unsupported") {
		t.Errorf("error %q should mention unsupported version", err.Error())
	}
}

func TestUpdateResolvConfAt_AtomicWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "resolv.conf")

	if err := updateResolvConfAt(path, []string{"1.1.1.1", "8.8.8.8"}, "example.com"); err != nil {
		t.Fatalf("updateResolvConfAt() error = %v", err)
	}

	// Target must exist with expected content.
	assertFileContains(t, path, "nameserver 1.1.1.1")
	assertFileContains(t, path, "nameserver 8.8.8.8")
	assertFileContains(t, path, "search example.com")
	assertFileNotContains(t, path, "trust-ad")

	// No temp files must be left behind in the directory.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if e.Name() != "resolv.conf" {
			t.Errorf("unexpected leftover file in dir: %s", e.Name())
		}
	}
}

func TestUpdateResolvConfAt_EmptySearchDomain(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "resolv.conf")

	if err := updateResolvConfAt(path, []string{"1.1.1.1"}, ""); err != nil {
		t.Fatalf("updateResolvConfAt() error = %v", err)
	}

	// No search line should appear when search domain is empty.
	assertFileNotContains(t, path, "search")
	assertFileContains(t, path, "nameserver 1.1.1.1")
	assertFileContains(t, path, "options edns0")
}

func TestUpdateResolvConfAt_SymlinkSkipped(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real-resolv.conf")
	link := filepath.Join(dir, "resolv.conf")

	if err := os.WriteFile(target, []byte("# real\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	// Should return nil — symlink means a stub resolver owns resolv.conf.
	if err := updateResolvConfAt(link, []string{"1.1.1.1"}, "example.com"); err != nil {
		t.Fatalf("expected nil for symlink target, got %v", err)
	}

	// The symlink target must be untouched.
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "# real\n" {
		t.Errorf("symlink target was modified; got %q", string(got))
	}
}

// TestGenerateSystemdNetworkConfig_V2DuplicateNameservers verifies that when two
// interfaces share a nameserver, only one nameserver line appears in resolv.conf.
func TestGenerateSystemdNetworkConfig_V2DuplicateNameservers(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	sharedNS := struct {
		Addresses []string `yaml:"addresses" json:"addresses"`
		Search    []string `yaml:"search" json:"search"`
	}{
		Addresses: []string{"192.0.2.1"},
		Search:    []string{"example.com"},
	}

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "52:54:00:11:22:33"},
				SetName:     "eth0",
				DHCP4:       true,
				Nameservers: sharedNS,
			},
			"eth1": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "52:54:00:44:55:66"},
				SetName:     "eth1",
				DHCP4:       true,
				Nameservers: sharedNS,
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	content, err := os.ReadFile(resolvPath)
	if err != nil {
		t.Fatalf("failed to read resolv.conf: %v", err)
	}
	got := string(content)

	// Exactly one nameserver line must appear for the shared address.
	count := strings.Count(got, "nameserver 192.0.2.1")
	if count != 1 {
		t.Errorf("expected exactly 1 occurrence of 'nameserver 192.0.2.1', got %d\n%s", count, got)
	}
}

// TestGenerateSystemdNetworkConfig_V1NoMAC verifies that when a v1 physical
// interface has no mac_address, the .network file matches by Name= and no
// .link file is created.
func TestGenerateSystemdNetworkConfig_V1NoMAC(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:    "physical",
				Name:    "eth0",
				Subnets: []types.NetworkConfigV1Subnet{{Type: "dhcp4"}},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "Name=eth0")
	assertFileNotContains(t, networkFile, "MACAddress=")

	// No .link file must be created when there is no MAC to match on.
	linkFile := filepath.Join(dir, "10-cloud-init-eth0.link")
	if _, err := os.Stat(linkFile); !os.IsNotExist(err) {
		t.Errorf(".link file should not be created when MAC address is absent")
	}
}

// TestGenerateSystemdNetworkConfig_V2NoMAC verifies that when a v2 ethernet
// entry has no match.macaddress, the .network file matches by Name= and no
// .link file is created.
func TestGenerateSystemdNetworkConfig_V2NoMAC(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				SetName: "eth0",
				DHCP4:   true,
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "Name=eth0")
	assertFileNotContains(t, networkFile, "MACAddress=")

	// No .link file must be created when there is no MAC to match on.
	linkFile := filepath.Join(dir, "10-cloud-init-eth0.link")
	if _, err := os.Stat(linkFile); !os.IsNotExist(err) {
		t.Errorf(".link file should not be created when MAC address is absent")
	}
}

func TestGenerateSystemdNetworkConfig_V1InvalidAddress(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "aa:bb:cc:dd:ee:ff",
				Subnets: []types.NetworkConfigV1Subnet{
					{Type: "static", Address: "not-an-ip", Netmask: "255.255.255.0", Gateway: "192.0.2.1"},
				},
			},
		},
	}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid address, got nil")
	}
	if !strings.Contains(err.Error(), "invalid address") {
		t.Errorf("error %q should mention invalid address", err.Error())
	}
}

func TestGenerateSystemdNetworkConfig_V1InvalidGateway(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "aa:bb:cc:dd:ee:ff",
				Subnets: []types.NetworkConfigV1Subnet{
					{Type: "static", Address: "192.0.2.10", Netmask: "255.255.255.0", Gateway: "not-an-ip"},
				},
			},
		},
	}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid gateway, got nil")
	}
	if !strings.Contains(err.Error(), "invalid gateway") {
		t.Errorf("error %q should mention invalid gateway", err.Error())
	}
}

func TestGenerateSystemdNetworkConfig_V2InvalidGateway4(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName:   "eth0",
				Addresses: []string{"192.0.2.10/24"},
				Gateway4:  "not-an-ip",
			},
		},
	}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid gateway4, got nil")
	}
	if !strings.Contains(err.Error(), "invalid gateway4") {
		t.Errorf("error %q should mention invalid gateway4", err.Error())
	}
}

// TestGenerateSystemdNetworkConfig_V2StaticNoAddresses verifies that a v2
// static interface with no addresses and DHCP4 unset returns an error.
func TestGenerateSystemdNetworkConfig_V2StaticNoAddresses(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName: "eth0",
				// DHCP4 = false (default), Addresses = nil — must be rejected.
			},
		},
	}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for static interface with no addresses, got nil")
	}
	if !strings.Contains(err.Error(), "no addresses") {
		t.Errorf("error %q should mention \"no addresses\"", err.Error())
	}
}

// TestGenerateSystemdNetworkConfig_V2InvalidNameserverAddress verifies that an
// invalid nameserver IP address inside a v2 ethernet entry is rejected.
func TestGenerateSystemdNetworkConfig_V2InvalidNameserverAddress(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName: "eth0",
				DHCP4:   true,
				Nameservers: struct {
					Addresses []string `yaml:"addresses" json:"addresses"`
					Search    []string `yaml:"search" json:"search"`
				}{
					Addresses: []string{"not-an-ip"},
				},
			},
		},
	}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid v2 nameserver address, got nil")
	}
	if !strings.Contains(err.Error(), "invalid nameserver address") {
		t.Errorf("error %q should mention invalid nameserver address", err.Error())
	}
}

// TestGenerateSystemdNetworkConfig_V2InvalidSearchDomain verifies that an
// invalid search domain inside a v2 ethernet nameservers block is rejected.
func TestGenerateSystemdNetworkConfig_V2InvalidSearchDomain(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName: "eth0",
				DHCP4:   true,
				Nameservers: struct {
					Addresses []string `yaml:"addresses" json:"addresses"`
					Search    []string `yaml:"search" json:"search"`
				}{
					Addresses: []string{"192.0.2.1"},
					Search:    []string{"invalid domain!"},
				},
			},
		},
	}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid v2 search domain, got nil")
	}
	if !strings.Contains(err.Error(), "invalid search domain") {
		t.Errorf("error %q should mention invalid search domain", err.Error())
	}
}

func TestGenerateSystemdNetworkConfig_InvalidNameserver(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "aa:bb:cc:dd:ee:ff",
				Subnets:    []types.NetworkConfigV1Subnet{{Type: "dhcp4"}},
			},
			{
				Type:    "nameserver",
				Address: []string{"not-an-ip"},
			},
		},
	}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid nameserver, got nil")
	}
	if !strings.Contains(err.Error(), "invalid nameserver address") {
		t.Errorf("error %q should mention invalid nameserver address", err.Error())
	}
}

func TestGenerateSystemdNetworkConfig_InvalidSearchDomain(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "aa:bb:cc:dd:ee:ff",
				Subnets:    []types.NetworkConfigV1Subnet{{Type: "dhcp4"}},
			},
			{
				Type:    "nameserver",
				Address: []string{"192.0.2.1"},
				Search:  []string{"invalid domain!"},
			},
		},
	}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid search domain, got nil")
	}
	if !strings.Contains(err.Error(), "invalid search domain") {
		t.Errorf("error %q should mention invalid search domain", err.Error())
	}
}

func TestIsValidDomain(t *testing.T) {
	valid := []string{
		"example.com",
		"sub.example.com",
		"example",
		"my-host.example.org",
		strings.Repeat("a", 63) + ".com",
	}
	for _, d := range valid {
		if !isValidDomain(d) {
			t.Errorf("isValidDomain(%q) = false, want true", d)
		}
	}

	invalid := []string{
		"",
		"invalid domain",
		"domain!",
		"domain\ninjection",
		"-leading.com",
		"trailing-.com",
		"double..dot.com",
		strings.Repeat("a", 254),
		strings.Repeat("a", 64) + ".com",
	}
	for _, d := range invalid {
		if isValidDomain(d) {
			t.Errorf("isValidDomain(%q) = true, want false", d)
		}
	}
}

func TestIsValidIPAddress(t *testing.T) {
	valid := []string{"192.0.2.1", "10.0.0.1", "::1", "2001:db8::1"}
	for _, ip := range valid {
		if !isValidIPAddress(ip) {
			t.Errorf("isValidIPAddress(%q) = false, want true", ip)
		}
	}
	invalid := []string{"", "not-an-ip", "256.0.0.1", "192.0.2", "example.com"}
	for _, ip := range invalid {
		if isValidIPAddress(ip) {
			t.Errorf("isValidIPAddress(%q) = true, want false", ip)
		}
	}
}

func TestDeduplicateStrings(t *testing.T) {
	tests := []struct {
		name  string
		input []string
		want  []string
	}{
		{"nil slice", nil, []string{}},
		{"empty slice", []string{}, []string{}},
		{"no duplicates", []string{"a", "b", "c"}, []string{"a", "b", "c"}},
		{"all same", []string{"x", "x", "x"}, []string{"x"}},
		{"preserves first-seen order", []string{"b", "a", "b", "c", "a"}, []string{"b", "a", "c"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := deduplicateStrings(tt.input)
			if len(got) != len(tt.want) {
				t.Fatalf("len = %d, want %d: got %v", len(got), len(tt.want), got)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Errorf("[%d] = %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}

// TestGeneratedNetworkFilesHaveCorrectPermissions verifies that network config
// files written by writeNetworkFile and updateResolvConfAt are created with
// mode 0644, not the default 0600 from os.CreateTemp.
func TestGeneratedNetworkFilesHaveCorrectPermissions(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "52:54:00:ab:cd:ef",
				Subnets:    []types.NetworkConfigV1Subnet{{Type: "dhcp4"}},
			},
			{
				Type:    "nameserver",
				Address: []string{"192.0.2.1"},
				Search:  []string{"example.com"},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	checkPerm := func(path string) {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("os.Stat(%s): %v", path, err)
		}
		if got := info.Mode().Perm(); got != 0644 {
			t.Errorf("%s: permissions = %04o, want 0644", filepath.Base(path), got)
		}
	}
	checkPerm(filepath.Join(dir, "10-cloud-init-eth0.network"))
	checkPerm(filepath.Join(dir, "10-cloud-init-eth0.link"))
	checkPerm(resolvPath)
}

// TestGenerateSystemdNetworkConfig_V2DuplicateSearchDomains verifies that when
// two interfaces share a search domain, only one entry appears in resolv.conf.
func TestGenerateSystemdNetworkConfig_V2DuplicateSearchDomains(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	sharedNS := struct {
		Addresses []string `yaml:"addresses" json:"addresses"`
		Search    []string `yaml:"search" json:"search"`
	}{
		Addresses: []string{"192.0.2.1"},
		Search:    []string{"example.com"},
	}

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "52:54:00:11:22:33"},
				SetName:     "eth0",
				DHCP4:       true,
				Nameservers: sharedNS,
			},
			"eth1": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "52:54:00:44:55:66"},
				SetName:     "eth1",
				DHCP4:       true,
				Nameservers: sharedNS,
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	content, err := os.ReadFile(resolvPath)
	if err != nil {
		t.Fatalf("failed to read resolv.conf: %v", err)
	}
	got := string(content)

	// The shared search domain must appear exactly once.
	count := strings.Count(got, "example.com")
	if count != 1 {
		t.Errorf("expected exactly 1 occurrence of 'example.com', got %d\n%s", count, got)
	}
}

// TestGenerateSystemdNetworkConfig_V1DuplicateSearchDomains verifies that
// duplicate search domains from multiple nameserver entries are collapsed.
func TestGenerateSystemdNetworkConfig_V1DuplicateSearchDomains(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "aa:bb:cc:dd:ee:ff",
				Subnets:    []types.NetworkConfigV1Subnet{{Type: "dhcp4"}},
			},
			{
				Type:    "nameserver",
				Address: []string{"192.0.2.1"},
				Search:  []string{"example.com"},
			},
			{
				Type:    "nameserver",
				Address: []string{"192.0.2.2"},
				Search:  []string{"example.com"}, // duplicate
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	content, err := os.ReadFile(resolvPath)
	if err != nil {
		t.Fatalf("failed to read resolv.conf: %v", err)
	}
	got := string(content)

	count := strings.Count(got, "example.com")
	if count != 1 {
		t.Errorf("expected exactly 1 occurrence of 'example.com', got %d\n%s", count, got)
	}
}

// TestCleanStaleCIDataFiles verifies that stale 10-cloud-init-* files from a
// previous run are removed before new files are written.  This is the
// correctness property that makes the tool safe to re-run every boot: removing
// a NIC from the hypervisor UI must not leave a stale .network/.link file
// that systemd-networkd would try to apply.
func TestCleanStaleCIDataFiles(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	// Simulate a previous run that had eth0 + eth1.
	staleFiles := []string{
		filepath.Join(dir, "10-cloud-init-eth0.network"),
		filepath.Join(dir, "10-cloud-init-eth0.link"),
		filepath.Join(dir, "10-cloud-init-eth1.network"),
		filepath.Join(dir, "10-cloud-init-eth1.link"),
	}
	for _, f := range staleFiles {
		if err := os.WriteFile(f, []byte("# stale\n"), 0644); err != nil {
			t.Fatalf("failed to create stale file %s: %v", f, err)
		}
	}

	// New config: only eth0 remains.
	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "52:54:00:ab:cd:ef",
				Subnets:    []types.NetworkConfigV1Subnet{{Type: "dhcp4"}},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	// eth0 files must be present with new content (not the stale placeholder).
	assertFileContains(t, filepath.Join(dir, "10-cloud-init-eth0.network"), "MACAddress=52:54:00:ab:cd:ef")
	assertFileNotContains(t, filepath.Join(dir, "10-cloud-init-eth0.network"), "# stale")

	// eth1 files must be gone.
	for _, name := range []string{"10-cloud-init-eth1.network", "10-cloud-init-eth1.link"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("stale file %s should have been removed", name)
		}
	}
}

// TestGenerateSystemdNetworkConfig_V2MultipleAddresses verifies that when an
// interface has more than one address all of them are emitted as separate
// Address= lines in the generated .network file.
func TestGenerateSystemdNetworkConfig_V2MultipleAddresses(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "52:54:00:ab:cd:ef"},
				SetName:   "eth0",
				Addresses: []string{"192.0.2.10/24", "198.51.100.10/24"},
				Gateway4:  "192.0.2.1",
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "Address=192.0.2.10/24")
	assertFileContains(t, networkFile, "Address=198.51.100.10/24")
	assertFileContains(t, networkFile, "Gateway=192.0.2.1")
	assertFileNotContains(t, networkFile, "DHCP=ipv4")
}

// TestGenerateSystemdNetworkConfig_V1MultipleSubnets verifies that when a
// physical interface has more than one static subnet, all addresses are emitted
// and only the first non-empty gateway is used.
func TestGenerateSystemdNetworkConfig_V1MultipleSubnets(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "52:54:00:ab:cd:ef",
				Subnets: []types.NetworkConfigV1Subnet{
					{Type: "static", Address: "192.0.2.10", Netmask: "255.255.255.0", Gateway: "192.0.2.1"},
					{Type: "static", Address: "198.51.100.10", Netmask: "255.255.255.0"},
				},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "Address=192.0.2.10/24")
	assertFileContains(t, networkFile, "Address=198.51.100.10/24")
	assertFileContains(t, networkFile, "Gateway=192.0.2.1")
	assertFileNotContains(t, networkFile, "DHCP=ipv4")
}

// TestGenerateSystemdNetworkConfig_V2DHCP6Only verifies that dhcp6=true with
// dhcp4=false emits DHCP=ipv6 and not DHCP=ipv4 or DHCP=yes.
func TestGenerateSystemdNetworkConfig_V2DHCP6Only(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName: "eth0",
				DHCP6:   true,
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "DHCP=ipv6")
	assertFileNotContains(t, networkFile, "DHCP=ipv4")
	assertFileNotContains(t, networkFile, "DHCP=yes")
	assertFileNotContains(t, networkFile, "\nAddress=")
}

// TestGenerateSystemdNetworkConfig_V2DHCPDualStack verifies that dhcp4=true +
// dhcp6=true emits DHCP=yes and not DHCP=ipv4 or DHCP=ipv6.
func TestGenerateSystemdNetworkConfig_V2DHCPDualStack(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName: "eth0",
				DHCP4:   true,
				DHCP6:   true,
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "DHCP=yes")
	assertFileNotContains(t, networkFile, "DHCP=ipv4")
	assertFileNotContains(t, networkFile, "DHCP=ipv6")
}

// TestGenerateSystemdNetworkConfig_V2Gateway6 verifies that gateway6 produces
// a [Route] section with the IPv6 gateway address.
func TestGenerateSystemdNetworkConfig_V2Gateway6(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName:   "eth0",
				Addresses: []string{"192.0.2.10/24"},
				Gateway4:  "192.0.2.1",
				Gateway6:  "2001:db8::1",
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "[Route]")
	assertFileContains(t, networkFile, "Gateway=2001:db8::1")
	// IPv4 gateway must still appear in [Network].
	assertFileContains(t, networkFile, "Gateway=192.0.2.1")
}

// TestGenerateSystemdNetworkConfig_V2NoGateway6 verifies that when gateway6 is
// unset no [Route] section is emitted.
func TestGenerateSystemdNetworkConfig_V2NoGateway6(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName:   "eth0",
				Addresses: []string{"192.0.2.10/24"},
				Gateway4:  "192.0.2.1",
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileNotContains(t, networkFile, "[Route]")
}

// TestGenerateSystemdNetworkConfig_V2InvalidGateway6 verifies that a
// non-IP gateway6 value is rejected before any files are written.
func TestGenerateSystemdNetworkConfig_V2InvalidGateway6(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName:   "eth0",
				Addresses: []string{"192.0.2.10/24"},
				Gateway6:  "not-an-ip",
			},
		},
	}
	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid gateway6, got nil")
	}
	if !strings.Contains(err.Error(), "invalid gateway6") {
		t.Errorf("error %q should mention invalid gateway6", err.Error())
	}
}

func assertFileContains(t *testing.T, path, substr string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read %s: %v", path, err)
	}
	if !strings.Contains(string(b), substr) {
		t.Errorf("%s: expected to contain %q\ngot:\n%s", filepath.Base(path), substr, string(b))
	}
}

func assertFileNotContains(t *testing.T, path, substr string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read %s: %v", path, err)
	}
	if strings.Contains(string(b), substr) {
		t.Errorf("%s: expected NOT to contain %q\ngot:\n%s", filepath.Base(path), substr, string(b))
	}
}

func TestGenerateV2NetworkConfigVLAN(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Addresses: []string{"192.0.2.10/24"},
				Gateway4:  "192.0.2.1",
			},
		},
		VLANs: map[string]types.NetworkConfigV2VLAN{
			"vlan10": {ID: 10, Link: "eth0", NetworkConfigV2Ethernet: types.NetworkConfigV2Ethernet{DHCP4: true}},
			"vlan20": {ID: 20, Link: "eth0", NetworkConfigV2Ethernet: types.NetworkConfigV2Ethernet{Addresses: []string{"10.20.0.5/24"}, Gateway4: "10.20.0.1"}},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	// Parent .network should list both VLANs
	ethNet := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, ethNet, "VLAN=vlan10")
	assertFileContains(t, ethNet, "VLAN=vlan20")

	// vlan10 .netdev
	vlan10Netdev := filepath.Join(dir, "10-cloud-init-vlan10.netdev")
	assertFileContains(t, vlan10Netdev, "Kind=vlan")
	assertFileContains(t, vlan10Netdev, "Id=10")
	assertFileContains(t, vlan10Netdev, "Name=vlan10")

	// vlan10 .network (DHCP)
	vlan10Net := filepath.Join(dir, "10-cloud-init-vlan10.network")
	assertFileContains(t, vlan10Net, "DHCP=ipv4")

	// vlan20 .netdev
	vlan20Netdev := filepath.Join(dir, "10-cloud-init-vlan20.netdev")
	assertFileContains(t, vlan20Netdev, "Kind=vlan")
	assertFileContains(t, vlan20Netdev, "Id=20")

	// vlan20 .network (static)
	vlan20Net := filepath.Join(dir, "10-cloud-init-vlan20.network")
	assertFileContains(t, vlan20Net, "Address=10.20.0.5/24")
	assertFileContains(t, vlan20Net, "Gateway=10.20.0.1")
}

func TestGenerateV2NetworkConfigVLANInvalidID(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {DHCP4: true},
		},
		VLANs: map[string]types.NetworkConfigV2VLAN{
			"badboi": {ID: 9999, Link: "eth0"},
		},
	}
	if err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf")); err == nil {
		t.Fatal("expected error for VLAN ID out of range, got nil")
	}
}

func TestGenerateV2NetworkConfigVLANMissingLink(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {DHCP4: true},
		},
		VLANs: map[string]types.NetworkConfigV2VLAN{
			"vlan5": {ID: 5},
		},
	}
	if err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf")); err == nil {
		t.Fatal("expected error for missing VLAN link, got nil")
	}
}

func TestParseNetworkConfigV2VLAN(t *testing.T) {
	data, err := os.ReadFile("../../internal/types/testdata/nocloud-network-v2-vlan.yaml")
	if err != nil {
		// Try relative path from network package
		data, err = os.ReadFile("../types/testdata/nocloud-network-v2-vlan.yaml")
		if err != nil {
			t.Fatalf("failed to read testdata: %v", err)
		}
	}
	var cfg types.NetworkConfig
	if err := types.UnmarshalNetworkConfig(data, &cfg, false); err != nil {
		t.Fatalf("UnmarshalNetworkConfig() error = %v", err)
	}
	if len(cfg.VLANs) != 2 {
		t.Fatalf("len(VLANs) = %d, want 2", len(cfg.VLANs))
	}
	v10, ok := cfg.VLANs["vlan10"]
	if !ok {
		t.Fatal("vlan10 not found")
	}
	if v10.ID != 10 {
		t.Errorf("vlan10.ID = %d, want 10", v10.ID)
	}
	if v10.Link != "eth0" {
		t.Errorf("vlan10.Link = %q, want %q", v10.Link, "eth0")
	}
	if !v10.DHCP4 {
		t.Errorf("vlan10.DHCP4 = false, want true")
	}
}

func TestGenerateV2NetworkConfigBond(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {},
			"eth1": {},
		},
		Bonds: map[string]types.NetworkConfigV2Bond{
			"bond0": {
				Interfaces:              []string{"eth0", "eth1"},
				NetworkConfigV2Ethernet: types.NetworkConfigV2Ethernet{DHCP4: true},
				Parameters: types.NetworkConfigV2BondParameters{
					Mode:               "active-backup",
					MIIMonitorInterval: "100ms",
				},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	// bond0 .netdev
	bondNetdev := filepath.Join(dir, "10-cloud-init-bond0.netdev")
	assertFileContains(t, bondNetdev, "Kind=bond")
	assertFileContains(t, bondNetdev, "Mode=active-backup")
	assertFileContains(t, bondNetdev, "MIIMonitorSec=100ms")

	// bond0 .network (DHCP)
	bondNet := filepath.Join(dir, "10-cloud-init-bond0.network")
	assertFileContains(t, bondNet, "DHCP=ipv4")

	// member .network files
	for _, member := range []string{"eth0", "eth1"} {
		memberNet := filepath.Join(dir, "10-cloud-init-"+member+"-bond.network")
		assertFileContains(t, memberNet, "Bond=bond0")
		assertFileContains(t, memberNet, "Name="+member)
	}
}

func TestGenerateV2NetworkConfigBondNoInterfaces(t *testing.T) {
	dir := t.TempDir()
	config := types.NetworkConfig{
		Version: 2,
		Bonds: map[string]types.NetworkConfigV2Bond{
			"bond0": {Interfaces: []string{}, NetworkConfigV2Ethernet: types.NetworkConfigV2Ethernet{DHCP4: true}},
		},
	}
	if err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf")); err == nil {
		t.Fatal("expected error for bond with no interfaces, got nil")
	}
}

func TestParseNetworkConfigV2Bond(t *testing.T) {
	data, err := os.ReadFile("../types/testdata/nocloud-network-v2-bond.yaml")
	if err != nil {
		t.Fatalf("failed to read testdata: %v", err)
	}
	var cfg types.NetworkConfig
	if err := types.UnmarshalNetworkConfig(data, &cfg, false); err != nil {
		t.Fatalf("UnmarshalNetworkConfig() error = %v", err)
	}
	if len(cfg.Bonds) != 1 {
		t.Fatalf("len(Bonds) = %d, want 1", len(cfg.Bonds))
	}
	b, ok := cfg.Bonds["bond0"]
	if !ok {
		t.Fatal("bond0 not found")
	}
	if len(b.Interfaces) != 2 {
		t.Errorf("bond0.Interfaces = %v, want [eth0 eth1]", b.Interfaces)
	}
	if !b.DHCP4 {
		t.Errorf("bond0.DHCP4 = false, want true")
	}
	if b.Parameters.Mode != "active-backup" {
		t.Errorf("bond0.Parameters.Mode = %q, want %q", b.Parameters.Mode, "active-backup")
	}
}

func TestGenerateV1NetworkConfigPerIfaceDNS(t *testing.T) {
	data, err := os.ReadFile("../types/testdata/nocloud-network-v1-per-iface-dns.yaml")
	if err != nil {
		t.Fatalf("failed to read testdata: %v", err)
	}
	var cfg types.NetworkConfig
	if err := types.UnmarshalNetworkConfig(data, &cfg, false); err != nil {
		t.Fatalf("UnmarshalNetworkConfig() error = %v", err)
	}

	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")
	if err := generateSystemdNetworkConfigTo(cfg, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	// resolv.conf should contain all nameservers from both interfaces (deduplicated)
	assertFileContains(t, resolvPath, "nameserver 192.0.2.53")
	assertFileContains(t, resolvPath, "nameserver 8.8.8.8")
	assertFileContains(t, resolvPath, "nameserver 10.0.0.53")
	// search domains from eth0
	assertFileContains(t, resolvPath, "example.com")
	assertFileContains(t, resolvPath, "local")
}

func TestGenerateV1NetworkConfigSubnetDNSMergedWithGlobal(t *testing.T) {
	// Per-interface and global nameserver entries should both appear in resolv.conf.
	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "52:54:00:ab:cd:ef",
				Subnets: []types.NetworkConfigV1Subnet{
					{
						Type:           "static",
						Address:        "192.0.2.10",
						Netmask:        "255.255.255.0",
						DNSNameservers: []string{"192.0.2.53"},
					},
				},
			},
			{
				Type:    "nameserver",
				Address: []string{"8.8.8.8"},
				Search:  []string{"example.com"},
			},
		},
	}

	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")
	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	assertFileContains(t, resolvPath, "nameserver 192.0.2.53")
	assertFileContains(t, resolvPath, "nameserver 8.8.8.8")
	assertFileContains(t, resolvPath, "example.com")
}

// ── V1 dhcp6 ──────────────────────────────────────────────────────────────────

func TestGenerateSystemdNetworkConfig_V1DHCP6(t *testing.T) {
	dir := t.TempDir()

	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "aa:bb:cc:dd:ee:ff",
				Subnets:    []types.NetworkConfigV1Subnet{{Type: "dhcp6"}},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf")); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "DHCP=ipv6")
	assertFileNotContains(t, networkFile, "DHCP=ipv4")
	assertFileNotContains(t, networkFile, "DHCP=yes")
	assertFileNotContains(t, networkFile, "\nAddress=")
}

func TestGenerateSystemdNetworkConfig_V1DHCP4and6(t *testing.T) {
	dir := t.TempDir()

	config := types.NetworkConfig{
		Version: 1,
		Config: []types.NetworkConfigV1Entry{
			{
				Type:       "physical",
				Name:       "eth0",
				MacAddress: "aa:bb:cc:dd:ee:ff",
				Subnets: []types.NetworkConfigV1Subnet{
					{Type: "dhcp4"},
					{Type: "dhcp6"},
				},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf")); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	networkFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	assertFileContains(t, networkFile, "DHCP=yes")
	assertFileNotContains(t, networkFile, "DHCP=ipv4")
	assertFileNotContains(t, networkFile, "DHCP=ipv6")
}

// ── V2 per-interface routes ────────────────────────────────────────────────────

func TestGenerateSystemdNetworkConfig_V2Routes(t *testing.T) {
	dir := t.TempDir()

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName:   "eth0",
				Addresses: []string{"192.0.2.10/24"},
				Routes: []types.NetworkConfigV2Route{
					{To: "10.0.0.0/8", Via: "192.0.2.1"},
					{To: "default", Via: "192.0.2.1"},
					{To: "", Via: "198.51.100.1"},
				},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf")); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	netFile := filepath.Join(dir, "10-cloud-init-eth0.network")
	// Specific destination route
	assertFileContains(t, netFile, "Destination=10.0.0.0/8")
	assertFileContains(t, netFile, "Gateway=192.0.2.1")
	// "default" and "" should not emit a Destination= line
	assertFileNotContains(t, netFile, "Destination=default")
	assertFileNotContains(t, netFile, "Destination=\n")
	// Second default route gateway must appear
	assertFileContains(t, netFile, "Gateway=198.51.100.1")
}

func TestGenerateSystemdNetworkConfig_V2RoutesInvalidDest(t *testing.T) {
	dir := t.TempDir()

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName: "eth0",
				DHCP4:   true,
				Routes:  []types.NetworkConfigV2Route{{To: "not-a-cidr", Via: "192.0.2.1"}},
			},
		},
	}

	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid route destination, got nil")
	}
	if !strings.Contains(err.Error(), "invalid destination") {
		t.Errorf("error %q should mention invalid destination", err.Error())
	}
}

func TestGenerateSystemdNetworkConfig_V2RoutesInvalidGateway(t *testing.T) {
	dir := t.TempDir()

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
				SetName: "eth0",
				DHCP4:   true,
				Routes:  []types.NetworkConfigV2Route{{To: "", Via: "not-an-ip"}},
			},
		},
	}

	err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf"))
	if err == nil {
		t.Fatal("expected error for invalid route gateway, got nil")
	}
	if !strings.Contains(err.Error(), "invalid gateway") {
		t.Errorf("error %q should mention invalid gateway", err.Error())
	}
}

// ── V2 bridges ────────────────────────────────────────────────────────────────

func TestGenerateSystemdNetworkConfig_V2Bridge(t *testing.T) {
	dir := t.TempDir()
	resolvPath := filepath.Join(dir, "resolv.conf")

	stpOn := true
	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {
				Match: struct {
					MACAddress string `yaml:"macaddress" json:"macaddress"`
				}{MACAddress: "aa:bb:cc:dd:ee:ff"},
			},
		},
		Bridges: map[string]types.NetworkConfigV2Bridge{
			"br0": {
				Interfaces: []string{"eth0"},
				Parameters: types.NetworkConfigV2BridgeParameters{
					STP:          &stpOn,
					ForwardDelay: 4,
				},
				NetworkConfigV2Ethernet: types.NetworkConfigV2Ethernet{
					Addresses: []string{"192.0.2.10/24"},
					Gateway4:  "192.0.2.1",
				},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, resolvPath); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	// Bridge .netdev
	netdevFile := filepath.Join(dir, "10-cloud-init-br0.netdev")
	assertFileContains(t, netdevFile, "Kind=bridge")
	assertFileContains(t, netdevFile, "STP=yes")
	assertFileContains(t, netdevFile, "ForwardDelaySec=4")

	// Bridge .network
	networkFile := filepath.Join(dir, "10-cloud-init-br0.network")
	assertFileContains(t, networkFile, "Address=192.0.2.10/24")
	assertFileContains(t, networkFile, "Gateway=192.0.2.1")

	// Bridge member .network
	memberFile := filepath.Join(dir, "10-cloud-init-eth0-bridge.network")
	assertFileContains(t, memberFile, "Name=eth0")
	assertFileContains(t, memberFile, "Bridge=br0")

	// eth0 must not get its own standalone .network file (it is a bridge member)
	if _, err := os.Stat(filepath.Join(dir, "10-cloud-init-eth0.network")); !os.IsNotExist(err) {
		t.Error("bridge member eth0 must not get a standalone .network file")
	}
}

func TestGenerateSystemdNetworkConfig_V2BridgeDHCP(t *testing.T) {
	dir := t.TempDir()

	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {Match: struct {
				MACAddress string `yaml:"macaddress" json:"macaddress"`
			}{MACAddress: "aa:bb:cc:dd:ee:ff"}},
		},
		Bridges: map[string]types.NetworkConfigV2Bridge{
			"br0": {
				Interfaces: []string{"eth0"},
				NetworkConfigV2Ethernet: types.NetworkConfigV2Ethernet{
					DHCP4: true,
				},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf")); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	assertFileContains(t, filepath.Join(dir, "10-cloud-init-br0.network"), "DHCP=ipv4")
	// Bridge .netdev must not have a [Bridge] section when no params are set.
	netdevContent, err := os.ReadFile(filepath.Join(dir, "10-cloud-init-br0.netdev"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(netdevContent), "[Bridge]") {
		t.Error("[Bridge] section should not be emitted when no bridge parameters are set")
	}
}

func TestGenerateSystemdNetworkConfig_V2BridgeSTPFalse(t *testing.T) {
	dir := t.TempDir()

	stpOff := false
	config := types.NetworkConfig{
		Version: 2,
		Ethernets: map[string]types.NetworkConfigV2Ethernet{
			"eth0": {Match: struct {
				MACAddress string `yaml:"macaddress" json:"macaddress"`
			}{MACAddress: "aa:bb:cc:dd:ee:ff"}},
		},
		Bridges: map[string]types.NetworkConfigV2Bridge{
			"br0": {
				Interfaces:              []string{"eth0"},
				Parameters:              types.NetworkConfigV2BridgeParameters{STP: &stpOff},
				NetworkConfigV2Ethernet: types.NetworkConfigV2Ethernet{DHCP4: true},
			},
		},
	}

	if err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf")); err != nil {
		t.Fatalf("generateSystemdNetworkConfigTo() error = %v", err)
	}

	assertFileContains(t, filepath.Join(dir, "10-cloud-init-br0.netdev"), "STP=no")
}

func TestNetworkFileDNSAndStatic6(t *testing.T) {
	var config types.NetworkConfig
	config.Version = 1
	input := []byte(`version: 1
config:
  - type: physical
    name: eth0
    mac_address: "02:00:00:00:00:01"
    subnets:
      - type: dhcp4
      - type: static6
        address: "2001:db8::10/64"
        gateway: "2001:db8::1"
  - type: nameserver
    address: ["192.0.2.53"]
    search: ["example.com"]
`)
	if err := types.UnmarshalNetworkConfig(input, &config, true); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := generateSystemdNetworkConfigTo(config, dir, filepath.Join(dir, "resolv.conf")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "10-cloud-init-eth0.network"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"DHCP=ipv4\n", "Address=2001:db8::10/64\n", "Gateway=2001:db8::1\n",
		"DNS=192.0.2.53\n", "Domains=example.com\n",
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}
