package adb

import (
	"net"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func TestParseMDNSServices(t *testing.T) {
	got := parseMDNSServices(`List of discovered mdns services
_adb-tls-pairing._tcp device=Pixel._adb-tls-pairing._tcp 192.168.1.20:37123
adb-123-lcb5sP _adb-tls-connect._tcp 192.168.1.20:39845
_other._tcp ignored 192.168.1.30:1234
_adb-tls-connect._tcp invalid-address`)
	if len(got) != 2 {
		t.Fatalf("services = %#v", got)
	}
	if got[0].Kind != "pairing" || got[0].Endpoint != "192.168.1.20:37123" {
		t.Fatalf("pairing service = %#v", got[0])
	}
	if got[1].Kind != "connect" || got[1].Endpoint != "192.168.1.20:39845" {
		t.Fatalf("connect service = %#v", got[1])
	}
}

func TestMDNSRecordsBuildPairingService(t *testing.T) {
	instance := "adb-123._adb-tls-pairing._tcp.local."
	target := "pixel.local."
	records := mdnsRecords{
		instances: map[string]string{instance: pairingService},
		services: map[string]dnsmessage.SRVResource{
			instance: {Target: dnsmessage.MustNewName(target), Port: 37123},
		},
		addresses: map[string][]net.IP{target: {net.IPv4(192, 168, 1, 20)}},
	}
	got := records.servicesList()
	if len(got) != 1 || got[0].Kind != "pairing" || got[0].Endpoint != "192.168.1.20:37123" {
		t.Fatalf("services = %#v", got)
	}
}
