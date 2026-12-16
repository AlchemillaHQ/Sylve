// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package system

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/alchemillahq/sylve/pkg/pkg"
	qemuimg "github.com/alchemillahq/sylve/pkg/qemu-img"
	"github.com/alchemillahq/sylve/pkg/utils"
	sysctl "github.com/alchemillahq/sylve/pkg/utils/sysctl"
)

func (s *Service) IsSupportedArch() bool {
	supportedArchs := []string{"amd64", "arm64"}
	arch := runtime.GOARCH

	for _, a := range supportedArchs {
		if arch == a {
			return true
		}
	}

	return false
}

func (s *Service) CheckVirtualization() error {
	requiredPackages := []string{
		"libvirt",
		"bhyve-firmware",
		"u-boot-bhyve-arm64",
		"swtpm",
	}

	for _, p := range requiredPackages {
		var packageToCheck string
		switch p {
		case "u-boot-bhyve-arm64", "bhyve-firmware":
			if runtime.GOARCH == "arm64" {
				packageToCheck = "u-boot-bhyve-arm64"
			} else {
				packageToCheck = "bhyve-firmware"
			}
		default:
			packageToCheck = p
		}

		if !pkg.IsPackageInstalled(packageToCheck) {
			return fmt.Errorf("virt_required_package_%s_not_installed", packageToCheck)
		}
	}

	if err := qemuimg.CheckTools(); err != nil {
		return fmt.Errorf("virt_required_command_qemu-img_unavailable: %w", err)
	}

	if _, err := utils.RunCommand("/sbin/kldstat", "-m", "vmm"); err == nil {
		return nil
	}

	out, err := utils.RunCommand("/sbin/kldload", "-nv", "vmm")
	if err != nil {
		return fmt.Errorf("virt_failed_to_load_vmm: %w", err)
	}

	if len(out) > 0 {
		if !strings.Contains(out, "Loaded vmm") {
			return fmt.Errorf("virt_unexpected_vmm_load_output: %s", out)
		}
	}

	return nil
}

func (s *Service) CheckJails() error {
	val, err := sysctl.GetInt64("kern.racct.enable")
	if err != nil {
		return fmt.Errorf("jails_failed_to_check_racct: %w", err)
	}

	if val != 1 {
		return fmt.Errorf("jails_racct_not_enabled")
	}

	val, err = sysctl.GetInt64("security.jail.enforce_statfs")
	if err != nil {
		return fmt.Errorf("jails_failed_to_check_enforce_statfs: %w", err)
	}

	if val != 1 {
		return fmt.Errorf("jails_enforce_statfs_not_enabled")
	}

	return nil
}

func (s *Service) CheckDHCPServer() error {
	if !pkg.IsPackageInstalled("dnsmasq") {
		return fmt.Errorf("dhcp_server_required_package_dnsmasq_not_installed")
	}

	return nil
}

func (s *Service) CheckContainers() error {
	if !pkg.IsPackageInstalled("podman") {
		return fmt.Errorf("containers_required_package_podman_not_installed")
	}
	if !pkg.IsPackageInstalled("netavark") && !pkg.IsPackageInstalled("cni-dnsname") {
		return fmt.Errorf("containers_required_package_cni-dnsname_not_installed")
	}

	return nil
}

func (s *Service) CheckSambaServer() error {
	output, err := utils.RunCommand("/usr/sbin/pkg", "info")
	if err != nil {
		return fmt.Errorf("failed to run pkg info: %w", err)
	}

	lines := strings.Split(output, "\n")
	sambaInstalled := false

	for _, line := range lines {
		if strings.HasPrefix(line, "samba4") {
			sambaInstalled = true
			break
		}
	}

	if !sambaInstalled {
		return fmt.Errorf("samba4XX_erquired_package_not_installed")
	}

	return nil
}

func (s *Service) CheckWireGuard() error {
	if _, err := utils.RunCommand("/sbin/kldstat", "-m", "if_wg"); err == nil {
		return nil
	}

	if _, err := utils.RunCommand("/sbin/kldload", "-n", "if_wg"); err != nil {
		return fmt.Errorf("wireguard_failed_to_load_if_wg: %w", err)
	}

	return nil
}
