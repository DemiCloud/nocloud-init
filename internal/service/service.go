package service

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"text/template"
)

const ServiceName = "nocloud-init"
const ServiceDescription = "A Cloud-init client for NoCloud"

const systemdServiceDir = "/etc/systemd/system"
const systemdNetworkDir = "/etc/systemd/network"

const systemdServiceTemplate = `[Unit]
Description={{.ServiceDescription}}
Documentation=https://github.com/demicloud/nocloud-init
DefaultDependencies=no

# /etc must be writable, and udev must have been asked to probe block devices
# so that the CIDATA label can appear (see ExecStartPre).
After=local-fs.target systemd-udev-trigger.service

# Write .network/.link files before networkd reads its config.
# network-pre.target is passive: it only takes part in the boot if a unit that
# orders itself before it also wants it.
Wants=network-pre.target
Before=network-pre.target systemd-networkd.service

# Do not survive into shutdown (DefaultDependencies=no drops this)
Conflicts=shutdown.target
Before=shutdown.target

ConditionPathExists=!/etc/cloud/cloud-init.disabled

[Service]
Type=oneshot
# Wait for device probing to finish; a late CIDATA drive is otherwise missed.
ExecStartPre=-udevadm settle --timeout=30
ExecStart={{.ExecPath}}
RemainAfterExit=yes
StandardOutput=journal+console

# Filesystem hardening — /etc is whitelisted for writes
PrivateTmp=yes
ProtectSystem=strict
ReadWritePaths=/etc
ProtectHome=yes

# Privilege hardening
NoNewPrivileges=yes
RestrictSUIDSGID=yes
LockPersonality=yes
RestrictNamespaces=yes
RestrictRealtime=yes

# Kernel hardening
ProtectClock=yes
ProtectControlGroups=yes
ProtectKernelLogs=yes
ProtectKernelModules=yes
ProtectKernelTunables=yes

# Capability hardening — explicit allowlist restricted to what this service needs:
#   CAP_SYS_ADMIN     mount(2), umount(2), sethostname(2)
#   CAP_NET_ADMIN     rename network interfaces (set-name)
#   CAP_CHOWN         set ownership of files written to /etc
#   CAP_DAC_OVERRIDE  write to files not owned by running user
#   CAP_FOWNER        bypass owner checks (chmod, utimes) on /etc files
#   CAP_SETGID        chpasswd subprocess may adjust group identity
#   CAP_SETUID        chpasswd subprocess may adjust user identity
#   CAP_SETPCAP       capability manipulation in child processes
CapabilityBoundingSet=CAP_SYS_ADMIN CAP_NET_ADMIN CAP_CHOWN CAP_DAC_OVERRIDE CAP_FOWNER CAP_SETGID CAP_SETUID CAP_SETPCAP

# Hostname — intentionally changed via sethostname(2); must not be restricted.
ProtectHostname=no

# Devices — block device access required for CIDATA ISO mount; cannot restrict.
PrivateDevices=no

# Network — no traffic. Interfaces are renamed with an ioctl on an AF_UNIX
# socket, which needs the host network namespace (no PrivateNetwork=).
RestrictAddressFamilies=AF_UNIX
IPAddressDeny=any

# Memory — static CGO_ENABLED=0 Go binary; writable-executable mappings not needed.
MemoryDenyWriteExecute=yes

# System call allowlist — restrict to calls actually made by this service.
# @system-service covers read/write/open/close/stat/mmap/fork/exec and related.
# sethostname, mount, and umount2 are used directly but outside @system-service.
SystemCallFilter=@system-service sethostname mount umount2
SystemCallErrorNumber=EPERM
SystemCallArchitectures=native

# File creation mask — new files must not be world-readable by default.
UMask=0027

[Install]
WantedBy=multi-user.target
`

var requiredPrograms = []string{
	"chpasswd",
	"ssh-keygen",
}

var requiredDirectories = []string{
	systemdNetworkDir,
	systemdServiceDir,
}

func InstallService() error {
	execPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to get executable path: %v", err)
	}

	tmpl, err := template.New("systemdService").Parse(systemdServiceTemplate)
	if err != nil {
		return fmt.Errorf("failed to parse systemd service template: %v", err)
	}

	data := struct {
		ExecPath           string
		ServiceDescription string
	}{
		ExecPath:           execPath,
		ServiceDescription: ServiceDescription,
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return fmt.Errorf("failed to execute systemd service template: %v", err)
	}

	servicePath := fmt.Sprintf("%s/%s.service", systemdServiceDir, ServiceName)
	if err := os.WriteFile(servicePath, buf.Bytes(), 0644); err != nil {
		return fmt.Errorf("failed to write service file: %v", err)
	}

	fmt.Printf("Installed service file: %s\n", servicePath)

	cmd := exec.Command("systemctl", "reenable", ServiceName+".service")
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Printf("Warning: could not enable service automatically.\n")
		fmt.Printf("Enable it manually with: systemctl enable %s.service\n", ServiceName)
		if len(out) > 0 {
			fmt.Printf("systemctl output: %s\n", out)
		}
		return nil
	}

	fmt.Printf("Enabled %s.service\n", ServiceName)
	return nil
}

func CheckPrograms() error {
	for _, program := range requiredPrograms {
		path, err := exec.LookPath(program)
		if err != nil {
			return fmt.Errorf("required program %s is not installed", program)
		}
		fmt.Printf("  %-12s %s\n", program, path)
	}
	return nil
}

func CheckDirectories() error {
	for _, dir := range requiredDirectories {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			return fmt.Errorf("required directory %s does not exist", dir)
		}
		fmt.Printf("  %s\n", dir)
	}
	return nil
}
