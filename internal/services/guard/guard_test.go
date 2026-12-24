// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package guard

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/config"
	"github.com/alchemillahq/sylve/internal/db/models"
	guardModels "github.com/alchemillahq/sylve/internal/db/models/guard"
	"github.com/alchemillahq/sylve/internal/testutil"
	"gorm.io/gorm"
)

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type pfRecorder struct {
	mu     sync.Mutex
	calls  []string
	inputs map[string]string
	fail   error
}

func (r *pfRecorder) run(input string, args ...string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	call := strings.Join(args, " ")
	r.calls = append(r.calls, call)
	r.inputs[call] = input
	return "", r.fail
}

func (r *pfRecorder) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	calls := r.calls
	r.calls = nil
	return calls
}

func (r *pfRecorder) input(call string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.inputs[call]
}

func (r *pfRecorder) setFailure(err error) {
	r.mu.Lock()
	r.fail = err
	r.mu.Unlock()
}

type guardFixture struct {
	svc   *Service
	db    *gorm.DB
	pf    *pfRecorder
	clock *testClock
}

func newGuardFixture(t *testing.T, services ...models.AvailableService) *guardFixture {
	t.Helper()
	db := testutil.NewSQLiteTestDB(t,
		&models.BasicSettings{},
		&guardModels.GuardSettings{},
		&guardModels.GuardProtection{},
		&guardModels.GuardBan{},
	)
	if err := db.Create(&models.BasicSettings{Services: services}).Error; err != nil {
		t.Fatal(err)
	}

	pf := &pfRecorder{inputs: map[string]string{}}
	previousPF, previousSSHD, previousPorts, previousHost, previousLog := runPFCommand, sshdConfigDump, sylvePorts, hostAddresses, authLogPath
	runPFCommand = pf.run
	sshdConfigDump = func() (string, error) { return "port 22\n", nil }
	sylvePorts = func() []int { return []int{8181, 8182} }
	hostAddresses = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("192.0.2.1"), Mask: net.CIDRMask(24, 32)}}, nil
	}
	authLogPath = filepath.Join(t.TempDir(), "auth.log")

	clock := &testClock{now: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)}
	svc := NewService(db)
	svc.now = clock.Now
	t.Cleanup(func() {
		svc.mu.Lock()
		svc.stopLocked(false)
		svc.mu.Unlock()
		runPFCommand, sshdConfigDump, sylvePorts, hostAddresses, authLogPath = previousPF, previousSSHD, previousPorts, previousHost, previousLog
	})
	return &guardFixture{svc: svc, db: db, pf: pf, clock: clock}
}

func (f *guardFixture) setServices(t *testing.T, services ...models.AvailableService) {
	t.Helper()
	var basic models.BasicSettings
	if err := f.db.First(&basic).Error; err != nil {
		t.Fatal(err)
	}
	basic.Services = services
	if err := f.db.Save(&basic).Error; err != nil {
		t.Fatal(err)
	}
}

func (f *guardFixture) fail(t *testing.T, protection, address string, times int) {
	t.Helper()
	addr := netip.MustParseAddr(address)
	f.svc.mu.Lock()
	defer f.svc.mu.Unlock()
	for range times {
		if err := f.svc.handleFailureLocked(failure{protection: protection, addr: addr, reason: "password_mismatch", at: f.clock.Now()}); err != nil {
			t.Fatal(err)
		}
	}
}

func (f *guardFixture) bans(t *testing.T) []guardModels.GuardBan {
	t.Helper()
	bans, err := f.svc.ListBans()
	if err != nil {
		t.Fatal(err)
	}
	return bans
}

func TestGuardBansAfterTooManyFailures(t *testing.T) {
	f := newGuardFixture(t, models.Guard, models.Firewall)
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	loadRules := "-a sylve-guard -f -"
	if calls := f.pf.take(); !slices.Contains(calls, loadRules) {
		t.Fatalf("expected the anchor rules to load, got %v", calls)
	}
	if rules := f.pf.input(loadRules); !strings.Contains(rules, "block drop in quick proto tcp from <guard_sylve> to any port { 8181 8182 }") {
		t.Fatalf("unexpected rules:\n%s", rules)
	}

	f.fail(t, guardModels.ProtectionSylve, "203.0.113.7", 4)
	if bans := f.bans(t); len(bans) != 0 {
		t.Fatalf("banned too early: %+v", bans)
	}
	f.pf.take()

	f.fail(t, guardModels.ProtectionSylve, "203.0.113.7", 1)
	bans := f.bans(t)
	if len(bans) != 1 || bans[0].Address != "203.0.113.7" || bans[0].Failures != 5 || bans[0].Offences != 1 ||
		bans[0].ExpiresAt == nil || !bans[0].ExpiresAt.Equal(f.clock.Now().Add(time.Hour)) {
		t.Fatalf("unexpected bans: %+v", bans)
	}
	calls := f.pf.take()
	replace := "-a sylve-guard -t guard_sylve -T replace -f -"
	if !slices.Contains(calls, replace) || f.pf.input(replace) != "203.0.113.7\n" || !slices.Contains(calls, "-k 203.0.113.7") {
		t.Fatalf("expected the table update and the state kill, got %v", calls)
	}
	if remaining, banned := f.svc.SignInBlocked("203.0.113.7"); !banned || remaining != time.Hour {
		t.Fatalf("expected the sign-in to be refused for an hour, got %v %v", remaining, banned)
	}
	if _, banned := f.svc.SignInBlocked("203.0.113.8"); banned {
		t.Fatal("another address was refused")
	}
}

func TestGuardOnlyCountsFailuresInsideTheWindow(t *testing.T) {
	f := newGuardFixture(t, models.Guard)
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	f.fail(t, guardModels.ProtectionSylve, "203.0.113.7", 4)
	f.clock.Advance(11 * time.Minute)
	f.fail(t, guardModels.ProtectionSylve, "203.0.113.7", 4)
	if bans := f.bans(t); len(bans) != 0 {
		t.Fatalf("failures outside the window counted: %+v", bans)
	}
	f.fail(t, guardModels.ProtectionSylve, "203.0.113.7", 1)
	if bans := f.bans(t); len(bans) != 1 {
		t.Fatalf("expected a ban, got %+v", bans)
	}
}

func TestGuardDoublesRepeatBansUpToTheLimit(t *testing.T) {
	f := newGuardFixture(t, models.Guard)
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	var got []time.Duration
	for range 10 {
		f.fail(t, guardModels.ProtectionSylve, "203.0.113.7", 5)
		bans := f.bans(t)
		if len(bans) != 1 {
			t.Fatalf("expected one ban, got %+v", bans)
		}
		got = append(got, bans[0].ExpiresAt.Sub(bans[0].BannedAt))
		f.clock.Advance(got[len(got)-1] + time.Minute)
		f.svc.mu.Lock()
		f.svc.sweepLocked()
		f.svc.mu.Unlock()
		if _, banned := f.svc.SignInBlocked("203.0.113.7"); banned {
			t.Fatal("the ban outlived its expiry")
		}
	}
	want := []time.Duration{1, 2, 4, 8, 16, 32, 64, 128, 168, 168}
	for i := range want {
		want[i] *= time.Hour
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestGuardForgetsOffencesAfterAMonth(t *testing.T) {
	f := newGuardFixture(t, models.Guard)
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	f.fail(t, guardModels.ProtectionSylve, "203.0.113.7", 5)
	f.clock.Advance(time.Hour + offenceMemory + time.Minute)
	f.svc.mu.Lock()
	f.svc.sweepLocked()
	f.svc.mu.Unlock()
	var count int64
	f.db.Model(&guardModels.GuardBan{}).Count(&count)
	if count != 0 {
		t.Fatalf("expected the old ban to be pruned, %d left", count)
	}
	f.fail(t, guardModels.ProtectionSylve, "203.0.113.7", 5)
	if bans := f.bans(t); len(bans) != 1 || bans[0].Offences != 1 {
		t.Fatalf("expected a first offence, got %+v", bans)
	}
}

func TestGuardNeverBansExemptAddresses(t *testing.T) {
	f := newGuardFixture(t, models.Guard)
	if err := f.svc.SetSettings([]string{"198.51.100.0/24"}, 64); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"127.0.0.1", "::1", "192.0.2.1", "198.51.100.20"} {
		f.fail(t, guardModels.ProtectionSylve, address, 10)
	}
	if bans := f.bans(t); len(bans) != 0 {
		t.Fatalf("an exempt address was banned: %+v", bans)
	}
}

func TestGuardGroupsIPv6FailuresByPrefix(t *testing.T) {
	f := newGuardFixture(t, models.Guard)
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		f.fail(t, guardModels.ProtectionSylve, netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 0, 1, 0, 2, 15: byte(i + 1)}).String(), 1)
	}
	if bans := f.bans(t); len(bans) != 1 || bans[0].Address != "2001:db8:1:2::/64" {
		t.Fatalf("expected the /64 to be banned, got %+v", bans)
	}
	if _, banned := f.svc.SignInBlocked("2001:db8:1:2::ffff"); !banned {
		t.Fatal("another address in the banned /64 got through")
	}
	if _, banned := f.svc.SignInBlocked("2001:db8:1:3::1"); banned {
		t.Fatal("an address outside the banned /64 was refused")
	}
}

func TestGuardCountsOnlyWrongCredentials(t *testing.T) {
	f := newGuardFixture(t, models.Guard)
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		f.svc.ReportLoginFailure("203.0.113.7", "account_locked")
		f.svc.ReportLoginFailure("203.0.113.7", "rate_limited")
		f.svc.ReportLoginFailure("", "password_mismatch")
	}
	for _, reason := range []string{"user_not_found", "password_mismatch", "credentials_rejected", "password_mismatch", "user_not_found"} {
		f.svc.ReportLoginFailure("203.0.113.9", reason)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, banned := f.svc.SignInBlocked("203.0.113.9"); banned {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("wrong credentials were never banned")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, banned := f.svc.SignInBlocked("203.0.113.7"); banned {
		t.Fatal("refusals after the password check were counted")
	}
}

func TestGuardManualBans(t *testing.T) {
	f := newGuardFixture(t, models.Guard, models.Firewall)
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	sshOff := ProtectionInput{MaxFailures: 5, FindTime: 600, BanTime: 3600, MaxBanTime: 3600, Scope: guardModels.ScopePorts}
	if err := f.svc.UpdateProtection(guardModels.ProtectionSSH, sshOff); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		protection, address string
		duration            int
		code                string
	}{
		{guardModels.ProtectionSylve, "not an address", 0, "guard_address_invalid"},
		{guardModels.ProtectionSylve, "203.0.113.7", -1, "guard_duration_invalid"},
		{"telnet", "203.0.113.7", 0, "guard_protection_not_found"},
		{guardModels.ProtectionSSH, "203.0.113.7", 0, "guard_protection_disabled"},
		{guardModels.ProtectionSylve, "0.0.0.0/0", 0, "guard_address_loopback"},
		{guardModels.ProtectionSylve, "192.0.2.0/24", 0, "guard_address_this_node"},
	} {
		if _, err := f.svc.CreateBan(test.protection, test.address, test.duration); ErrorCode(err) != test.code {
			t.Errorf("%s %s: got %v, want %s", test.protection, test.address, err, test.code)
		}
	}

	ban, err := f.svc.CreateBan(guardModels.ProtectionSylve, "198.51.100.7/24", 0)
	if err != nil {
		t.Fatal(err)
	}
	if ban.Address != "198.51.100.0/24" || !ban.Manual || ban.ExpiresAt != nil || ban.Reason != "manual" {
		t.Fatalf("unexpected ban: %+v", ban)
	}
	if !slices.Contains(f.pf.take(), "-k 198.51.100.0/24") {
		t.Fatal("expected the network's states to be killed")
	}
	if remaining, banned := f.svc.SignInBlocked("198.51.100.200"); !banned || remaining != 0 {
		t.Fatalf("expected a ban until removed, got %v %v", remaining, banned)
	}

	if err := f.svc.DeleteBan(ban.ID); err != nil {
		t.Fatal(err)
	}
	if _, banned := f.svc.SignInBlocked("198.51.100.200"); banned {
		t.Fatal("the removed ban still applies")
	}
	if err := f.svc.DeleteBan(ban.ID); ErrorCode(err) != "guard_ban_not_found" {
		t.Fatalf("expected guard_ban_not_found, got %v", err)
	}
}

func TestGuardUnbanAddressLiftsEveryBanCoveringIt(t *testing.T) {
	f := newGuardFixture(t, models.Guard)
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	f.fail(t, guardModels.ProtectionSylve, "2001:db8:1:2::9", 5)
	if _, err := f.svc.CreateBan(guardModels.ProtectionSylve, "2001:db8::/32", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateBan(guardModels.ProtectionSylve, "203.0.113.7", 0); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.UnbanAddress("not an address"); ErrorCode(err) != "guard_address_invalid" {
		t.Fatalf("got %v", err)
	}
	lifted, err := f.svc.UnbanAddress("2001:db8:1:2::1")
	if err != nil || lifted != 2 {
		t.Fatalf("expected both bans covering the address to be lifted, got %d %v", lifted, err)
	}
	if _, banned := f.svc.SignInBlocked("2001:db8:1:2::1"); banned {
		t.Fatal("the address is still refused")
	}
	if bans := f.bans(t); len(bans) != 1 || bans[0].Address != "203.0.113.7" {
		t.Fatalf("an unrelated ban was lifted: %+v", bans)
	}
}

func TestGuardOffLiftsBansAndOnRestoresThem(t *testing.T) {
	f := newGuardFixture(t, models.Guard, models.Firewall)
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	f.fail(t, guardModels.ProtectionSylve, "203.0.113.7", 5)
	f.pf.take()

	f.setServices(t, models.Firewall)
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	if calls := f.pf.take(); !slices.Equal(calls, []string{"-a sylve-guard -F all"}) {
		t.Fatalf("expected the anchor to be flushed, got %v", calls)
	}
	if _, banned := f.svc.SignInBlocked("203.0.113.7"); banned {
		t.Fatal("a ban applied while Guard was off")
	}
	f.svc.ReportLoginFailure("203.0.113.8", "password_mismatch")

	f.setServices(t, models.Guard, models.Firewall)
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	if _, banned := f.svc.SignInBlocked("203.0.113.7"); !banned {
		t.Fatal("the unexpired ban didn't come back")
	}
}

func TestGuardLeavesPFAloneWithoutTheFirewall(t *testing.T) {
	f := newGuardFixture(t, models.Guard)
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	f.fail(t, guardModels.ProtectionSylve, "203.0.113.7", 5)
	if calls := f.pf.take(); len(calls) != 0 {
		t.Fatalf("PF was touched without the firewall: %v", calls)
	}
	if _, banned := f.svc.SignInBlocked("203.0.113.7"); !banned {
		t.Fatal("the sign-in ban isn't enforced")
	}
}

func TestGuardProtectsSSHByDefault(t *testing.T) {
	f := newGuardFixture(t, models.Guard, models.Firewall)
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	protections, err := f.svc.ListProtections()
	if err != nil {
		t.Fatal(err)
	}
	if ssh := protections[1]; ssh.Name != guardModels.ProtectionSSH || !ssh.Enabled || !slices.Equal(ssh.Ports, []int{22}) {
		t.Fatalf("expected SSH protection on port 22, got %+v", ssh)
	}
	if rules := f.pf.input("-a sylve-guard -f -"); !strings.Contains(rules, "block drop in quick proto tcp from <guard_ssh> to any port 22\n") {
		t.Fatalf("expected an SSH rule:\n%s", rules)
	}

	deadline := time.Now().Add(5 * time.Second)
	for f.svc.authLogStateText() != authLogMissing {
		if time.Now().After(deadline) {
			t.Fatal("Guard never started following the log")
		}
		time.Sleep(5 * time.Millisecond)
	}
	line := "Dec 18 12:00:00 zeus sshd-session[1]: Failed password for root from 203.0.113.7 port 4022 ssh2\n"
	file, err := os.OpenFile(authLogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(strings.Repeat(line, 5)); err != nil {
		t.Fatal(err)
	}

	deadline = time.Now().Add(5 * time.Second)
	for {
		bans := f.bans(t)
		if len(bans) == 1 && bans[0].Protection == guardModels.ProtectionSSH && bans[0].Reason == "failed_password" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("five failed SSH logins weren't banned: %+v", bans)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, banned := f.svc.SignInBlocked("203.0.113.7"); banned {
		t.Fatal("an SSH ban refused a Sylve sign-in")
	}
}

func TestGuardValidatesProtections(t *testing.T) {
	f := newGuardFixture(t, models.Guard)
	valid := ProtectionInput{Enabled: true, MaxFailures: 5, FindTime: 600, BanTime: 3600, Escalate: true, MaxBanTime: 7200, Scope: guardModels.ScopePorts}
	for _, test := range []struct {
		change func(*ProtectionInput)
		code   string
	}{
		{func(p *ProtectionInput) { p.MaxFailures = 0 }, "guard_max_failures_invalid"},
		{func(p *ProtectionInput) { p.FindTime = 30 }, "guard_find_time_invalid"},
		{func(p *ProtectionInput) { p.BanTime = maxBanSeconds + 1 }, "guard_ban_time_invalid"},
		{func(p *ProtectionInput) { p.MaxBanTime = 60 }, "guard_max_ban_time_invalid"},
		{func(p *ProtectionInput) { p.Scope = "everything" }, "guard_scope_invalid"},
	} {
		input := valid
		test.change(&input)
		if err := f.svc.UpdateProtection(guardModels.ProtectionSylve, input); ErrorCode(err) != test.code {
			t.Errorf("got %v, want %s", err, test.code)
		}
	}
	if err := f.svc.UpdateProtection("telnet", valid); ErrorCode(err) != "guard_protection_not_found" {
		t.Fatalf("got %v", err)
	}
	if err := f.svc.UpdateProtection(guardModels.ProtectionSylve, valid); err != nil {
		t.Fatal(err)
	}
}

func TestGuardValidatesSettings(t *testing.T) {
	f := newGuardFixture(t, models.Guard)
	if err := f.svc.SetSettings([]string{"192.0.2.0/33"}, 64); ErrorCode(err) != "guard_never_ban_invalid" {
		t.Fatalf("got %v", err)
	}
	if err := f.svc.SetSettings(nil, 16); ErrorCode(err) != "guard_ipv6_prefix_invalid" {
		t.Fatalf("got %v", err)
	}
	if err := f.svc.SetSettings([]string{" 192.0.2.9/24 ", "2001:db8::1", "", "192.0.2.0/24"}, 56); err != nil {
		t.Fatal(err)
	}
	settings, err := f.svc.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(settings.NeverBan, []string{"192.0.2.0/24", "2001:db8::1"}) || settings.IPv6Prefix != 56 {
		t.Fatalf("unexpected settings: %+v", settings)
	}
}

func TestGuardRecordsFirewallFailuresAndRetries(t *testing.T) {
	f := newGuardFixture(t, models.Guard, models.Firewall)
	f.pf.setFailure(errors.New("pfctl: /dev/pf: Operation not supported by device"))
	if err := f.svc.Rebuild(); err != nil {
		t.Fatalf("a firewall failure shouldn't stop Guard from turning on: %v", err)
	}
	settings, err := f.svc.GetSettings()
	if err != nil || !settings.Running || !strings.Contains(settings.Error, "couldn't be applied to the firewall") {
		t.Fatalf("expected the failure in the status, got %+v %v", settings, err)
	}

	f.pf.setFailure(nil)
	f.pf.take()
	f.svc.mu.Lock()
	f.svc.sweepLocked()
	f.svc.mu.Unlock()
	if calls := f.pf.take(); !slices.Contains(calls, "-a sylve-guard -f -") {
		t.Fatalf("expected the sweep to retry, got %v", calls)
	}
	if settings, _ := f.svc.GetSettings(); settings.Error != "" {
		t.Fatalf("expected the error to clear, got %q", settings.Error)
	}
}

func TestRenderPFRules(t *testing.T) {
	rules := renderPFRules([]pfProtection{
		{name: guardModels.ProtectionSylve, scope: guardModels.ScopePorts, ports: []int{8181}},
		{name: guardModels.ProtectionSSH, scope: guardModels.ScopeAll, ports: []int{22}},
	})
	want := "# Managed by Sylve Guard\n" +
		"table <guard_sylve> persist\n" +
		"table <guard_ssh> persist\n" +
		"table <guard_ssh_ports> persist\n" +
		"block drop in quick proto tcp from <guard_sylve> to any port 8181\n" +
		"block drop in quick from <guard_ssh> to any\n" +
		"block drop in quick proto tcp from <guard_ssh_ports> to any port 22\n"
	if rules != want {
		t.Fatalf("got:\n%s\nwant:\n%s", rules, want)
	}
}

func withTrustedProxies(t *testing.T, proxies ...string) {
	t.Helper()
	previous := config.ParsedConfig
	config.ParsedConfig = &internal.SylveConfig{TrustedProxies: proxies}
	t.Cleanup(func() { config.ParsedConfig = previous })
}

func TestGuardBansTrustedProxiesFromSSHPortsOnly(t *testing.T) {
	withTrustedProxies(t, "198.51.100.0/24")
	f := newGuardFixture(t, models.Guard, models.Firewall)
	if err := f.svc.Rebuild(); err != nil {
		t.Fatal(err)
	}
	ssh := ProtectionInput{Enabled: true, MaxFailures: 3, FindTime: 600, BanTime: 3600, MaxBanTime: 3600, Scope: guardModels.ScopeAll}
	if err := f.svc.UpdateProtection(guardModels.ProtectionSSH, ssh); err != nil {
		t.Fatal(err)
	}

	f.fail(t, guardModels.ProtectionSylve, "198.51.100.7", 10)
	if bans := f.bans(t); len(bans) != 0 {
		t.Fatalf("a trusted proxy was banned from Sylve sign-ins: %+v", bans)
	}
	_, err := f.svc.CreateBan(guardModels.ProtectionSylve, "198.51.100.7", 0)
	if ErrorCode(err) != "guard_address_trusted_proxy" || ErrorMatch(err) != "198.51.100.0/24" {
		t.Fatalf("expected the trusted proxy to be named, got %v (match %q)", err, ErrorMatch(err))
	}

	f.pf.take()
	f.fail(t, guardModels.ProtectionSSH, "198.51.100.7", 3)
	f.fail(t, guardModels.ProtectionSSH, "203.0.113.9", 3)
	calls := f.pf.take()
	if f.pf.input("-a sylve-guard -t guard_ssh_ports -T replace -f -") != "198.51.100.7\n" ||
		f.pf.input("-a sylve-guard -t guard_ssh -T replace -f -") != "203.0.113.9\n" {
		t.Fatalf("expected the proxy in the ports-only table and the other address in the main one, got %v", calls)
	}
	if slices.Contains(calls, "-k 198.51.100.7") || !slices.Contains(calls, "-k 203.0.113.9") {
		t.Fatalf("a trusted proxy's connections must be kept, the other address's dropped: %v", calls)
	}
}

func TestGuardReportsBroadTrustedProxies(t *testing.T) {
	withTrustedProxies(t, "0.0.0.0/0", "10.0.0.0/16", "2001:db8::/16", "192.0.2.10")
	f := newGuardFixture(t, models.Guard)
	settings, err := f.svc.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(settings.BroadTrustedProxies, []string{"0.0.0.0/0", "2001:db8::/16"}) {
		t.Fatalf("got %v", settings.BroadTrustedProxies)
	}
}
