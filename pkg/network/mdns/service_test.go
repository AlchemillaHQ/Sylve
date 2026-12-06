// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package dnssd

import (
	"bytes"
	"net"
	"reflect"
	"slices"
	"testing"

	"github.com/miekg/dns"
)

func TestNewServiceKeepsTheNameAsGiven(t *testing.T) {
	for _, name := range []string{"Office (2)", "Printer ()", "Café"} {
		srv, err := NewService(Config{Name: name, Type: "_ipp._tcp", Port: 631})
		if err != nil || srv.Name != name {
			t.Fatalf("NewService(%q) = %q, %v", name, srv.Name, err)
		}
	}
	if is, want := escapeLabel("Café (2)"), `Caf\195\169\ \(2\)`; is != want {
		t.Fatalf("escapeLabel = %q, want %q", is, want)
	}
	if is, want := unescapeLabel(escapeLabel(`Café (2). \x`)), `Café (2). \x`; is != want {
		t.Fatalf("unescapeLabel = %q, want %q", is, want)
	}
}

func TestTXTKeepsBackslashes(t *testing.T) {
	srv, err := NewService(Config{Name: "Share", Type: "_smb._tcp", Port: 445, Text: map[string]string{"path": `C:\share`}})
	if err != nil {
		t.Fatal(err)
	}
	msg := new(dns.Msg)
	msg.Answer = []dns.RR{TXT(srv)}
	packed, err := msg.Pack()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(packed, []byte(`path=C:\share`)) {
		t.Fatalf("packed TXT lost its backslash: %q", packed)
	}
}

func TestParseServiceInstanceName(t *testing.T) {
	instance, service, domain := parseServiceInstanceName("Test._hap._tcp.local.")

	if is, want := instance, "Test"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := service, "_hap._tcp"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := domain, "local"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}
}

func TestParseEscapedServiceInstanceName(t *testing.T) {
	instance, service, domain := parseServiceInstanceName("Home\\ Printer\\ v1\\.0._hap._tcp.local.")

	if is, want := instance, "Home Printer v1.0"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := service, "_hap._tcp"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := domain, "local"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}
}

func TestParseHostname(t *testing.T) {
	tests := []struct {
		Hostname string
		Name     string
		Domain   string
	}{
		{"Computer.local.", "Computer", "local"},
		{"Computer.local", "Computer", "local"},
		{"Computer.", "Computer", ""},
		{"Computer", "Computer", ""},
		{"192.168.0.1.local", "192.168.0.1", "local"},
	}
	for _, test := range tests {
		name, domain := parseHostname(test.Hostname)
		if name != test.Name {
			t.Fatalf("%s != %s", name, test.Name)
		}

		if domain != test.Domain {
			t.Fatalf("%s != %s", domain, test.Domain)
		}
	}
}

func TestNewServiceWithMinimalConfig(t *testing.T) {
	cfg := Config{
		Name: "Test",
		Type: "_asdf._tcp",
		Port: 1234,
	}

	sv, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}

	if len(sv.Host) == 0 {
		t.Fatal("Expected hostname")
	}

	if is, want := sv.Domain, "local"; is != want {
		t.Fatalf("%v != %v", is, want)
	}

	if is, want := len(sv.IPs), 0; is != want {
		t.Fatalf("%v != %v", is, want)
	}
}

func TestNewServiceWithExplicitIP(t *testing.T) {
	cfg := Config{
		Name: "Test",
		Type: "_asdf._tcp",
		IPs:  []net.IP{net.ParseIP("127.0.0.1")},
		Port: 1234,
	}
	sv, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}

	if is, want := len(sv.IPs), 1; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := sv.IPs[0].String(), "127.0.0.1"; is != want {
		t.Fatalf("%v != %v", is, want)
	}
}

func TestValidateHostname(t *testing.T) {
	tests := []struct {
		Hostname string
		Expected string
	}{
		{"macbookpro.local", "macbookpro.local"},
		{"macbookpro (2).local", "macbookpro-2.local"},
		{"macbookpro_2.local", "macbookpro2.local"},
		{"MacBook Pro 2019.local", "MacBook-Pro-2019.local"},
	}

	for _, test := range tests {
		if is, want := validHostname(test.Hostname), test.Expected; is != want {
			t.Fatalf("is=%v want=%v", is, want)
		}
	}
}

func TestIncrementHostName(t *testing.T) {
	tests := []struct {
		Name     string
		Count    int
		Expected string
	}{
		{"my-hostname", 2, "my-hostname-2"},
		{"my-hostname-2", 3, "my-hostname-3"},
		{"my-hostname-asdf", 3, "my-hostname-asdf-3"},
		{"my-hostname-", 3, "my-hostname--3"},
	}

	for _, test := range tests {
		if is, want := incrementHostname(test.Name, test.Count), test.Expected; is != want {
			t.Fatalf("is=%v want=%v", is, want)
		}
	}
}

func TestIncrementServiceName(t *testing.T) {
	tests := []struct {
		Name     string
		Count    int
		Expected string
	}{
		{"My Name", 2, "My Name (2)"},
		{"My Name-2", 2, "My Name-2 (2)"},
		{"My Name (2)", 3, "My Name (3)"},
		{"My Name (2)", 4, "My Name (4)"},
		{"My Name(2)", 4, "My Name(2) (4)"},
	}

	for _, test := range tests {
		if is, want := incrementServiceName(test.Name, test.Count), test.Expected; is != want {
			t.Fatalf("is=%v want=%v", is, want)
		}
	}
}
func TestTrimServiceNameSuffixRight(t *testing.T) {
	tests := []struct {
		Name     string
		Expected string
	}{
		{"My Name", "My Name"},
		{"My Name(2)", "My Name(2)"},
		{"My Name-2", "My Name-2"},
		{"My Name (2)", "My Name"},
		{"My Name (0)", "My Name"},
		{"My Name (12)", "My Name"},
		{"My Name ()", "My Name ()"},
		{"Office (B)", "Office (B)"},
	}

	for _, test := range tests {
		if is, want := trimServiceNameSuffixRight(test.Name), test.Expected; is != want {
			t.Fatalf("is=%v want=%v (%+v)", is, want, test)
		}
	}
}

func TestBlockedIPs(t *testing.T) {
	cfg := Config{
		Name:          "My Service",
		Type:          "_hap._tcp",
		Port:          12345,
		IPs:           []net.IP{net.IPv4(192, 168, 0, 1), net.IPv4(192, 168, 0, 10)},
		BlockedIPNets: []string{"192.168.0.1/32"},
	}
	s, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}

	// Use a random network interface
	iface := &net.Interface{Name: "dummy"}
	if is, want := s.IPsAtInterface(iface), []net.IP{net.IPv4(192, 168, 0, 10)}; !reflect.DeepEqual(is, want) {
		t.Fatalf("%v != %v", is, want)
	}
}

func TestTXTEntriesKeepBareKeys(t *testing.T) {
	srv, err := NewService(Config{
		Name: "Printer", Type: "_ipp._tcp", Port: 631,
		Text:        map[string]string{"ignored": "yes"},
		TextEntries: []string{"paper", `path=C:\x`, "empty="},
	})
	if err != nil {
		t.Fatal(err)
	}
	msg := new(dns.Msg)
	msg.Answer = []dns.RR{TXT(srv)}
	packed, err := msg.Pack()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(packed, []byte("\x05paper\x09path=C:\\x\x06empty=")) || bytes.Contains(packed, []byte("ignored")) {
		t.Fatalf("packed TXT = %q", packed)
	}
}

func TestSkipIfaceOnlyNarrowsEveryInterface(t *testing.T) {
	lo, err := loopbackInterface()
	if err != nil {
		t.Fatal(err)
	}
	onLoopback := func(ifaces []*net.Interface) bool {
		return slices.ContainsFunc(ifaces, func(iface *net.Interface) bool { return iface.Name == lo.Name })
	}
	plain, err := NewService(Config{Name: "Box", Type: "_ssh._tcp", Port: 22})
	if err != nil {
		t.Fatal(err)
	}
	if !onLoopback(plain.Interfaces()) {
		t.Skipf("%s isn't a multicast interface here", lo.Name)
	}

	skip := func(name string) bool { return name == lo.Name }
	everywhere, err := NewService(Config{Name: "Box", Type: "_ssh._tcp", Port: 22, SkipIface: skip})
	if err != nil {
		t.Fatal(err)
	}
	if onLoopback(everywhere.Interfaces()) || everywhere.IsVisibleAtInterface(lo.Name) || !everywhere.IsVisibleAtInterface("em0") {
		t.Fatalf("skipped interface still used: interfaces=%v", everywhere.Interfaces())
	}

	picked, err := NewService(Config{Name: "Box", Type: "_ssh._tcp", Port: 22, Ifaces: []string{lo.Name}, SkipIface: skip})
	if err != nil {
		t.Fatal(err)
	}
	if !onLoopback(picked.Interfaces()) || !picked.IsVisibleAtInterface(lo.Name) {
		t.Fatal("a picked interface was skipped")
	}
}
