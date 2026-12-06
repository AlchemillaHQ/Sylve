// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package mdns

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/alchemillahq/sylve/internal/db/models"
	mdnsModels "github.com/alchemillahq/sylve/internal/db/models/mdns"
	sambaModels "github.com/alchemillahq/sylve/internal/db/models/samba"
	mdnsInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/mdns"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/internal/network/interfaceref"

	"github.com/alchemillahq/sylve/pkg/network/mdns"
	"gorm.io/gorm"
)

var _ mdnsInterfaces.MdnsServiceInterface = (*Service)(nil)

var (
	ErrInvalidRecord    = errors.New("invalid mDNS record")
	ErrInvalidSettings  = errors.New("invalid mDNS settings")
	ErrRecordNotFound   = errors.New("mDNS record not found")
	ErrRecordConflict   = errors.New("mDNS record conflicts with an existing record")
	serviceTypePattern  = regexp.MustCompile(`^_([a-z0-9](?:[a-z0-9-]{0,13}[a-z0-9])?)\._(tcp|udp)$`)
	hostnamePattern     = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	mdnsInterfaceByName = net.InterfaceByName
	mdnsSystemHostname  = os.Hostname
	wireGuardInterface  = regexp.MustCompile(`^wg(s0|c?[0-9]+)$`)
)

const maxTXTBytes = 1300

type Error struct {
	kind   error
	code   string
	detail string
}

func (e *Error) Error() string {
	return e.kind.Error() + ": " + e.detail
}

func (e *Error) Unwrap() error {
	return e.kind
}

func ErrorCode(err error) string {
	var mdnsErr *Error
	if errors.As(err, &mdnsErr) {
		return mdnsErr.code
	}
	return ""
}

func mdnsError(kind error, code string, format string, args ...any) error {
	return &Error{kind: kind, code: code, detail: fmt.Sprintf(format, args...)}
}

type Service struct {
	DB                *gorm.DB
	mu                sync.Mutex
	responder         dnssd.Responder
	responderFactory  func() (dnssd.Responder, error)
	published         map[string]publishedService
	publishedSettings mdnsModels.MdnsSettings
	cancelFunc        context.CancelFunc
	wg                sync.WaitGroup
	activeState       *mdnsActivationState
	responderExited   atomic.Bool
	lastError         atomic.Pointer[string]

	interfaceReferenceCoordinator *interfaceref.Coordinator
}

type publishedService struct {
	key    string
	handle dnssd.ServiceHandle
}

type preparedService struct {
	identity string
	key      string
	service  dnssd.Service
}

type mdnsActivationState struct {
	enabled  bool
	records  []mdnsInterfaces.MdnsRecordWithManaged
	settings mdnsModels.MdnsSettings
}

func cloneActivationState(state mdnsActivationState) mdnsActivationState {
	cloned := state
	cloned.records = append([]mdnsInterfaces.MdnsRecordWithManaged(nil), state.records...)
	return cloned
}

func NewService(db *gorm.DB) mdnsInterfaces.MdnsServiceInterface {
	return &Service{DB: db}
}

func (s *Service) SetInterfaceReferenceCoordinator(coordinator *interfaceref.Coordinator) {
	s.interfaceReferenceCoordinator = coordinator
}

func (s *Service) lockInterfaceReferencesRead() func() {
	return s.interfaceReferenceCoordinator.ReadLock()
}

func (s *Service) setLastError(err error) {
	text := ""
	if err != nil {
		text = err.Error()
	}
	s.lastError.Store(&text)
}

func (s *Service) lastErrorText() string {
	if text := s.lastError.Load(); text != nil {
		return *text
	}
	return ""
}

func mdnsEnabled(db *gorm.DB) (bool, error) {
	var basic models.BasicSettings
	if err := db.First(&basic).Error; err != nil {
		return false, fmt.Errorf("failed to load basic settings: %w", err)
	}
	for _, svc := range basic.Services {
		if svc == models.Mdns {
			return true, nil
		}
	}
	return false, nil
}

func systemHostname() string {
	host, err := mdnsSystemHostname()
	if err != nil {
		return ""
	}
	label, _, _ := strings.Cut(strings.TrimSpace(host), ".")
	return label
}

func advertisedHostname(settings mdnsModels.MdnsSettings) string {
	if settings.Hostname != "" {
		return settings.Hostname
	}
	return systemHostname()
}

func splitInterfaces(interfaces string) []string {
	var names []string
	for _, name := range strings.Split(interfaces, ",") {
		if name = strings.TrimSpace(name); name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

func missingInterfaces(interfaces string) []string {
	var missing []string
	for _, name := range splitInterfaces(interfaces) {
		if _, err := mdnsInterfaceByName(name); err != nil {
			missing = append(missing, name)
		}
	}
	return missing
}

func (s *Service) Rebuild() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.rebuildLocked()
	s.setLastError(err)
	return err
}

func (s *Service) rebuildLocked() error {
	next, err := s.loadActivationState(s.DB)
	if err != nil {
		return err
	}
	if s.activeState != nil && reflect.DeepEqual(*s.activeState, next) && s.publishedLocked(next) {
		return nil
	}

	changed, err := s.activateStateLocked(next)
	if err != nil {
		if changed && s.activeState != nil {
			_, restoreErr := s.activateStateLocked(cloneActivationState(*s.activeState))
			if restoreErr != nil {
				s.activeState = nil
				return errors.Join(err, fmt.Errorf("failed to restore previous mdns responder: %w", restoreErr))
			}
		}
		return err
	}

	active := cloneActivationState(next)
	s.activeState = &active
	return nil
}

func (s *Service) loadActivationState(db *gorm.DB) (mdnsActivationState, error) {
	enabled, err := mdnsEnabled(db)
	if err != nil {
		return mdnsActivationState{}, err
	}
	if !enabled {
		return mdnsActivationState{}, nil
	}
	settings, err := getSettings(db)
	if err != nil {
		return mdnsActivationState{}, fmt.Errorf("failed to load mdns settings: %w", err)
	}
	return s.activationStateFor(db, settings)
}

func (s *Service) activationStateFor(db *gorm.DB, settings mdnsModels.MdnsSettings) (mdnsActivationState, error) {
	managed, err := s.gatherManagedRecords(db, advertisedHostname(settings))
	if err != nil {
		return mdnsActivationState{}, fmt.Errorf("failed to gather managed records: %w", err)
	}
	user, err := s.userRecords(db)
	if err != nil {
		return mdnsActivationState{}, fmt.Errorf("failed to load user records: %w", err)
	}
	return mdnsActivationState{enabled: true, records: append(managed, user...), settings: settings}, nil
}

func (s *Service) savedHostname(db *gorm.DB) string {
	settings, _ := getSettings(db)
	return advertisedHostname(settings)
}

func (s *Service) activateStateLocked(state mdnsActivationState) (bool, error) {
	if !state.enabled || len(state.records) == 0 {
		return s.unpublishLocked()
	}
	if s.responder != nil && !s.responderExited.Load() &&
		s.publishedSettings.Interfaces == state.settings.Interfaces &&
		s.publishedSettings.Hostname == state.settings.Hostname {
		return s.updatePublishedLocked(state.records, state.settings)
	}
	return s.publishLocked(state.records, state.settings)
}

func (s *Service) gatherManagedRecords(db *gorm.DB, host string) ([]mdnsInterfaces.MdnsRecordWithManaged, error) {
	var records []mdnsInterfaces.MdnsRecordWithManaged
	var basicSettings models.BasicSettings
	if err := db.First(&basicSettings).Error; err != nil {
		return nil, err
	}

	sambaEnabled := false
	for _, service := range basicSettings.Services {
		if service == models.SambaServer {
			sambaEnabled = true
			break
		}
	}
	if !sambaEnabled {
		return records, nil
	}

	var sambaSettings sambaModels.SambaSettings
	if err := db.First(&sambaSettings).Error; err != nil {
		sambaSettings.AppleExtensions = false
	}
	if !sambaSettings.AdvertiseMdns {
		return records, nil
	}

	var shares []sambaModels.SambaShare
	if err := db.Where("enabled = ?", true).Order("name ASC").Find(&shares).Error; err != nil {
		return nil, err
	}

	hasShares := len(shares) > 0

	if hasShares {
		records = append(records, mdnsInterfaces.MdnsRecordWithManaged{
			MdnsRecord: mdnsModels.MdnsRecord{
				Name: host,
				Type: "_smb._tcp",
				Port: 445,
				Txt:  map[string]*string{},
			},
			Managed: true,
			Source:  "samba",
		})
	}

	if hasShares && sambaSettings.AppleExtensions {
		records = append(records, mdnsInterfaces.MdnsRecordWithManaged{
			MdnsRecord: mdnsModels.MdnsRecord{
				Name: host,
				Type: "_device-info._tcp",
				Port: 9,
				Txt:  map[string]*string{"model": txtValue("RackMac")},
			},
			Managed: true,
			Source:  "samba",
		})

		var tmShares []string
		for _, share := range shares {
			if share.TimeMachine {
				tmShares = append(tmShares, share.Name)
			}
		}
		if len(tmShares) > 0 {
			txt := map[string]*string{
				"sys": txtValue("waMa=0,adVF=0x100"),
			}
			for i, name := range tmShares {
				txt[fmt.Sprintf("dk%d", i)] = txtValue(fmt.Sprintf("adVN=%s,adVF=0x82", name))
			}
			records = append(records, mdnsInterfaces.MdnsRecordWithManaged{
				MdnsRecord: mdnsModels.MdnsRecord{
					Name: host,
					Type: "_adisk._tcp",
					Port: 9,
					Txt:  txt,
				},
				Managed: true,
				Source:  "samba",
			})
		}
	}

	return records, nil
}

func (s *Service) userRecords(db *gorm.DB) ([]mdnsInterfaces.MdnsRecordWithManaged, error) {
	var rows []mdnsModels.MdnsRecord
	if err := db.Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]mdnsInterfaces.MdnsRecordWithManaged, len(rows))
	for i, r := range rows {
		out[i] = mdnsInterfaces.MdnsRecordWithManaged{
			MdnsRecord: r,
			Managed:    false,
			Source:     "user",
		}
	}
	return out, nil
}

func txtValue(value string) *string {
	return &value
}

func txtEntries(txt map[string]*string) []string {
	entries := []string{}
	for _, key := range slices.Sorted(maps.Keys(txt)) {
		if value := txt[key]; value != nil {
			entries = append(entries, key+"="+*value)
		} else {
			entries = append(entries, key)
		}
	}
	return entries
}

type responderWithReadiness interface {
	RespondReady(context.Context, chan<- error) error
}

func serviceKey(service dnssd.Service) string {
	var key strings.Builder
	fmt.Fprintf(&key, "%q %q %q %d %q %q", service.Name, service.Type, service.Host, service.Port, service.Ifaces, service.TextEntries)
	return key.String()
}

func buildMdnsServices(
	records []mdnsInterfaces.MdnsRecordWithManaged,
	settings mdnsModels.MdnsSettings,
) ([]preparedService, error) {
	host := advertisedHostname(settings)
	ifaces := splitInterfaces(settings.Interfaces)

	seen := map[string]bool{}
	var prepared []preparedService
	for _, r := range records {
		identity := recordIdentity(r.Name, r.Type)
		if seen[identity] {
			logger.L.Warn().Str("name", r.Name).Str("type", r.Type).Msg("duplicate mdns record, skipping")
			continue
		}
		seen[identity] = true

		recordIfaces := ifaces
		if r.Interfaces != "" {
			recordIfaces = splitInterfaces(r.Interfaces)
		}

		port := r.Port
		if port == 0 {
			port = 9
		}

		service, err := dnssd.NewService(dnssd.Config{
			Name:        r.Name,
			Type:        r.Type,
			Domain:      "local",
			Host:        host,
			Port:        port,
			TextEntries: txtEntries(r.Txt),
			Ifaces:      recordIfaces,
			SkipIface:   wireGuardInterface.MatchString,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to prepare mdns service %q of type %q: %w", r.Name, r.Type, err)
		}
		prepared = append(prepared, preparedService{identity: identity, key: serviceKey(service), service: service})
	}
	if len(prepared) == 0 {
		return nil, fmt.Errorf("no valid mdns records to publish")
	}
	return prepared, nil
}

func (s *Service) publishedLocked(state mdnsActivationState) bool {
	if !state.enabled || len(state.records) == 0 {
		return !s.hasResponderLocked()
	}
	return s.responder != nil && !s.responderExited.Load()
}

func (s *Service) hasResponderLocked() bool {
	return s.responder != nil || s.cancelFunc != nil || len(s.published) > 0
}

func (s *Service) updatePublishedLocked(
	records []mdnsInterfaces.MdnsRecordWithManaged,
	settings mdnsModels.MdnsSettings,
) (bool, error) {
	prepared, err := buildMdnsServices(records, settings)
	if err != nil {
		return false, err
	}
	desired := make(map[string]preparedService, len(prepared))
	for _, next := range prepared {
		desired[next.identity] = next
	}

	changed := false
	for identity, current := range s.published {
		if next, ok := desired[identity]; ok && next.key == current.key {
			continue
		}
		s.responder.Remove(current.handle)
		delete(s.published, identity)
		changed = true
	}
	for _, next := range prepared {
		if _, ok := s.published[next.identity]; ok {
			continue
		}
		handle, err := s.responder.Add(next.service)
		if err != nil {
			return true, fmt.Errorf("failed to add mdns service %q of type %q: %w", next.service.Name, next.service.Type, err)
		}
		s.published[next.identity] = publishedService{key: next.key, handle: handle}
		changed = true
	}
	return changed, nil
}

func (s *Service) publishLocked(
	records []mdnsInterfaces.MdnsRecordWithManaged,
	settings mdnsModels.MdnsSettings,
) (bool, error) {
	prepared, err := buildMdnsServices(records, settings)
	if err != nil {
		return false, err
	}

	hadResponder := s.hasResponderLocked()
	s.stopResponderLocked()

	factory := s.responderFactory
	if factory == nil {
		factory = dnssd.NewResponder
	}
	rp, err := factory()
	if err != nil {
		return hadResponder, fmt.Errorf("failed to create responder: %w", err)
	}

	published := make(map[string]publishedService, len(prepared))
	for _, next := range prepared {
		handle, err := rp.Add(next.service)
		if err != nil {
			rp.Close()
			return hadResponder, fmt.Errorf("failed to add mdns service %q of type %q: %w", next.service.Name, next.service.Type, err)
		}
		published[next.identity] = publishedService{key: next.key, handle: handle}
	}

	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan error, 1)

	s.responderExited.Store(false)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.responderExited.Store(true)
		var respondErr error
		if readyResponder, ok := rp.(responderWithReadiness); ok {
			respondErr = readyResponder.RespondReady(ctx, ready)
		} else {
			ready <- nil
			respondErr = rp.Respond(ctx)
		}
		if respondErr != nil && ctx.Err() == nil {
			s.setLastError(fmt.Errorf("the mdns responder stopped: %w", respondErr))
			logger.L.Warn().Err(respondErr).Msg("mdns responder exited with error")
		}
	}()

	if err := <-ready; err != nil {
		cancel()
		s.wg.Wait()
		rp.Close()
		return hadResponder, fmt.Errorf("failed to start mdns responder: %w", err)
	}

	s.responder = rp
	s.published = published
	s.publishedSettings = settings
	s.cancelFunc = cancel
	return true, nil
}

func (s *Service) unpublishLocked() (bool, error) {
	changed := s.hasResponderLocked()
	s.stopResponderLocked()
	return changed, nil
}

func (s *Service) stopResponderLocked() {
	if s.cancelFunc != nil {
		s.cancelFunc()
		s.cancelFunc = nil
		s.wg.Wait()
	}

	if s.responder != nil {
		s.responder.Close()
		s.responder = nil
	}
	s.published = nil
	s.publishedSettings = mdnsModels.MdnsSettings{}
}

func (s *Service) GetSettings() (mdnsModels.MdnsSettings, error) {
	settings, err := getSettings(s.DB)
	if err != nil {
		return settings, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	settings.SystemHostname = systemHostname()
	settings.Running = s.responder != nil && !s.responderExited.Load()
	if identities := slices.Sorted(maps.Keys(s.published)); settings.Running && len(identities) > 0 {
		settings.AdvertisedHostname = s.published[identities[0]].handle.Service().Host
	}
	settings.Error = s.lastErrorText()
	settings.MissingInterfaces = missingInterfaces(settings.Interfaces)
	return settings, nil
}

func getSettings(db *gorm.DB) (mdnsModels.MdnsSettings, error) {
	var settings mdnsModels.MdnsSettings
	if err := db.First(&settings).Error; err != nil {
		return settings, fmt.Errorf("failed to get mdns settings: %w", err)
	}
	return settings, nil
}

func (s *Service) restoreMutationStateLocked(
	previous mdnsActivationState,
	changed bool,
	primaryErr error,
) error {
	if !changed {
		return primaryErr
	}

	if _, err := s.activateStateLocked(previous); err != nil {
		s.activeState = nil
		restoreErr := fmt.Errorf("failed to restore previous mdns responder: %w", err)
		s.setLastError(restoreErr)
		return errors.Join(primaryErr, restoreErr)
	}

	restored := cloneActivationState(previous)
	s.activeState = &restored
	return primaryErr
}

func (s *Service) applyMutationLocked(
	persistedBefore mdnsActivationState,
	desired *mdnsActivationState,
	persist func(*gorm.DB) error,
) error {
	previousActive := cloneActivationState(persistedBefore)
	if s.activeState != nil {
		previousActive = cloneActivationState(*s.activeState)
	}

	changed, err := s.activateStateLocked(*desired)
	if err != nil {
		return s.restoreMutationStateLocked(previousActive, changed, err)
	}

	if err := s.DB.Transaction(persist); err != nil {
		return s.restoreMutationStateLocked(previousActive, changed, err)
	}

	active := cloneActivationState(*desired)
	s.activeState = &active
	s.setLastError(nil)
	return nil
}

func (s *Service) SetSettings(interfaces, hostname string) error {
	unlockInterfaceReferences := s.lockInterfaceReferencesRead()
	defer unlockInterfaceReferences()

	interfaces = strings.Join(splitInterfaces(interfaces), ",")
	hostname = strings.TrimSpace(hostname)
	if err := validateSettingsInput(interfaces, hostname); err != nil {
		return err
	}
	if err := s.rejectFilteredStandardBridgeInterfaces(interfaces, ErrInvalidSettings); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	settings, err := getSettings(s.DB)
	if err != nil {
		return err
	}
	previous, err := s.loadActivationState(s.DB)
	if err != nil {
		return err
	}

	settings.Interfaces = interfaces
	settings.Hostname = hostname
	desired := previous
	if previous.enabled {
		if desired, err = s.activationStateFor(s.DB, settings); err != nil {
			return err
		}
	}

	return s.applyMutationLocked(previous, &desired, func(tx *gorm.DB) error {
		if err := tx.Save(&settings).Error; err != nil {
			return fmt.Errorf("failed to save mdns settings: %w", err)
		}
		return nil
	})
}

func (s *Service) GetRecords() ([]mdnsInterfaces.MdnsRecordWithManaged, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	managed, err := s.gatherManagedRecords(s.DB, s.savedHostname(s.DB))
	if err != nil {
		return nil, err
	}
	user, err := s.userRecords(s.DB)
	if err != nil {
		return nil, err
	}
	records := append(managed, user...)
	running := s.responder != nil && !s.responderExited.Load()
	reported := make(map[string]struct{})
	for i := range records {
		identity := recordIdentity(records[i].Name, records[i].Type)
		published, isPublished := s.published[identity]
		_, alreadyReported := reported[identity]
		records[i].Active = running && isPublished && !alreadyReported
		if records[i].Active {
			reported[identity] = struct{}{}
			if name := published.handle.Service().Name; name != records[i].Name {
				records[i].AdvertisedName = name
			}
		}
		records[i].MissingInterfaces = missingInterfaces(records[i].Interfaces)
		if !records[i].Managed {
			name, recordType, _ := normalizeRecordInput(records[i].Name, records[i].Type, "")
			records[i].Problem = ErrorCode(validateRecordFields(name, recordType, records[i].Port, records[i].Txt))
		}
	}
	return records, nil
}

func recordIdentity(name, recordType string) string {
	return strings.ToLower(name) + "\x00" + strings.ToLower(recordType)
}

func (s *Service) ensureRecordIdentityAvailable(db *gorm.DB, excludeID uint, name, recordType string) error {
	query := db.Model(&mdnsModels.MdnsRecord{}).
		Where("LOWER(name) = LOWER(?) AND LOWER(type) = LOWER(?)", name, recordType)
	if excludeID != 0 {
		query = query.Where("id <> ?", excludeID)
	}

	var count int64
	if err := query.Count(&count).Error; err != nil {
		return fmt.Errorf("failed to check mdns record identity: %w", err)
	}
	if count > 0 {
		return mdnsError(ErrRecordConflict, "mdns_record_conflict", "name %q and type %q already exist", name, recordType)
	}

	managed, err := s.gatherManagedRecords(db, s.savedHostname(db))
	if err != nil {
		return fmt.Errorf("failed to check managed mdns record identities: %w", err)
	}
	for _, record := range managed {
		if recordIdentity(record.Name, record.Type) == recordIdentity(name, recordType) {
			return mdnsError(ErrRecordConflict, "mdns_record_managed_conflict", "name %q and type %q are managed by %s", name, recordType, record.Source)
		}
	}

	return nil
}

func normalizeRecordInput(name, recordType, interfaces string) (string, string, string) {
	return strings.TrimSpace(name),
		strings.ToLower(strings.TrimSpace(recordType)),
		strings.Join(splitInterfaces(interfaces), ",")
}

func (s *Service) CreateRecord(name, recordType string, port int, txt map[string]*string, interfaces string) (mdnsModels.MdnsRecord, error) {
	unlockInterfaceReferences := s.lockInterfaceReferencesRead()
	defer unlockInterfaceReferences()

	name, recordType, interfaces = normalizeRecordInput(name, recordType, interfaces)
	if err := validateRecordInput(name, recordType, port, txt, interfaces); err != nil {
		return mdnsModels.MdnsRecord{}, err
	}
	if err := s.rejectFilteredStandardBridgeInterfaces(interfaces, ErrInvalidRecord); err != nil {
		return mdnsModels.MdnsRecord{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureRecordIdentityAvailable(s.DB, 0, name, recordType); err != nil {
		return mdnsModels.MdnsRecord{}, err
	}
	previous, err := s.loadActivationState(s.DB)
	if err != nil {
		return mdnsModels.MdnsRecord{}, err
	}

	record := mdnsModels.MdnsRecord{
		Name:       name,
		Type:       recordType,
		Port:       port,
		Txt:        txt,
		Interfaces: interfaces,
	}
	desired := cloneActivationState(previous)
	if desired.enabled {
		desired.records = append(desired.records, mdnsInterfaces.MdnsRecordWithManaged{
			MdnsRecord: record,
			Managed:    false,
			Source:     "user",
		})
	}

	if err := s.applyMutationLocked(previous, &desired, func(tx *gorm.DB) error {
		if err := tx.Create(&record).Error; err != nil {
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return mdnsError(ErrRecordConflict, "mdns_record_conflict", "name %q and type %q already exist", name, recordType)
			}
			return fmt.Errorf("failed to create mdns record: %w", err)
		}
		if desired.enabled {
			desired.records[len(desired.records)-1].MdnsRecord = record
		}
		return nil
	}); err != nil {
		return mdnsModels.MdnsRecord{}, err
	}
	return record, nil
}

func (s *Service) UpdateRecord(id uint, name, recordType string, port int, txt map[string]*string, interfaces string) error {
	unlockInterfaceReferences := s.lockInterfaceReferencesRead()
	defer unlockInterfaceReferences()

	name, recordType, interfaces = normalizeRecordInput(name, recordType, interfaces)
	if err := validateRecordInput(name, recordType, port, txt, interfaces); err != nil {
		return err
	}
	if err := s.rejectFilteredStandardBridgeInterfaces(interfaces, ErrInvalidRecord); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var record mdnsModels.MdnsRecord
	if err := s.DB.First(&record, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return mdnsError(ErrRecordNotFound, "mdns_record_not_found", "id %d", id)
		}
		return fmt.Errorf("failed to get mdns record %d: %w", id, err)
	}
	if err := s.ensureRecordIdentityAvailable(s.DB, id, name, recordType); err != nil {
		return err
	}
	previous, err := s.loadActivationState(s.DB)
	if err != nil {
		return err
	}

	record.Name = name
	record.Type = recordType
	record.Port = port
	record.Txt = txt
	record.Interfaces = interfaces

	desired := cloneActivationState(previous)
	if desired.enabled {
		found := false
		for i := range desired.records {
			if !desired.records[i].Managed && desired.records[i].ID == id {
				desired.records[i].MdnsRecord = record
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("failed to prepare mdns record %d update: record missing from activation state", id)
		}
	}

	return s.applyMutationLocked(previous, &desired, func(tx *gorm.DB) error {
		if err := tx.Save(&record).Error; err != nil {
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return mdnsError(ErrRecordConflict, "mdns_record_conflict", "name %q and type %q already exist", name, recordType)
			}
			return fmt.Errorf("failed to update mdns record: %w", err)
		}
		if desired.enabled {
			for i := range desired.records {
				if !desired.records[i].Managed && desired.records[i].ID == id {
					desired.records[i].MdnsRecord = record
					break
				}
			}
		}
		return nil
	})
}

func (s *Service) DeleteRecord(id uint) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var record mdnsModels.MdnsRecord
	if err := s.DB.First(&record, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return mdnsError(ErrRecordNotFound, "mdns_record_not_found", "id %d", id)
		}
		return fmt.Errorf("failed to get mdns record %d: %w", id, err)
	}
	previous, err := s.loadActivationState(s.DB)
	if err != nil {
		return err
	}

	desired := cloneActivationState(previous)
	if desired.enabled {
		filtered := desired.records[:0]
		found := false
		for _, activeRecord := range desired.records {
			if !activeRecord.Managed && activeRecord.ID == id {
				found = true
				continue
			}
			filtered = append(filtered, activeRecord)
		}
		if !found {
			return fmt.Errorf("failed to prepare mdns record %d deletion: record missing from activation state", id)
		}
		desired.records = filtered
	}

	return s.applyMutationLocked(previous, &desired, func(tx *gorm.DB) error {
		result := tx.Delete(&record)
		if result.Error != nil {
			return fmt.Errorf("failed to delete mdns record: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			return mdnsError(ErrRecordNotFound, "mdns_record_not_found", "id %d", id)
		}
		return nil
	})
}

func validServiceType(recordType string) bool {
	match := serviceTypePattern.FindStringSubmatch(recordType)
	return match != nil && !strings.Contains(match[1], "--") && strings.ContainsFunc(match[1], unicode.IsLetter)
}

func validateRecordInput(name, recordType string, port int, txt map[string]*string, interfaces string) error {
	if err := validateRecordFields(name, recordType, port, txt); err != nil {
		return err
	}
	return validateInterfaces(interfaces, ErrInvalidRecord)
}

func validateRecordFields(name, recordType string, port int, txt map[string]*string) error {
	if name == "" {
		return mdnsError(ErrInvalidRecord, "mdns_record_name_required", "name is required")
	}
	if !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return mdnsError(ErrInvalidRecord, "mdns_record_name_invalid", "name must be UTF-8 text without control characters")
	}
	if len(name) > 63 {
		return mdnsError(ErrInvalidRecord, "mdns_record_name_too_long", "name must be at most 63 bytes")
	}
	if !validServiceType(recordType) {
		return mdnsError(ErrInvalidRecord, "mdns_record_type_invalid", "invalid record type %q: must look like _name._tcp or _name._udp", recordType)
	}
	if port < 1 || port > 65535 {
		return mdnsError(ErrInvalidRecord, "mdns_record_port_invalid", "port must be between 1 and 65535")
	}

	keys := make(map[string]bool, len(txt))
	total := 0
	for _, key := range slices.Sorted(maps.Keys(txt)) {
		if key == "" || strings.ContainsFunc(key, func(r rune) bool { return r < 0x20 || r > 0x7e || r == '=' }) {
			return mdnsError(ErrInvalidRecord, "mdns_record_txt_key_invalid", "TXT key %q must be printable ASCII without '='", key)
		}
		lower := strings.ToLower(key)
		if keys[lower] {
			return mdnsError(ErrInvalidRecord, "mdns_record_txt_key_duplicate", "TXT key %q appears more than once", key)
		}
		keys[lower] = true
		entry := len(key)
		if value := txt[key]; value != nil {
			entry += 1 + len(*value)
		}
		if entry > 255 {
			return mdnsError(ErrInvalidRecord, "mdns_record_txt_entry_too_long", "TXT entry %q exceeds 255 bytes", key)
		}
		total += 1 + entry
	}
	if total > maxTXTBytes {
		return mdnsError(ErrInvalidRecord, "mdns_record_txt_too_long", "TXT entries exceed %d bytes in total", maxTXTBytes)
	}
	return nil
}

func validateSettingsInput(interfaces, hostname string) error {
	if err := validateInterfaces(interfaces, ErrInvalidSettings); err != nil {
		return err
	}
	if hostname != "" && !hostnamePattern.MatchString(hostname) {
		return mdnsError(ErrInvalidSettings, "mdns_hostname_invalid", "hostname must be one label of letters, digits and hyphens")
	}
	return nil
}

func validateInterfaces(interfaces string, kind error) error {
	for _, name := range splitInterfaces(interfaces) {
		if _, err := mdnsInterfaceByName(name); err != nil {
			return mdnsError(kind, "mdns_interface_not_found", "network interface %q does not exist", name)
		}
	}
	return nil
}

func (s *Service) rejectFilteredStandardBridgeInterfaces(interfaces string, invalidKind error) error {
	err := interfaceref.RejectFilteredStandardBridgeInterfaces(s.DB, splitInterfaces(interfaces)...)
	if errors.Is(err, interfaceref.ErrFilteredStandardSwitchL2Only) {
		return mdnsError(
			invalidKind,
			"mdns_interface_layer2_only",
			"a VLAN-filtered Standard Switch base is layer 2 only; select its Host VLAN interface",
		)
	}
	if err != nil {
		return fmt.Errorf("failed to validate mDNS network interfaces: %w", err)
	}
	return nil
}
