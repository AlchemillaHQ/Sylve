// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"time"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	"github.com/alchemillahq/sylve/internal/logger"
	"gorm.io/gorm"
)

const dhcpLeasePollInterval = 2 * time.Second

func dhcpHostLabel(name, domain string) string {
	if domain == "" {
		return ""
	}
	name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
	host, found := strings.CutSuffix(name, "."+domain)
	if !found || host == "" || strings.Contains(host, ".") {
		return ""
	}
	return host
}

func (s *Service) dhcpDomain() (string, error) {
	if !s.DB.Migrator().HasTable(&networkModels.DHCPConfig{}) {
		return "", nil
	}
	var config networkModels.DHCPConfig
	if err := s.DB.Select("domain").First(&config).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", fmt.Errorf("load_dhcp_domain: %w", err)
	}
	return strings.ToLower(config.Domain), nil
}

func (s *Service) dhcpNameAddresses(name string) ([]string, error) {
	domain, err := s.dhcpDomain()
	if err != nil {
		return nil, err
	}
	host := dhcpHostLabel(name, domain)
	if host == "" {
		return nil, nil
	}
	enabled, err := s.dhcpServiceEnabled(s.DB)
	if err != nil || !enabled {
		return nil, err
	}

	var reservations []networkModels.DHCPStaticLease
	if err := s.DB.Preload("IPObject.Entries").
		Where("lower(hostname) = ?", host).
		Find(&reservations).Error; err != nil {
		return nil, fmt.Errorf("load_dhcp_name_reservations: %w", err)
	}
	reserved := map[bool][]string{}
	for i := range reservations {
		if ip := staticLeaseIPValue(&reservations[i]); ip != "" {
			is4 := netip.MustParseAddr(ip).Is4()
			reserved[is4] = append(reserved[is4], ip)
		}
	}

	s.dhcpRuntimeMutex.Lock()
	leases, err := s.getFileLeases()
	s.dhcpRuntimeMutex.Unlock()
	if err != nil {
		return nil, fmt.Errorf("load_dhcp_name_leases: %w", err)
	}
	now := uint64(time.Now().Unix())
	leased := map[bool][]string{}
	for _, lease := range leases {
		if !strings.EqualFold(lease.Hostname, host) || (lease.Expiry != 0 && lease.Expiry <= now) {
			continue
		}
		is4 := netip.MustParseAddr(lease.IP).Is4()
		leased[is4] = append(leased[is4], lease.IP)
	}

	addresses := []string{}
	for _, is4 := range []bool{true, false} {
		if len(reserved[is4]) > 0 {
			addresses = append(addresses, reserved[is4]...)
		} else {
			addresses = append(addresses, leased[is4]...)
		}
	}
	return uniqueStrings(addresses), nil
}

func (s *Service) notifyDHCPNamesChanged() {
	select {
	case s.dhcpNamesChanged <- struct{}{}:
	default:
	}
}

func (s *Service) refreshDHCPNameObjects(domains ...string) (bool, error) {
	var objects []networkModels.Object
	if err := s.DB.
		Preload("Entries").
		Where("type = ? AND auto_update = ?", "FQDN", true).
		Find(&objects).Error; err != nil {
		return false, err
	}
	matched := objects[:0]
	for _, object := range objects {
		if objectHasDHCPName(object, domains) {
			matched = append(matched, object)
		}
	}
	return s.refreshObjects(matched)
}

func objectHasDHCPName(object networkModels.Object, domains []string) bool {
	for _, entry := range object.Entries {
		for _, domain := range domains {
			if dhcpHostLabel(entry.Value, domain) != "" {
				return true
			}
		}
	}
	return false
}

type dhcpLeaseFileWatch struct {
	info os.FileInfo
}

func (w *dhcpLeaseFileWatch) changed(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		info = nil
	}
	previous := w.info
	w.info = info
	if info == nil || previous == nil {
		return (info == nil) != (previous == nil)
	}
	return !os.SameFile(info, previous) || info.Size() != previous.Size() || !info.ModTime().Equal(previous.ModTime())
}

func (s *Service) watchDHCPNames(ctx context.Context) {
	ticker := time.NewTicker(dhcpLeasePollInterval)
	defer ticker.Stop()

	var leaseFile dhcpLeaseFileWatch
	leaseFile.changed(s.dhcpLeasePath())
	previousDomain := ""
	for {
		domain, err := s.dhcpDomain()
		if err != nil {
			logger.L.Error().Err(err).Msg("dhcp_name_refresh_failed")
		} else {
			if _, err := s.refreshDHCPNameObjects(domain, previousDomain); err != nil {
				logger.L.Error().Err(err).Msg("dhcp_name_refresh_failed")
			}
			previousDomain = domain
		}

		for waiting := true; waiting; {
			select {
			case <-ctx.Done():
				return
			case <-s.dhcpNamesChanged:
				waiting = false
			case <-ticker.C:
				waiting = !leaseFile.changed(s.dhcpLeasePath())
			}
		}
	}
}
