package adb

import (
	"net"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestLiveUnicastMDNSProbe(t *testing.T) {
	query, err := buildMDNSQuery()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.WriteToUDP(query, &net.UDPAddr{IP: net.ParseIP("10.0.0.114"), Port: 5353}); err != nil {
		t.Fatal(err)
	}
	buffer := make([]byte, 65535)
	records := mdnsRecords{instances: map[string]string{}, services: map[string]dnsmessage.SRVResource{}, addresses: map[string][]net.IP{}}
	packets := 0
	for {
		n, source, err := conn.ReadFromUDP(buffer)
		if err != nil {
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				break
			}
			t.Fatal(err)
		}
		packets++
		t.Logf("response from %s: %d bytes", source, n)
		parseMDNSPacket(buffer[:n], &records)
	}
	t.Logf("packets=%d services=%#v", packets, records.servicesList())
}
