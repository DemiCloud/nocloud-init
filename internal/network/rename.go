package network

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/demicloud/nocloud-init/internal/types"
)

const sysClassNet = "/sys/class/net"

// RenameInterfaces gives each physical NIC, matched by MAC address, the name in
// config. udev applies .link files only when it adds a device, which has already
// happened by the time they are written. Interfaces that are up are left alone.
func RenameInterfaces(config types.NetworkConfig) error {
	want, err := desiredNames(config)
	if err != nil {
		return err
	}
	return renameInterfaces(want, sysClassNet, setLinkName)
}

// desiredNames maps a canonical MAC address to the wanted interface name.
func desiredNames(config types.NetworkConfig) (map[string]string, error) {
	want := map[string]string{}
	taken := map[string]bool{}
	add := func(mac, name string) error {
		if mac == "" {
			return nil
		}
		hw, err := net.ParseMAC(mac)
		if err != nil {
			return fmt.Errorf("invalid MAC address %q for interface %s", mac, name)
		}
		if !isValidInterfaceName(name) || len(name) >= unix.IFNAMSIZ {
			return fmt.Errorf("invalid interface name %q", name)
		}
		if _, dup := want[hw.String()]; dup || taken[name] {
			return fmt.Errorf("interface %s: MAC address or name used twice", name)
		}
		want[hw.String()] = name
		taken[name] = true
		return nil
	}

	switch config.Version {
	case 1:
		for _, e := range config.Config {
			if e.Type == "physical" {
				if err := add(e.MacAddress, e.Name); err != nil {
					return nil, err
				}
			}
		}
	case 2:
		for key, eth := range config.Ethernets {
			name := eth.SetName
			if name == "" {
				name = key
			}
			if err := add(eth.Match.MACAddress, name); err != nil {
				return nil, err
			}
		}
	}
	return want, nil
}

func renameInterfaces(want map[string]string, sysDir string, rename func(from, to string) error) error {
	entries, err := os.ReadDir(sysDir)
	if err != nil {
		return fmt.Errorf("failed to list interfaces: %w", err)
	}
	exists := map[string]bool{}
	physical := map[string][]string{} // MAC -> interface names
	up := map[string]bool{}
	for _, e := range entries {
		name := e.Name()
		exists[name] = true
		dir := filepath.Join(sysDir, name)
		// Only hardware (including virtio) has a device link. VLANs, bonds and
		// bridges often share a MAC with it and must not be renamed.
		if _, err := os.Stat(filepath.Join(dir, "device")); err != nil {
			continue
		}
		addr, err := os.ReadFile(filepath.Join(dir, "address"))
		if err != nil {
			continue
		}
		hw, err := net.ParseMAC(strings.TrimSpace(string(addr)))
		if err != nil {
			continue
		}
		physical[hw.String()] = append(physical[hw.String()], name)
		if b, err := os.ReadFile(filepath.Join(dir, "flags")); err == nil {
			flags, _ := strconv.ParseUint(strings.TrimSpace(string(b)), 0, 32)
			up[name] = flags&unix.IFF_UP != 0
		}
	}

	moves := map[string]string{} // current name -> wanted name
	for mac, name := range want {
		devs := physical[mac]
		switch {
		case len(devs) != 1:
			slog.Warn("cannot rename: need exactly one device with this MAC", "mac", mac, "name", name, "found", devs)
		case devs[0] == name:
		case up[devs[0]]:
			slog.Warn("not renaming an interface that is up", "interface", devs[0], "name", name)
		default:
			moves[devs[0]] = name
		}
	}
	// Drop moves onto a name whose holder stays put, which can block others.
	for changed := true; changed; {
		changed = false
		for from, to := range moves {
			if _, moving := moves[to]; exists[to] && !moving {
				slog.Warn("cannot rename: name is in use", "interface", from, "name", to)
				delete(moves, from)
				changed = true
			}
		}
	}

	froms := make([]string, 0, len(moves))
	for from := range moves {
		froms = append(froms, from)
	}
	sort.Strings(froms)

	// Go through temporary names so that two NICs can swap names.
	var errs []error
	temps := map[string]string{} // current name -> temporary name
	for i, from := range froms {
		tmp := "ncrename" + strconv.Itoa(i)
		if err := rename(from, tmp); err != nil {
			errs = append(errs, fmt.Errorf("rename %s: %w", from, err))
			continue
		}
		temps[from] = tmp
	}
	for _, from := range froms {
		tmp, ok := temps[from]
		if !ok {
			continue
		}
		to := moves[from]
		if err := rename(tmp, to); err != nil {
			errs = append(errs, fmt.Errorf("rename %s to %s: %w", from, to, err))
			if err := rename(tmp, from); err != nil {
				errs = append(errs, fmt.Errorf("restore %s: %w", from, err))
			}
			continue
		}
		slog.Info("renamed interface", "from", from, "to", to)
	}
	return errors.Join(errs...)
}

// setLinkName renames an interface with the SIOCSIFNAME ioctl.
func setLinkName(from, to string) error {
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("socket: %w", err)
	}
	defer unix.Close(fd) //nolint:errcheck

	// struct ifreq, with ifr_newname as the union member.
	var req struct {
		name    [unix.IFNAMSIZ]byte
		newName [unix.IFNAMSIZ]byte
		_       [8]byte
	}
	copy(req.name[:unix.IFNAMSIZ-1], from)
	copy(req.newName[:unix.IFNAMSIZ-1], to)
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.SIOCSIFNAME, uintptr(unsafe.Pointer(&req))); errno != 0 {
		return errno
	}
	return nil
}
