// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"slices"

	"sort"
	"strconv"
	"strings"

	"github.com/alchemillahq/sylve/internal/db/models"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/pkg/utils"
	"golang.zx2c4.com/wireguard/wgctrl"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"gorm.io/gorm"
)

const (
	wireGuardServerInterfaceName  = "wgs0"
	wireGuardClientInterfacePrefx = "wgc"
)

var (
	wireGuardRunCommand          = utils.RunCommand
	wireGuardLookupIP            = net.LookupIP
	wireGuardResolveUDP          = net.ResolveUDPAddr
	wireGuardNewWGClient         = wgctrl.New
	wireGuardResolveWGBinaryPath = resolveWireGuardBinaryPath
	wireGuardListInterfaces      = net.Interfaces
	wireGuardStat                = os.Stat
	wireGuardLookPath            = exec.LookPath
	wireGuardCurrentTime         = wireGuardNow
	wireGuardReadDevice          = func(s *Service, iface string) (*wgtypes.Device, error) {
		return s.readWireGuardDeviceWithClient(iface)
	}
	wireGuardInterfaceAddrs = func(name string) ([]net.Addr, error) {
		iface, err := net.InterfaceByName(name)
		if err != nil {
			return nil, err
		}
		return iface.Addrs()
	}
	wireGuardRouteTable = kernelRouteTable
)

type wireGuardRouteConflictError struct {
	cidr  string
	iface string
}

func (e *wireGuardRouteConflictError) Error() string {
	return fmt.Sprintf("wireguard_route_conflict: %s is routed through %s", e.cidr, e.iface)
}

func wireGuardClientInterfaceName(id uint) string {
	return fmt.Sprintf("%s%d", wireGuardClientInterfacePrefx, id)
}

func (s *Service) wireGuardServiceState() (bool, error) {
	var basic models.BasicSettings
	if err := s.DB.First(&basic).Error; err != nil {
		return false, err
	}

	for _, service := range basic.Services {
		if service == models.WireGuard {
			return true, nil
		}
	}

	return false, nil
}

func (s *Service) isWireGuardServiceEnabled() bool {
	enabled, err := s.wireGuardServiceState()
	return err == nil && enabled
}

func (s *Service) isWireGuardServerInitialized() (bool, error) {
	var count int64

	err := s.DB.
		Model(&networkModels.WireGuardServer{}).
		Where("private_key <> ''").
		Count(&count).Error
	if err != nil {
		return false, err
	}

	return count > 0, nil
}

func (s *Service) requireWireGuardServiceEnabled() error {
	enabled, err := s.wireGuardServiceState()
	if err != nil {
		return err
	}
	if !enabled {
		return ErrWireGuardServiceDisabled
	}

	return nil
}

func loadWireGuardKernelModule() error {
	if _, err := wireGuardRunCommand("/sbin/kldstat", "-m", "if_wg"); err == nil {
		return nil
	}

	if _, err := wireGuardRunCommand("/sbin/kldload", "-n", "if_wg"); err != nil {
		return fmt.Errorf("failed_to_load_if_wg_kernel_module: %w", err)
	}

	return nil
}

func wireGuardGeneratePrivateKey() (string, error) {
	privateKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		return "", fmt.Errorf("failed_to_generate_wireguard_private_key: %w", err)
	}

	return privateKey.String(), nil
}

func wireGuardPublicKeyFromPrivate(privateKey string) (string, error) {
	parsed, err := wgtypes.ParseKey(strings.TrimSpace(privateKey))
	if err != nil {
		return "", fmt.Errorf("invalid_wireguard_private_key: %w", err)
	}

	return parsed.PublicKey().String(), nil
}

func validateWireGuardPSK(psk string) error {
	trimmed := strings.TrimSpace(psk)
	if trimmed == "" {
		return nil
	}

	if _, err := wgtypes.ParseKey(trimmed); err != nil {
		return fmt.Errorf("invalid_wireguard_psk: %w", err)
	}

	return nil
}

func parseWireGuardCIDRs(cidrs []string) error {
	for _, cidr := range cidrs {
		if strings.TrimSpace(cidr) == "" {
			return fmt.Errorf("invalid_wireguard_cidr")
		}

		if _, _, err := net.ParseCIDR(cidr); err != nil {
			return fmt.Errorf("invalid_wireguard_cidr: %s", cidr)
		}
	}

	return nil
}

func parseAllowedIPs(cidrs []string) ([]net.IPNet, error) {
	if err := parseWireGuardCIDRs(cidrs); err != nil {
		return nil, err
	}

	allowed := make([]net.IPNet, 0, len(cidrs))
	for _, cidr := range cidrs {
		_, network, err := net.ParseCIDR(strings.TrimSpace(cidr))
		if err != nil {
			return nil, fmt.Errorf("invalid_wireguard_cidr: %s", cidr)
		}
		allowed = append(allowed, *network)
	}

	return allowed, nil
}

func firstUsableIPFromCIDR(cidr string) (string, int, error) {
	ip, network, err := net.ParseCIDR(strings.TrimSpace(cidr))
	if err != nil {
		return "", 0, fmt.Errorf("invalid_wireguard_cidr: %s", cidr)
	}

	ones, bits := network.Mask.Size()
	hostIP := ip

	if ip.Equal(network.IP) && ones < bits {
		hostIP = incrementIP(network.IP)
	}

	if hostIP == nil {
		return "", 0, fmt.Errorf("failed_to_resolve_wireguard_host_ip")
	}

	return fmt.Sprintf("%s/%d", hostIP.String(), ones), bits, nil
}

func incrementIP(ip net.IP) net.IP {
	if ip4 := ip.To4(); ip4 != nil {
		out := append(net.IP(nil), ip4...)
		for i := len(out) - 1; i >= 0; i-- {
			out[i]++
			if out[i] != 0 {
				break
			}
		}
		return out
	}

	ip16 := ip.To16()
	if ip16 == nil {
		return nil
	}

	out := append(net.IP(nil), ip16...)
	for i := len(out) - 1; i >= 0; i-- {
		out[i]++
		if out[i] != 0 {
			break
		}
	}
	return out
}

func wireGuardInterfaceExists(name string) bool {
	exists, err := wireGuardInterfaceExistsNativeOrShell(name)
	if err != nil {
		logger.L.Debug().Err(err).Str("interface", name).Msg("failed to check wireguard interface state")
		return false
	}

	return exists
}

func ensureWireGuardInterface(name string) error {
	exists, err := wireGuardInterfaceExistsNativeOrShell(name)
	if err != nil {
		return err
	}

	if exists {
		return nil
	}

	created, err := wireGuardCreateInterfaceNativeOrShell("wg")
	if err != nil {
		return err
	}

	if created != name {
		if err := wireGuardRenameInterfaceNativeOrShell(created, name); err != nil {
			return errors.Join(err, destroyWireGuardInterface(created))
		}
	}

	return nil
}

func removeStaleWireGuardAddresses(name string, cidrs []string) error {
	keep := make(map[string]struct{}, len(cidrs))
	for _, cidr := range cidrs {
		hostCIDR, _, err := firstUsableIPFromCIDR(cidr)
		if err != nil {
			return err
		}
		ip, _, _ := net.ParseCIDR(hostCIDR)
		keep[ip.String()] = struct{}{}
	}

	addrs, err := wireGuardInterfaceAddrs(name)
	if err != nil {
		return err
	}
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet.IP.IsLinkLocalUnicast() {
			continue
		}
		if _, wanted := keep[ipNet.IP.String()]; wanted {
			continue
		}
		family := "inet6"
		if ipNet.IP.To4() != nil {
			family = "inet"
		}
		if _, err := wireGuardRunCommand("/sbin/ifconfig", name, family, ipNet.IP.String(), "-alias"); err != nil {
			return fmt.Errorf("failed_to_remove_wireguard_address iface=%s addr=%s: %w", name, ipNet.IP, err)
		}
	}
	return nil
}

func destroyWireGuardInterface(name string) error {
	exists, err := wireGuardInterfaceExistsNativeOrShell(name)
	if err != nil {
		return err
	}

	if !exists {
		return nil
	}

	if err := wireGuardDestroyInterfaceNativeOrShell(name); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "does not exist") {
			return nil
		}
		return err
	}

	return nil
}

func configureWireGuardInterface(name string, addresses []string, mtu uint, metric uint, fib uint) error {
	// Apply FIB before assigning addresses so connected/interface routes are
	// created in the intended routing table for policy-routed clients.
	if fib > 0 {
		if err := wireGuardSetFIBNativeOrShell(name, fib); err != nil {
			return fmt.Errorf("failed_to_set_wireguard_fib: %w", err)
		}
	}

	for _, cidr := range addresses {
		hostCIDR, bits, err := firstUsableIPFromCIDR(cidr)
		if err != nil {
			return err
		}

		if bits == 32 {
			if err := wireGuardAddAddressNativeOrShell(name, hostCIDR, false); err != nil {
				return fmt.Errorf("failed_to_set_wireguard_ipv4_address iface=%s addr=%s: %w", name, hostCIDR, err)
			}
		} else {
			if err := wireGuardAddAddressNativeOrShell(name, hostCIDR, true); err != nil {
				return fmt.Errorf("failed_to_set_wireguard_ipv6_address iface=%s addr=%s: %w", name, hostCIDR, err)
			}
		}
	}

	if mtu > 0 {
		if err := wireGuardSetMTUNativeOrShell(name, mtu); err != nil {
			return fmt.Errorf("failed_to_set_wireguard_mtu: %w", err)
		}
	}

	if err := wireGuardSetMetricNativeOrShell(name, metric); err != nil {
		return fmt.Errorf("failed_to_set_wireguard_metric: %w", err)
	}

	if err := wireGuardSetUpNativeOrShell(name); err != nil {
		return fmt.Errorf("failed_to_set_wireguard_interface_up: %w", err)
	}

	return nil
}

func configureWireGuardDevice(interfaceName string, privateKey string, listenPort uint, peers []wgtypes.PeerConfig) error {
	parsedPrivateKey, err := wgtypes.ParseKey(strings.TrimSpace(privateKey))
	if err != nil {
		return fmt.Errorf("invalid_wireguard_private_key: %w", err)
	}

	if err := configureWireGuardDeviceWithSyncconf(interfaceName, parsedPrivateKey, listenPort, peers); err != nil {
		return fmt.Errorf("failed_to_configure_wireguard_device_%s: wg_syncconf_error=%v", interfaceName, err)
	}
	return nil
}

func resolveWireGuardBinaryPath() (string, error) {
	candidates := []string{
		"/usr/bin/wg",
		"/usr/sbin/wg",
		"/usr/local/bin/wg",
	}

	for _, candidate := range candidates {
		info, err := wireGuardStat(candidate)
		if err != nil || info == nil {
			continue
		}
		if info.Mode().Perm()&0o111 != 0 {
			return candidate, nil
		}
	}

	path, err := wireGuardLookPath("wg")
	if err == nil && strings.TrimSpace(path) != "" {
		return path, nil
	}

	return "", fmt.Errorf("wireguard_wg_binary_not_found")
}

func buildWireGuardSetconfConfig(privateKey wgtypes.Key, listenPort uint, peers []wgtypes.PeerConfig) string {
	var cfg strings.Builder

	cfg.WriteString("[Interface]\n")
	cfg.WriteString(fmt.Sprintf("PrivateKey = %s\n", privateKey.String()))
	if listenPort > 0 {
		cfg.WriteString(fmt.Sprintf("ListenPort = %d\n", listenPort))
	}

	for _, peer := range peers {
		if peer.Remove {
			continue
		}

		cfg.WriteString("\n[Peer]\n")
		cfg.WriteString(fmt.Sprintf("PublicKey = %s\n", peer.PublicKey.String()))

		if peer.PresharedKey != nil {
			cfg.WriteString(fmt.Sprintf("PresharedKey = %s\n", peer.PresharedKey.String()))
		}

		if peer.Endpoint != nil {
			cfg.WriteString(fmt.Sprintf("Endpoint = %s\n", peer.Endpoint.String()))
		}

		if len(peer.AllowedIPs) > 0 {
			allowedIPs := make([]string, 0, len(peer.AllowedIPs))
			for _, allowed := range peer.AllowedIPs {
				allowedIPs = append(allowedIPs, allowed.String())
			}
			sort.Strings(allowedIPs)
			cfg.WriteString(fmt.Sprintf("AllowedIPs = %s\n", strings.Join(allowedIPs, ", ")))
		}

		if peer.PersistentKeepaliveInterval != nil {
			keepaliveSeconds := int(peer.PersistentKeepaliveInterval.Seconds())
			if keepaliveSeconds < 0 {
				keepaliveSeconds = 0
			}
			cfg.WriteString(fmt.Sprintf("PersistentKeepalive = %d\n", keepaliveSeconds))
		}
	}

	return cfg.String()
}

func configureWireGuardDeviceWithSyncconf(interfaceName string, privateKey wgtypes.Key, listenPort uint, peers []wgtypes.PeerConfig) error {
	wgBinary, err := wireGuardResolveWGBinaryPath()
	if err != nil {
		return fmt.Errorf("failed_to_resolve_wireguard_binary: %w", err)
	}

	configContent := buildWireGuardSetconfConfig(privateKey, listenPort, peers)

	tempFile, err := os.CreateTemp("", "sylve-wireguard-*.conf")
	if err != nil {
		return fmt.Errorf("failed_to_create_wireguard_temp_config: %w", err)
	}

	tempPath := tempFile.Name()
	defer func() {
		_ = os.Remove(tempPath)
	}()

	if err := tempFile.Chmod(0o600); err != nil {
		_ = tempFile.Close()
		return fmt.Errorf("failed_to_secure_wireguard_temp_config: %w", err)
	}

	if _, err := tempFile.WriteString(configContent); err != nil {
		_ = tempFile.Close()
		return fmt.Errorf("failed_to_write_wireguard_temp_config: %w", err)
	}

	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("failed_to_close_wireguard_temp_config: %w", err)
	}

	if _, err := wireGuardRunCommand(wgBinary, "syncconf", interfaceName, tempPath); err != nil {
		return fmt.Errorf("failed_to_apply_wireguard_syncconf: %w", err)
	}

	return nil
}

func wireGuardRunRoute(fib uint, routeArgs ...string) (string, error) {
	if fib > 0 {
		args := make([]string, 0, len(routeArgs)+3)
		args = append(args, "-F", strconv.FormatUint(uint64(fib), 10), "/sbin/route")
		args = append(args, routeArgs...)
		return wireGuardRunCommand("/usr/sbin/setfib", args...)
	}
	return wireGuardRunCommand("/sbin/route", routeArgs...)
}

func wireGuardRouteInterfaces(cidr string, fib uint) ([]string, error) {
	prefix, err := netip.ParsePrefix(strings.TrimSpace(cidr))
	if err != nil {
		return nil, fmt.Errorf("invalid_wireguard_cidr: %s", cidr)
	}
	table, err := wireGuardRouteTable(fib)
	if err != nil {
		return nil, err
	}
	prefix = prefix.Masked()
	var ifaces []string
	for _, route := range table {
		if route.prefix == prefix {
			ifaces = append(ifaces, route.iface)
		}
	}
	return ifaces, nil
}

func checkWireGuardRoute(cidr string, iface string, fib uint) (bool, error) {
	ifaces, err := wireGuardRouteInterfaces(cidr, fib)
	if err != nil {
		return false, err
	}
	for _, other := range ifaces {
		if other != iface {
			return false, &wireGuardRouteConflictError{cidr: cidr, iface: other}
		}
	}
	return len(ifaces) > 0, nil
}

func addRouteViaInterface(cidr string, iface string, fib uint) (bool, error) {
	present, err := checkWireGuardRoute(cidr, iface, fib)
	if err != nil || present {
		return false, err
	}

	args := []string{"-n"}
	if strings.Contains(cidr, ":") {
		args = append(args, "-6")
	}
	args = append(args, "add", "-net", cidr, "-iface", iface)

	if _, err := wireGuardRunRoute(fib, args...); err != nil {
		return false, fmt.Errorf("failed_to_add_wireguard_route_%s: %w", cidr, err)
	}

	return true, nil
}

func expandedWireGuardRouteCIDRs(cidrs []string) []string {
	if len(cidrs) == 0 {
		return []string{}
	}

	expanded := make([]string, 0, len(cidrs)+2)
	for _, cidr := range cidrs {
		trimmed := strings.TrimSpace(cidr)
		_, network, err := net.ParseCIDR(trimmed)
		if err != nil || network == nil {
			expanded = append(expanded, trimmed)
			continue
		}

		ones, bits := network.Mask.Size()
		switch {
		case ones == 0 && bits == 32:
			expanded = append(expanded, "0.0.0.0/1", "128.0.0.0/1")
		case ones == 0 && bits == 128:
			expanded = append(expanded, "::/1", "8000::/1")
		default:
			expanded = append(expanded, trimmed)
		}
	}

	return sortedUnique(expanded)
}

func wireGuardEndpointRouteVia(endpoint netip.Addr, ownVia string) (string, bool, error) {
	table, err := wireGuardRouteTable(0)
	if err != nil {
		return "", false, err
	}
	host := netip.PrefixFrom(endpoint, endpoint.BitLen())
	var best *kernelRoute
	for index := range table {
		route := &table[index]
		if isManagedWireGuardInterface(route.iface) || !route.prefix.Contains(endpoint) {
			continue
		}
		if route.prefix == host {
			if ownVia != "" && (route.gateway == ownVia || route.iface == ownVia) {
				continue
			}
			return "", true, nil
		}
		if best == nil || route.prefix.Bits() > best.prefix.Bits() {
			best = route
		}
	}
	if best == nil {
		return "", false, fmt.Errorf("wireguard_endpoint_unroutable: %s", endpoint)
	}
	if gateway, err := netip.ParseAddr(best.gateway); err == nil {
		return gateway.String(), false, nil
	}
	return best.iface, false, nil
}

func wireGuardEndpointRouteArgs(action string, ip string, via string) []string {
	args := []string{"-n"}
	if strings.Contains(ip, ":") {
		args = append(args, "-6")
	}
	args = append(args, action, "-host", ip)
	if _, err := netip.ParseAddr(via); err == nil {
		return append(args, via)
	}
	return append(args, "-iface", via)
}

func wireGuardEndpointRoutePresent(ip string, via string) (bool, error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false, err
	}
	table, err := wireGuardRouteTable(0)
	if err != nil {
		return false, err
	}
	host := netip.PrefixFrom(addr, addr.BitLen())
	for _, route := range table {
		if route.prefix == host && (route.gateway == via || route.iface == via) {
			return true, nil
		}
	}
	return false, nil
}

func deleteWireGuardEndpointRoute(ip string, via string) error {
	present, err := wireGuardEndpointRoutePresent(ip, via)
	if err != nil || !present {
		return err
	}
	if _, err := wireGuardRunRoute(0, wireGuardEndpointRouteArgs("delete", ip, via)...); err != nil {
		return fmt.Errorf("failed_to_delete_wireguard_endpoint_route_%s: %w", ip, err)
	}
	return nil
}

func parseRouteGetField(output string, key string) string {
	lowerKey := strings.ToLower(key)
	lines := strings.Split(output, "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(strings.ToLower(trimmed), lowerKey) {
			continue
		}

		value := strings.TrimSpace(trimmed[len(key):])
		if value != "" {
			return value
		}

		parts := strings.Fields(trimmed)
		if len(parts) >= 2 {
			return strings.TrimSpace(parts[1])
		}
	}

	return ""
}

func deleteRouteViaInterface(cidr string, iface string, fib uint) error {
	ifaces, err := wireGuardRouteInterfaces(cidr, fib)
	if err != nil {
		return err
	}
	if !slices.Contains(ifaces, iface) {
		return nil
	}

	args := []string{"-n"}
	if strings.Contains(cidr, ":") {
		args = append(args, "-6")
	}
	args = append(args, "delete", "-net", cidr, "-iface", iface)

	if _, err := wireGuardRunRoute(fib, args...); err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "not in table") || strings.Contains(lower, "no such process") {
			return nil
		}
		return fmt.Errorf("failed_to_delete_wireguard_route_%s: %w", cidr, err)
	}

	return nil
}

func readWireGuardDevice(iface string) (*wgtypes.Device, error) {
	client, err := wireGuardNewWGClient()
	if err != nil {
		return nil, err
	}
	defer client.Close()

	return client.Device(iface)
}

// readWireGuardDeviceWithClient reads device state using the Service's persistent
// wgctrl client, avoiding a new kernel socket on every call. If the client has
// gone stale it is replaced once before returning an error.
func (s *Service) readWireGuardDeviceWithClient(iface string) (*wgtypes.Device, error) {
	s.wgClientMutex.Lock()
	defer s.wgClientMutex.Unlock()

	if s.wgClient == nil {
		client, err := wireGuardNewWGClient()
		if err != nil {
			return nil, err
		}
		s.wgClient = client
	}

	dev, err := s.wgClient.Device(iface)
	if err != nil {
		_ = s.wgClient.Close()
		newClient, newErr := wireGuardNewWGClient()
		if newErr != nil {
			s.wgClient = nil
			return nil, newErr
		}
		s.wgClient = newClient
		return s.wgClient.Device(iface)
	}

	return dev, nil
}

func (s *Service) syncWireGuardServiceFirewall() error {
	var server networkModels.WireGuardServer
	if err := s.DB.First(&server).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return s.syncWireGuardManagedFirewallRules(nil, false)
		}
		return err
	}
	return s.syncWireGuardManagedFirewallRules(&server, server.Enabled)
}

func (s *Service) EnableWireGuardService(_ context.Context) error {
	s.wireGuardServerMutationMutex.Lock()
	defer s.wireGuardServerMutationMutex.Unlock()
	s.wgRuntimeSyncPending = true

	if err := loadWireGuardKernelModule(); err != nil {
		return err
	}

	runtimeErr := s.syncWireGuardRuntime()
	if err := s.syncWireGuardServiceFirewall(); err != nil {
		return errors.Join(runtimeErr, err, s.teardownWireGuardRuntime())
	}
	s.wgRuntimeSyncPending = false
	return runtimeErr
}

func (s *Service) DisableWireGuardService(_ context.Context) error {
	s.wireGuardServerMutationMutex.Lock()
	defer s.wireGuardServerMutationMutex.Unlock()

	var server networkModels.WireGuardServer
	serverErr := s.DB.First(&server).Error
	if serverErr != nil && !errors.Is(serverErr, gorm.ErrRecordNotFound) {
		return serverErr
	}
	var configuredServer *networkModels.WireGuardServer
	if serverErr == nil {
		configuredServer = &server
	}
	if err := s.syncWireGuardManagedFirewallRules(configuredServer, false); err != nil {
		return err
	}

	s.flushWireGuardMetrics()
	if err := s.teardownWireGuardRuntime(); err != nil {
		runtimeRollbackErr := s.syncWireGuardRuntime()
		firewallRollbackErr := s.syncWireGuardManagedFirewallRules(configuredServer, configuredServer != nil && configuredServer.Enabled)
		s.wgRuntimeSyncPending = firewallRollbackErr != nil
		return errors.Join(err, runtimeRollbackErr, firewallRollbackErr)
	}
	s.wgRuntimeSyncPending = false
	return nil
}

func (s *Service) syncWireGuardRuntime() error {
	s.wireGuardClientMutationMutex.Lock()
	defer s.wireGuardClientMutationMutex.Unlock()
	var errs []error

	managedIfaces, err := listManagedWireGuardInterfaces()
	if err != nil {
		return err
	}

	for _, iface := range managedIfaces {
		if err := destroyWireGuardInterface(iface); err != nil {
			logger.L.Warn().Err(err).Str("interface", iface).Msg("failed to cleanup managed wireguard interface before runtime sync")
		}
	}

	var server networkModels.WireGuardServer
	err = s.DB.Preload("Peers").First(&server).Error
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	} else {
		if server.Enabled {
			created, err := s.applyWireGuardServerRuntime(&server)
			if err != nil {
				errs = append(errs, fmt.Errorf("wireguard_server_runtime_sync_failed: %w", err))
			} else if created {
				if err := s.DB.Model(&server).Update("restarted_at", wireGuardCurrentTime()).Error; err != nil {
					errs = append(errs, err)
				}
			}
		} else {
			if err := s.teardownWireGuardServerRuntime(); err != nil {
				errs = append(errs, fmt.Errorf("wireguard_server_runtime_teardown_failed: %w", err))
			}
		}
	}

	var clients []networkModels.WireGuardClient
	if err := s.DB.Find(&clients).Error; err != nil {
		errs = append(errs, err)
		return errors.Join(errs...)
	}

	for i := range clients {
		client := clients[i]
		if client.Enabled {
			created, err := s.applyWireGuardClientRuntime(&client)
			if err != nil {
				logger.L.Warn().Err(err).Uint("client_id", client.ID).Str("endpoint", client.EndpointHost).Msg("wireguard client did not start; retrying in the background")
			} else if created {
				if err := s.markWireGuardClientRestarted(&client); err != nil {
					errs = append(errs, err)
				}
			}
		} else if err := s.teardownWireGuardClientRuntime(&client); err != nil {
			logger.L.Warn().Err(err).Uint("client_id", client.ID).Msg("failed to tear down a disabled wireguard client")
		}
	}

	s.flushWireGuardMetricsOnConfigChange()
	return errors.Join(errs...)
}

func isManagedWireGuardInterface(name string) bool {
	id, isClient := strings.CutPrefix(name, wireGuardClientInterfacePrefx)
	_, idErr := strconv.ParseUint(id, 10, 64)
	return name == wireGuardServerInterfaceName || (isClient && idErr == nil)
}

func listManagedWireGuardInterfaces() ([]string, error) {
	ifaces, err := wireGuardListInterfaces()
	if err != nil {
		return nil, err
	}

	managed := make([]string, 0, len(ifaces))
	for _, iface := range ifaces {
		if name := strings.TrimSpace(iface.Name); isManagedWireGuardInterface(name) {
			managed = append(managed, name)
		}
	}

	sort.Strings(managed)
	return managed, nil
}

func (s *Service) teardownWireGuardRuntime() error {
	s.wireGuardClientMutationMutex.Lock()
	defer s.wireGuardClientMutationMutex.Unlock()

	var clients []networkModels.WireGuardClient
	if err := s.DB.Find(&clients).Error; err != nil {
		return err
	}

	for i := range clients {
		if err := s.teardownWireGuardClientRuntime(&clients[i]); err != nil {
			logger.L.Warn().Err(err).Msg("failed to teardown wireguard client runtime")
		}
	}

	return s.teardownWireGuardServerRuntime()
}

func sortedUnique(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}

	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}

	sort.Strings(out)
	return out
}

func endpointToHostPort(host string, port uint) (string, error) {
	h := strings.TrimSpace(host)
	if h == "" {
		return "", ErrWireGuardEndpointHostRequired
	}

	if port == 0 {
		return "", ErrWireGuardEndpointPortInvalid
	}

	return net.JoinHostPort(h, strconv.Itoa(int(port))), nil
}
