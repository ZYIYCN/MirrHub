package adb

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const (
	pairingService = "_adb-tls-pairing._tcp.local."
	connectService = "_adb-tls-connect._tcp.local."
)

type mdnsRecords struct {
	instances map[string]string
	services  map[string]dnsmessage.SRVResource
	addresses map[string][]net.IP
}

func discoverMDNS(ctx context.Context) ([]MDNSService, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return nil, fmt.Errorf("open active mDNS socket: %w", err)
	}
	defer conn.Close()

	query, err := buildMDNSQuery()
	if err != nil {
		return nil, err
	}
	destination := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	records := mdnsRecords{
		instances: make(map[string]string),
		services:  make(map[string]dnsmessage.SRVResource),
		addresses: make(map[string][]net.IP),
	}
	deadline := time.Now().Add(4 * time.Second)
	if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.Before(deadline) {
		deadline = contextDeadline
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, fmt.Errorf("set active mDNS deadline: %w", err)
	}

	buffer := make([]byte, 64*1024)
	for attempt := 0; attempt < 3; attempt++ {
		if _, err := conn.WriteToUDP(query, destination); err != nil {
			return nil, fmt.Errorf("send active mDNS query: %w", err)
		}
		readUntil := time.Now().Add(1200 * time.Millisecond)
		if readUntil.After(deadline) {
			readUntil = deadline
		}
		_ = conn.SetReadDeadline(readUntil)
		for {
			n, _, readErr := conn.ReadFromUDP(buffer)
			if readErr != nil {
				var netErr net.Error
				if errors.As(readErr, &netErr) && netErr.Timeout() {
					break
				}
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				return nil, fmt.Errorf("read active mDNS response: %w", readErr)
			}
			parseMDNSPacket(buffer[:n], &records)
		}
		if time.Now().After(deadline) {
			break
		}
	}
	return records.servicesList(), nil
}

func buildMDNSQuery() ([]byte, error) {
	builder := dnsmessage.NewBuilder(nil, dnsmessage.Header{})
	builder.EnableCompression()
	if err := builder.StartQuestions(); err != nil {
		return nil, fmt.Errorf("start mDNS query: %w", err)
	}
	// The QU bit requests a unicast response. That lets replies traverse a
	// Docker NAT mapping even when multicast delivery to the bridge is blocked.
	classQU := dnsmessage.Class(uint16(dnsmessage.ClassINET) | 0x8000)
	for _, service := range []string{pairingService, connectService} {
		name, err := dnsmessage.NewName(service)
		if err != nil {
			return nil, fmt.Errorf("build mDNS service name: %w", err)
		}
		if err := builder.Question(dnsmessage.Question{Name: name, Type: dnsmessage.TypePTR, Class: classQU}); err != nil {
			return nil, fmt.Errorf("add mDNS question: %w", err)
		}
	}
	message, err := builder.Finish()
	if err != nil {
		return nil, fmt.Errorf("finish mDNS query: %w", err)
	}
	return message, nil
}

func parseMDNSPacket(packet []byte, records *mdnsRecords) {
	var parser dnsmessage.Parser
	if _, err := parser.Start(packet); err != nil {
		return
	}
	if err := parser.SkipAllQuestions(); err != nil {
		return
	}
	parseSection := func(additional bool) {
		for {
			var header dnsmessage.ResourceHeader
			var err error
			if additional {
				header, err = parser.AdditionalHeader()
			} else {
				header, err = parser.AnswerHeader()
			}
			if err != nil {
				return
			}
			name := strings.ToLower(header.Name.String())
			switch header.Type {
			case dnsmessage.TypePTR:
				var body dnsmessage.PTRResource
				if additional {
					body, err = parser.PTRResource()
				} else {
					body, err = parser.PTRResource()
				}
				if err == nil && (name == pairingService || name == connectService) {
					records.instances[strings.ToLower(body.PTR.String())] = name
				}
			case dnsmessage.TypeSRV:
				body, bodyErr := parser.SRVResource()
				if bodyErr == nil {
					records.services[name] = body
				}
				err = bodyErr
			case dnsmessage.TypeA:
				body, bodyErr := parser.AResource()
				if bodyErr == nil {
					records.addresses[name] = append(records.addresses[name], net.IP(body.A[:]))
				}
				err = bodyErr
			case dnsmessage.TypeAAAA:
				body, bodyErr := parser.AAAAResource()
				if bodyErr == nil {
					records.addresses[name] = append(records.addresses[name], net.IP(body.AAAA[:]))
				}
				err = bodyErr
			default:
				if additional {
					err = parser.SkipAdditional()
				} else {
					err = parser.SkipAnswer()
				}
			}
			if err != nil {
				return
			}
		}
	}
	parseSection(false)
	// A parser cannot enter additionals after AnswerHeader returns ErrSectionDone
	// through the helper above, so restart and skip directly to additionals.
	parser = dnsmessage.Parser{}
	if _, err := parser.Start(packet); err != nil || parser.SkipAllQuestions() != nil || parser.SkipAllAnswers() != nil || parser.SkipAllAuthorities() != nil {
		return
	}
	parseSection(true)
}

func (records mdnsRecords) servicesList() []MDNSService {
	result := make([]MDNSService, 0)
	for instance, serviceType := range records.instances {
		srv, ok := records.services[instance]
		if !ok || srv.Port == 0 {
			continue
		}
		target := strings.ToLower(srv.Target.String())
		for _, address := range records.addresses[target] {
			kind := "connect"
			if serviceType == pairingService {
				kind = "pairing"
			}
			result = append(result, MDNSService{
				Name:     strings.TrimSuffix(instance, "."),
				Endpoint: net.JoinHostPort(address.String(), fmt.Sprint(srv.Port)),
				Kind:     kind,
			})
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Kind != result[j].Kind {
			return result[i].Kind < result[j].Kind
		}
		return result[i].Endpoint < result[j].Endpoint
	})
	return mergeMDNSServices(result)
}
