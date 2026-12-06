// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	"github.com/alchemillahq/sylve/internal/logger"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"gorm.io/gorm"
)

func (s *Service) GetWireGuardClients() ([]networkModels.WireGuardClient, error) {
	s.wireGuardClientMutationMutex.Lock()
	defer s.wireGuardClientMutationMutex.Unlock()

	if err := s.requireWireGuardServiceEnabled(); err != nil {
		return nil, err
	}

	var clients []networkModels.WireGuardClient
	if err := s.DB.Find(&clients).Error; err != nil {
		return nil, err
	}
	s.overlayWireGuardClientRuntime(clients)

	names := make([]string, 0, len(clients))
	for _, client := range clients {
		names = append(names, wireGuardClientInterfaceName(client.ID))
	}
	usage, err := s.interfaceUsage(names...)
	if err != nil {
		return nil, err
	}
	for i := range clients {
		clients[i].UsedBy = usage[wireGuardClientInterfaceName(clients[i].ID)]
	}

	return clients, nil
}

func (s *Service) overlayWireGuardClientRuntime(clients []networkModels.WireGuardClient) {
	now := wireGuardCurrentTime()

	s.wgMetricsMutex.RLock()
	defer s.wgMetricsMutex.RUnlock()

	for i := range clients {
		client := &clients[i]
		client.RuntimeState = networkModels.WireGuardClientRuntimeUnknown
		if !client.Enabled {
			client.Uptime = 0
		}

		cached, ok := s.wgClientMetricsCache[client.ID]
		if !ok {
			continue
		}

		client.RX = cached.rx
		client.TX = cached.tx
		client.LastHandshake = cached.lastHandshake
		if cached.runtimeState != "" {
			client.RuntimeState = cached.runtimeState
		}
		if !cached.runtimeObservedAt.IsZero() {
			observedAt := cached.runtimeObservedAt
			client.RuntimeObservedAt = &observedAt
		}
		if client.Enabled && !cached.restartedAt.IsZero() && !now.Before(cached.restartedAt) {
			client.Uptime = uint64(now.Sub(cached.restartedAt) / time.Second)
		}
	}
}

func cloneWireGuardClient(client *networkModels.WireGuardClient) networkModels.WireGuardClient {
	if client == nil {
		return networkModels.WireGuardClient{}
	}

	cloned := *client
	cloned.AllowedIPs = append([]string(nil), client.AllowedIPs...)
	cloned.Addresses = append([]string(nil), client.Addresses...)
	return cloned
}

func normalizeWireGuardClientName(value string) (string, error) {
	name := strings.TrimSpace(value)
	if name == "" {
		return "", invalidWireGuardClient("wireguard_client_name_required", nil)
	}
	if len(name) > MaxWireGuardClientNameBytes {
		return "", invalidWireGuardClient("wireguard_client_name_too_long", nil)
	}
	return name, nil
}

func normalizeWireGuardEndpointHost(value string) (string, error) {
	host := strings.TrimSpace(value)
	if host == "" {
		return "", ErrWireGuardEndpointHostRequired
	}
	if strings.HasPrefix(host, "[") || strings.HasSuffix(host, "]") {
		if !strings.HasPrefix(host, "[") || !strings.HasSuffix(host, "]") || len(host) < 3 {
			return "", invalidWireGuardClient("invalid_wireguard_endpoint_host", nil)
		}
		host = host[1 : len(host)-1]
	}
	if len(host) > MaxWireGuardClientEndpointBytes {
		return "", invalidWireGuardClient("wireguard_endpoint_host_too_long", nil)
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return host, nil
	}

	domain := strings.TrimSuffix(host, ".")
	if domain == "" {
		return "", invalidWireGuardClient("invalid_wireguard_endpoint_host", nil)
	}
	for _, label := range strings.Split(domain, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", invalidWireGuardClient("invalid_wireguard_endpoint_host", nil)
		}
		for _, char := range label {
			if (char >= 'a' && char <= 'z') ||
				(char >= 'A' && char <= 'Z') ||
				(char >= '0' && char <= '9') ||
				char == '-' {
				continue
			}
			return "", invalidWireGuardClient("invalid_wireguard_endpoint_host", nil)
		}
	}
	return host, nil
}

func normalizeWireGuardClientCIDRs(values []string, required error, tooManyCode string) ([]string, error) {
	if len(values) > MaxWireGuardClientCIDRs {
		return nil, invalidWireGuardClient(tooManyCode, nil)
	}

	normalized := sortedUnique(values)
	if len(normalized) == 0 {
		return nil, required
	}
	for _, cidr := range normalized {
		if len(cidr) > MaxWireGuardClientCIDRBytes {
			return nil, invalidWireGuardClient("wireguard_client_cidr_too_long", nil)
		}
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			return nil, invalidWireGuardClient("invalid_wireguard_cidr", err)
		}
	}
	return normalized, nil
}

func normalizeWireGuardClient(client *networkModels.WireGuardClient) error {
	if client == nil {
		return invalidWireGuardClient("wireguard_client_required", nil)
	}

	name, err := normalizeWireGuardClientName(client.Name)
	if err != nil {
		return err
	}
	client.Name = name

	client.EndpointHost, err = normalizeWireGuardEndpointHost(client.EndpointHost)
	if err != nil {
		return err
	}
	if client.EndpointPort == 0 || client.EndpointPort > 65535 {
		return ErrWireGuardEndpointPortInvalid
	}
	if client.ListenPort > 65535 {
		return invalidWireGuardClient("invalid_wireguard_listen_port", nil)
	}
	if client.MTU == 0 {
		client.MTU = 1280
	} else if client.MTU < 576 || client.MTU > 9000 {
		return invalidWireGuardClient("invalid_wireguard_mtu", nil)
	}

	client.PrivateKey = strings.TrimSpace(client.PrivateKey)
	if client.PrivateKey == "" {
		return ErrWireGuardClientPrivateKeyReq
	}
	client.PublicKey, err = wireGuardPublicKeyFromPrivate(client.PrivateKey)
	if err != nil {
		return invalidWireGuardClient("invalid_wireguard_private_key", err)
	}

	client.PeerPublicKey = strings.TrimSpace(client.PeerPublicKey)
	if client.PeerPublicKey == "" {
		return ErrWireGuardPeerPublicKeyRequired
	}
	peerPublicKey, err := wgtypes.ParseKey(client.PeerPublicKey)
	if err != nil {
		return invalidWireGuardClient("invalid_wireguard_peer_public_key", err)
	}
	client.PeerPublicKey = peerPublicKey.String()

	client.PreSharedKey = strings.TrimSpace(client.PreSharedKey)
	if err := validateWireGuardPSK(client.PreSharedKey); err != nil {
		return invalidWireGuardClient("invalid_wireguard_psk", err)
	}

	client.AllowedIPs, err = normalizeWireGuardClientCIDRs(
		client.AllowedIPs,
		ErrWireGuardAllowedIPsRequired,
		"wireguard_client_too_many_allowed_ips",
	)
	if err != nil {
		return err
	}
	client.Addresses, err = normalizeWireGuardClientCIDRs(
		client.Addresses,
		ErrWireGuardAddressesRequired,
		"wireguard_client_too_many_addresses",
	)
	return err
}

func (s *Service) ensureWireGuardClientNameAvailable(name string, exceptID uint) error {
	query := s.DB.Model(&networkModels.WireGuardClient{}).Where("name = ?", name)
	if exceptID != 0 {
		query = query.Where("id <> ?", exceptID)
	}

	var count int64
	if err := query.Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return wireGuardClientConflict("wireguard_client_name_conflict", nil)
	}
	return nil
}

func (s *Service) ensureWireGuardClientListenPortAvailable(port uint, exceptID uint) error {
	if port == 0 {
		return nil
	}
	var servers int64
	if err := s.DB.Model(&networkModels.WireGuardServer{}).Where("port = ?", port).Count(&servers).Error; err != nil {
		return err
	}
	if servers > 0 {
		return wireGuardClientConflict("wireguard_client_listen_port_used_by_server", nil)
	}
	var clients int64
	if err := s.DB.Model(&networkModels.WireGuardClient{}).Where("listen_port = ? AND id <> ?", port, exceptID).Count(&clients).Error; err != nil {
		return err
	}
	if clients > 0 {
		return wireGuardClientConflict("wireguard_client_listen_port_conflict", nil)
	}
	return nil
}

func checkWireGuardClientRoutes(client *networkModels.WireGuardClient) error {
	if !client.Enabled || !client.RouteAllowedIPs {
		return nil
	}
	for _, cidr := range expandedWireGuardRouteCIDRs(client.AllowedIPs) {
		_, err := checkWireGuardRoute(cidr, wireGuardClientInterfaceName(client.ID), client.FIB)
		var conflict *wireGuardRouteConflictError
		if errors.As(err, &conflict) {
			return wireGuardClientConflict("wireguard_client_route_conflict", err)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func wireGuardClientFullTunnels(client *networkModels.WireGuardClient) (v4 bool, v6 bool) {
	if !client.RouteAllowedIPs {
		return false, false
	}
	for _, cidr := range client.AllowedIPs {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(cidr))
		if err != nil || prefix.Bits() != 0 {
			continue
		}
		if prefix.Addr().Is4() {
			v4 = true
		} else {
			v6 = true
		}
	}
	return v4, v6
}

func (s *Service) checkWireGuardClient(client *networkModels.WireGuardClient, previous *networkModels.WireGuardClient) error {
	if _, err := netip.ParseAddr(client.EndpointHost); err != nil {
		labels := strings.Split(strings.TrimSuffix(client.EndpointHost, "."), ".")
		if strings.Trim(labels[len(labels)-1], "0123456789") == "" {
			return invalidWireGuardClient("invalid_wireguard_endpoint_host", nil)
		}
	}
	if client.FIB >= uint(getNetFIBCount()) {
		return invalidWireGuardClient("invalid_wireguard_fib", nil)
	}
	if client.PeerPublicKey == client.PublicKey {
		return invalidWireGuardClient("wireguard_client_peer_key_is_own", nil)
	}
	if client.MTU < 1280 && slices.ContainsFunc(client.Addresses, func(cidr string) bool { return strings.Contains(cidr, ":") }) {
		return invalidWireGuardClient("wireguard_ipv6_mtu_too_small", nil)
	}

	v4, v6 := wireGuardClientFullTunnels(client)
	if (v4 || v6) && client.FIB == 0 {
		return invalidWireGuardClient("wireguard_client_full_tunnel_requires_fib", nil)
	}
	if (v4 || v6) && client.Enabled {
		var others []networkModels.WireGuardClient
		if err := s.DB.Where("enabled = ? AND fib = ? AND id <> ?", true, client.FIB, client.ID).Find(&others).Error; err != nil {
			return err
		}
		for i := range others {
			otherV4, otherV6 := wireGuardClientFullTunnels(&others[i])
			if (v4 && otherV4) || (v6 && otherV6) {
				return wireGuardClientConflict("wireguard_client_full_tunnel_fib_conflict", nil)
			}
		}
	}

	if err := s.ensureWireGuardClientListenPortAvailable(client.ListenPort, client.ID); err != nil {
		return err
	}
	portChanged := previous == nil || !previous.Enabled || previous.ListenPort != client.ListenPort
	if client.ListenPort != 0 && portChanged && s.isWireGuardUDPPortInUse(int(client.ListenPort)) {
		return wireGuardClientConflict("wireguard_client_listen_port_in_use", nil)
	}
	return checkWireGuardClientRoutes(client)
}

func (s *Service) createWireGuardClient(client *networkModels.WireGuardClient) error {
	if client == nil {
		return invalidWireGuardClient("wireguard_client_required", nil)
	}

	enabled := client.Enabled
	if err := s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(client).Error; err != nil {
			return err
		}
		if enabled {
			return nil
		}
		return tx.Model(&networkModels.WireGuardClient{}).
			Where("id = ?", client.ID).
			Update("enabled", false).Error
	}); err != nil {
		return err
	}
	client.Enabled = enabled
	return nil
}

func (s *Service) persistWireGuardClient(client *networkModels.WireGuardClient, includeOperationalState bool) error {
	if client == nil || client.ID == 0 {
		return ErrWireGuardClientNotFound
	}

	fields := []string{
		"Name",
		"EndpointHost",
		"EndpointPort",
		"ListenPort",
		"PrivateKey",
		"PublicKey",
		"PeerPublicKey",
		"PreSharedKey",
		"AllowedIPs",
		"Addresses",
		"RouteAllowedIPs",
		"MTU",
		"Metric",
		"FIB",
		"PersistentKeepalive",
	}
	if includeOperationalState {
		fields = append(fields, "Enabled", "RestartedAt")
	}

	return s.DB.Model(&networkModels.WireGuardClient{}).
		Where("id = ?", client.ID).
		Select(fields).
		Updates(client).Error
}

func (s *Service) loadWireGuardClient(id uint) (*networkModels.WireGuardClient, error) {
	var client networkModels.WireGuardClient
	if err := s.DB.First(&client, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrWireGuardClientNotFound
		}
		return nil, err
	}
	return &client, nil
}

func (s *Service) restoreWireGuardClientMutation(
	previous *networkModels.WireGuardClient,
	current *networkModels.WireGuardClient,
	rollbackDatabase func() error,
) error {
	var rollbackErrors []error
	if current != nil {
		if err := s.teardownWireGuardClientRuntime(current); err != nil {
			rollbackErrors = append(rollbackErrors, fmt.Errorf("remove failed wireguard client runtime state: %w", err))
		}
	}
	if rollbackDatabase != nil {
		if err := rollbackDatabase(); err != nil {
			rollbackErrors = append(rollbackErrors, fmt.Errorf("restore wireguard client database state: %w", err))
		}
	}
	if previous != nil {
		if previous.Enabled {
			if err := s.applyWireGuardClientChange(previous); err != nil {
				rollbackErrors = append(rollbackErrors, fmt.Errorf("restore wireguard client runtime state: %w", err))
			}
		} else if err := s.teardownWireGuardClientRuntime(previous); err != nil {
			rollbackErrors = append(rollbackErrors, fmt.Errorf("restore disabled wireguard client runtime state: %w", err))
		}
	}
	s.flushWireGuardMetricsOnConfigChange()
	return errors.Join(rollbackErrors...)
}

func (s *Service) CreateWireGuardClient(req *WireGuardClientRequest) (uint, error) {
	s.wireGuardClientMutationMutex.Lock()
	defer s.wireGuardClientMutationMutex.Unlock()

	if err := s.requireWireGuardServiceEnabled(); err != nil {
		return 0, err
	}
	if req == nil {
		return 0, invalidWireGuardClient("wireguard_client_required", nil)
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	listenPort := uint(0)
	if req.ListenPort != nil {
		listenPort = *req.ListenPort
	}

	routeAllowedIPs := true
	if req.RouteAllowedIPs != nil {
		routeAllowedIPs = *req.RouteAllowedIPs
	}

	mtu := uint(1280)
	if req.MTU != nil {
		mtu = *req.MTU
	}

	metric := uint(0)
	if req.Metric != nil {
		metric = *req.Metric
	}

	fib := uint(0)
	if req.FIB != nil {
		fib = *req.FIB
	}

	persistentKeepalive := false
	if req.PersistentKeepalive != nil {
		persistentKeepalive = *req.PersistentKeepalive
	}

	client := networkModels.WireGuardClient{
		Enabled:             enabled,
		Name:                req.Name,
		EndpointHost:        req.EndpointHost,
		EndpointPort:        req.EndpointPort,
		ListenPort:          listenPort,
		PrivateKey:          req.PrivateKey,
		PeerPublicKey:       req.PeerPublicKey,
		AllowedIPs:          req.AllowedIPs,
		Addresses:           req.Addresses,
		RouteAllowedIPs:     routeAllowedIPs,
		MTU:                 mtu,
		Metric:              metric,
		FIB:                 fib,
		PersistentKeepalive: persistentKeepalive,
	}
	if req.PreSharedKey != nil {
		client.PreSharedKey = *req.PreSharedKey
	}
	if err := normalizeWireGuardClient(&client); err != nil {
		return 0, err
	}
	if err := s.ensureWireGuardClientNameAvailable(client.Name, 0); err != nil {
		return 0, err
	}
	if err := s.checkWireGuardClient(&client, nil); err != nil {
		return 0, err
	}

	if err := s.createWireGuardClient(&client); err != nil {
		return 0, err
	}
	rollbackDatabase := func() error {
		return s.DB.Delete(&networkModels.WireGuardClient{}, client.ID).Error
	}

	if client.Enabled {
		if err := s.applyWireGuardClientChange(&client); err != nil {
			return 0, errors.Join(err, s.restoreWireGuardClientMutation(nil, &client, rollbackDatabase))
		}
	}

	s.flushWireGuardMetricsOnConfigChange()
	return client.ID, nil
}

func (s *Service) EditWireGuardClient(req *WireGuardClientRequest) error {
	s.wireGuardClientMutationMutex.Lock()
	defer s.wireGuardClientMutationMutex.Unlock()

	if err := s.requireWireGuardServiceEnabled(); err != nil {
		return err
	}

	if req == nil || req.ID == nil {
		return ErrWireGuardClientNotFound
	}

	stored, err := s.loadWireGuardClient(*req.ID)
	if err != nil {
		return err
	}
	previous := cloneWireGuardClient(stored)
	client := cloneWireGuardClient(stored)

	privateKey := strings.TrimSpace(req.PrivateKey)
	if privateKey == "" {
		return ErrWireGuardClientPrivateKeyReq
	}
	client.PrivateKey = privateKey

	if strings.TrimSpace(req.Name) != "" {
		client.Name = strings.TrimSpace(req.Name)
	}

	if strings.TrimSpace(req.EndpointHost) != "" {
		client.EndpointHost = strings.TrimSpace(req.EndpointHost)
	}
	if req.EndpointPort > 0 {
		client.EndpointPort = req.EndpointPort
	}
	if req.ListenPort != nil {
		client.ListenPort = *req.ListenPort
	}

	if strings.TrimSpace(req.PeerPublicKey) != "" {
		client.PeerPublicKey = strings.TrimSpace(req.PeerPublicKey)
	}

	if req.PreSharedKey != nil {
		client.PreSharedKey = strings.TrimSpace(*req.PreSharedKey)
	}

	if req.AllowedIPs != nil {
		client.AllowedIPs = req.AllowedIPs
	}

	if req.Addresses != nil {
		client.Addresses = req.Addresses
	}

	if req.RouteAllowedIPs != nil {
		client.RouteAllowedIPs = *req.RouteAllowedIPs
	}
	if req.MTU != nil {
		client.MTU = *req.MTU
	}
	if req.Metric != nil {
		client.Metric = *req.Metric
	}
	if req.FIB != nil {
		client.FIB = *req.FIB
	}
	if req.PersistentKeepalive != nil {
		client.PersistentKeepalive = *req.PersistentKeepalive
	}

	if err := normalizeWireGuardClient(&client); err != nil {
		return err
	}
	if err := s.ensureWireGuardClientNameAvailable(client.Name, client.ID); err != nil {
		return err
	}
	if err := s.checkWireGuardClient(&client, &previous); err != nil {
		return err
	}
	if err := s.persistWireGuardClient(&client, false); err != nil {
		return err
	}
	rollbackDatabase := func() error {
		return s.persistWireGuardClient(&previous, true)
	}

	if !client.Enabled {
		s.flushWireGuardMetricsOnConfigChange()
		return nil
	}

	if previous.FIB != client.FIB {
		if err := s.teardownWireGuardClientRuntime(&previous); err != nil {
			return errors.Join(err, s.restoreWireGuardClientMutation(&previous, &client, rollbackDatabase))
		}
		client.EndpointRouteIP, client.EndpointRouteVia = "", ""
	}
	if err := s.applyWireGuardClientChange(&client); err != nil {
		return errors.Join(err, s.restoreWireGuardClientMutation(&previous, &client, rollbackDatabase))
	}
	s.flushWireGuardMetricsOnConfigChange()
	return nil
}

func (s *Service) SetWireGuardClientEnabled(id uint, enabled bool) error {
	s.wireGuardClientMutationMutex.Lock()
	defer s.wireGuardClientMutationMutex.Unlock()

	if err := s.requireWireGuardServiceEnabled(); err != nil {
		return err
	}

	stored, err := s.loadWireGuardClient(id)
	if err != nil {
		return err
	}
	previous := cloneWireGuardClient(stored)
	if previous.Enabled == enabled {
		return nil
	}

	client := cloneWireGuardClient(stored)
	client.Enabled = enabled
	if err := normalizeWireGuardClient(&client); err != nil {
		return err
	}
	if enabled {
		if err := s.checkWireGuardClient(&client, &previous); err != nil {
			return err
		}
	}
	if err := s.DB.Model(&networkModels.WireGuardClient{}).
		Where("id = ?", client.ID).
		Update("enabled", enabled).Error; err != nil {
		return err
	}
	rollbackDatabase := func() error {
		return s.persistWireGuardClient(&previous, true)
	}

	if client.Enabled {
		if err := s.applyWireGuardClientChange(&client); err != nil {
			return errors.Join(err, s.restoreWireGuardClientMutation(&previous, &client, rollbackDatabase))
		}
		s.flushWireGuardMetricsOnConfigChange()
		return nil
	}

	if err := s.teardownWireGuardClientRuntime(&previous); err != nil {
		return errors.Join(err, s.restoreWireGuardClientMutation(&previous, &client, rollbackDatabase))
	}
	s.flushWireGuardMetricsOnConfigChange()
	return nil
}

func (s *Service) DeleteWireGuardClient(id uint) error {
	unlockInterfaceReferences := s.lockInterfaceReferencesWrite()
	defer unlockInterfaceReferences()
	s.wireGuardClientMutationMutex.Lock()
	defer s.wireGuardClientMutationMutex.Unlock()

	if err := s.requireWireGuardServiceEnabled(); err != nil {
		return err
	}

	stored, err := s.loadWireGuardClient(id)
	if err != nil {
		return err
	}
	client := cloneWireGuardClient(stored)

	name := wireGuardClientInterfaceName(client.ID)
	usage, err := s.interfaceUsage(name)
	if err != nil {
		return err
	}
	if uses := usage[name]; len(uses) > 0 {
		return wireGuardClientConflict("wireguard_client_in_use_by_"+uses[0].Type, nil)
	}

	if err := s.DB.Delete(&networkModels.WireGuardClient{}, client.ID).Error; err != nil {
		return err
	}
	rollbackDatabase := func() error {
		return s.createWireGuardClient(&client)
	}
	if err := s.teardownWireGuardClientRuntime(&client); err != nil {
		return errors.Join(err, s.restoreWireGuardClientMutation(&client, &client, rollbackDatabase))
	}
	s.flushWireGuardMetricsOnConfigChange()
	return nil
}

func buildWireGuardClientPeer(client *networkModels.WireGuardClient) (wgtypes.PeerConfig, error) {
	peerPublicKey, err := wgtypes.ParseKey(strings.TrimSpace(client.PeerPublicKey))
	if err != nil {
		return wgtypes.PeerConfig{}, fmt.Errorf("invalid_wireguard_peer_public_key: %w", err)
	}

	allowedIPs, err := parseAllowedIPs(client.AllowedIPs)
	if err != nil {
		return wgtypes.PeerConfig{}, err
	}

	endpointAddr, err := endpointToHostPort(client.EndpointHost, client.EndpointPort)
	if err != nil {
		return wgtypes.PeerConfig{}, err
	}

	resolvedEndpoint, err := wireGuardResolveUDP("udp", endpointAddr)
	if err != nil {
		return wgtypes.PeerConfig{}, invalidWireGuardClient("wireguard_client_endpoint_unresolved", err)
	}

	peer := wgtypes.PeerConfig{
		PublicKey:         peerPublicKey,
		Endpoint:          resolvedEndpoint,
		AllowedIPs:        allowedIPs,
		ReplaceAllowedIPs: true,
	}

	if strings.TrimSpace(client.PreSharedKey) != "" {
		preSharedKey, err := wgtypes.ParseKey(strings.TrimSpace(client.PreSharedKey))
		if err != nil {
			return wgtypes.PeerConfig{}, fmt.Errorf("invalid_wireguard_preshared_key: %w", err)
		}
		peer.PresharedKey = &preSharedKey
	}

	if client.PersistentKeepalive {
		interval := 25 * time.Second
		peer.PersistentKeepaliveInterval = &interval
	}

	return peer, nil
}

func (s *Service) applyWireGuardClientChange(client *networkModels.WireGuardClient) error {
	created, err := s.applyWireGuardClientRuntime(client)
	if err != nil || !created {
		return err
	}
	if err := s.markWireGuardClientRestarted(client); err != nil {
		return err
	}
	if err := s.ReconcileManagedRoutes(); err != nil {
		logger.L.Warn().Err(err).Uint("client_id", client.ID).Msg("failed to restore static routes after a wireguard client restart")
	}
	return nil
}

func (s *Service) markWireGuardClientRestarted(client *networkModels.WireGuardClient) error {
	restartedAt := wireGuardCurrentTime()
	if err := s.DB.Model(&networkModels.WireGuardClient{}).Where("id = ?", client.ID).
		Updates(map[string]any{"restarted_at": restartedAt, "kernel_last_rx": 0, "kernel_last_tx": 0}).Error; err != nil {
		return err
	}
	client.RestartedAt = restartedAt
	return nil
}

func (s *Service) applyWireGuardClientRuntime(client *networkModels.WireGuardClient) (created bool, err error) {
	if client == nil {
		return false, nil
	}

	if !client.Enabled {
		return false, s.teardownWireGuardClientRuntime(client)
	}

	if err = parseWireGuardCIDRs(client.Addresses); err != nil {
		return false, err
	}

	peerConfig, err := buildWireGuardClientPeer(client)
	if err != nil {
		return false, err
	}

	interfaceName := wireGuardClientInterfaceName(client.ID)
	created = !wireGuardInterfaceExists(interfaceName)
	if created {
		s.forgetWireGuardClientRoutes(client.ID)
		s.resetWireGuardClientKernelBaseline(client.ID)
		if err = ensureWireGuardInterface(interfaceName); err != nil {
			return false, err
		}
		defer func() {
			if err == nil {
				return
			}
			if teardownErr := s.teardownWireGuardClientRuntime(client); teardownErr != nil {
				logger.L.Warn().Err(teardownErr).Uint("client_id", client.ID).Msg("failed to rollback wireguard client runtime after apply error")
			}
		}()
	} else if err = removeStaleWireGuardAddresses(interfaceName, client.Addresses); err != nil {
		return false, err
	}

	if err = configureWireGuardInterface(interfaceName, client.Addresses, client.MTU, client.Metric, client.FIB); err != nil {
		return created, err
	}

	if err = configureWireGuardDevice(interfaceName, client.PrivateKey, client.ListenPort, []wgtypes.PeerConfig{peerConfig}); err != nil {
		return created, err
	}

	endpoint, _ := netip.AddrFromSlice(peerConfig.Endpoint.IP)
	return created, s.reconcileWireGuardClientRoutes(client, endpoint.Unmap())
}

func (s *Service) reconcileWireGuardClientRoutes(client *networkModels.WireGuardClient, endpoint netip.Addr) error {
	var desired []string
	if client.RouteAllowedIPs {
		desired = expandedWireGuardRouteCIDRs(client.AllowedIPs)
	}
	if err := s.reconcileWireGuardClientEndpointRoute(client, endpoint, desired); err != nil {
		return err
	}

	s.wgClientRoutesMutex.Lock()
	defer s.wgClientRoutesMutex.Unlock()
	if s.wgClientRoutes == nil {
		s.wgClientRoutes = make(map[uint]map[string]struct{})
	}
	tracked := s.wgClientRoutes[client.ID]
	if tracked == nil {
		tracked = make(map[string]struct{}, len(desired))
		s.wgClientRoutes[client.ID] = tracked
	}

	interfaceName := wireGuardClientInterfaceName(client.ID)
	for cidr := range tracked {
		if slices.Contains(desired, cidr) {
			continue
		}
		if err := deleteRouteViaInterface(cidr, interfaceName, client.FIB); err != nil {
			return err
		}
		delete(tracked, cidr)
	}
	for _, cidr := range desired {
		if _, ok := tracked[cidr]; ok {
			continue
		}
		added, err := addRouteViaInterface(cidr, interfaceName, client.FIB)
		var conflict *wireGuardRouteConflictError
		if errors.As(err, &conflict) {
			logger.L.Warn().Uint("client_id", client.ID).Str("network", cidr).Str("interface", conflict.iface).Msg("skipped a wireguard client route that another interface already uses")
			continue
		}
		if err != nil {
			return err
		}
		if added {
			tracked[cidr] = struct{}{}
		}
	}
	return nil
}

func wireGuardPrefixesContainAddr(cidrs []string, addr netip.Addr) bool {
	for _, cidr := range cidrs {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(cidr))
		if err == nil && prefix.Masked().Contains(addr) {
			return true
		}
	}
	return false
}

func (s *Service) reconcileWireGuardClientEndpointRoute(client *networkModels.WireGuardClient, endpoint netip.Addr, routes []string) error {
	wantIP, wantVia := "", ""
	if client.FIB == 0 && endpoint.IsValid() && wireGuardPrefixesContainAddr(routes, endpoint) {
		ownVia := ""
		if client.EndpointRouteIP == endpoint.String() {
			ownVia = client.EndpointRouteVia
		}
		via, taken, err := wireGuardEndpointRouteVia(endpoint, ownVia)
		if err != nil {
			return err
		}
		if !taken {
			wantIP, wantVia = endpoint.String(), via
		}
	}

	if client.EndpointRouteIP == wantIP && client.EndpointRouteVia == wantVia {
		if wantIP == "" {
			return nil
		}
		present, err := wireGuardEndpointRoutePresent(wantIP, wantVia)
		if err != nil || present {
			return err
		}
	} else if client.EndpointRouteIP != "" {
		if err := deleteWireGuardEndpointRoute(client.EndpointRouteIP, client.EndpointRouteVia); err != nil {
			return err
		}
	}

	if wantIP != "" {
		if _, err := wireGuardRunRoute(0, wireGuardEndpointRouteArgs("add", wantIP, wantVia)...); err != nil {
			return fmt.Errorf("failed_to_add_wireguard_endpoint_route_%s: %w", wantIP, err)
		}
	}
	return s.saveWireGuardClientEndpointRoute(client, wantIP, wantVia)
}

func (s *Service) saveWireGuardClientEndpointRoute(client *networkModels.WireGuardClient, ip string, via string) error {
	if err := s.DB.Model(&networkModels.WireGuardClient{}).
		Where("id = ?", client.ID).
		Updates(map[string]any{"endpoint_route_ip": ip, "endpoint_route_via": via}).Error; err != nil {
		return err
	}
	client.EndpointRouteIP, client.EndpointRouteVia = ip, via
	return nil
}

func (s *Service) forgetWireGuardClientRoutes(id uint) {
	s.wgClientRoutesMutex.Lock()
	delete(s.wgClientRoutes, id)
	s.wgClientRoutesMutex.Unlock()
}

func (s *Service) teardownWireGuardClientRuntime(client *networkModels.WireGuardClient) error {
	if client == nil {
		return nil
	}

	s.forgetWireGuardClientRoutes(client.ID)
	if client.EndpointRouteIP != "" {
		if err := deleteWireGuardEndpointRoute(client.EndpointRouteIP, client.EndpointRouteVia); err != nil {
			return err
		}
		if err := s.saveWireGuardClientEndpointRoute(client, "", ""); err != nil {
			return err
		}
	}

	return destroyWireGuardInterface(wireGuardClientInterfaceName(client.ID))
}

func resolveEndpointIPs(host string) ([]string, error) {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" {
		return nil, nil
	}

	if ip := net.ParseIP(trimmed); ip != nil {
		return []string{ip.String()}, nil
	}

	resolved, err := wireGuardLookupIP(trimmed)
	if err != nil {
		return nil, err
	}

	out := make([]string, 0, len(resolved))
	for _, ip := range resolved {
		out = append(out, ip.String())
	}

	return sortedUnique(out), nil
}
