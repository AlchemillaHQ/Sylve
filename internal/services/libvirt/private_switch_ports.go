// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package libvirt

import (
	"fmt"

	libvirtServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/libvirt"
)

const isolatedBridgePortLibvirtVersion uint64 = 12_009_000

func (s *Service) libvirtVersion() (uint64, error) {
	if s.libvirtVersionFn != nil {
		return s.libvirtVersionFn()
	}
	conn, err := s.ensureConnection()
	if err != nil {
		return 0, err
	}
	version, err := conn.ConnectGetLibVersion()
	if err != nil {
		return 0, fmt.Errorf("failed_to_retrieve_libvirt_version: %w", err)
	}
	return version, nil
}

func (s *Service) libvirtSupportsIsolatedBridgePorts() (bool, uint64, error) {
	version, err := s.libvirtVersion()
	if err != nil {
		return false, 0, fmt.Errorf("failed_to_check_libvirt_port_isolation_support: %w", err)
	}
	return version >= isolatedBridgePortLibvirtVersion, version, nil
}

func (s *Service) isolatedBridgePort() (*libvirtServiceInterfaces.InterfacePort, error) {
	supported, _, err := s.libvirtSupportsIsolatedBridgePorts()
	if err != nil || !supported {
		return nil, err
	}
	return &libvirtServiceInterfaces.InterfacePort{Isolated: "yes"}, nil
}

func (s *Service) requireIsolatedBridgePorts() error {
	supported, version, err := s.libvirtSupportsIsolatedBridgePorts()
	if err != nil {
		return err
	}
	if !supported {
		return fmt.Errorf(
			"private_switch_requires_libvirt: requires >= %s, found %s",
			formatLibvirtVersion(isolatedBridgePortLibvirtVersion),
			formatLibvirtVersion(version),
		)
	}
	return nil
}
