package nat

import (
	"context"
	"encoding/binary"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSTUNBindingIPv4AndIPv6(t *testing.T) {
	wantIP4 := net.IPv4(203, 0, 113, 42).To4()
	wantPort := 54321

	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ListenPacket: %v", err)
	}
	defer pc.Close()

	go func() {
		buf := make([]byte, 512)
		n, addr, err := pc.ReadFrom(buf)
		if err != nil || n < stunHeaderSize {
			return
		}
		var txID [12]byte
		copy(txID[:], buf[8:20])

		resp := make([]byte, stunHeaderSize+12)
		binary.BigEndian.PutUint16(resp[0:2], stunBindingSuccessResp)
		binary.BigEndian.PutUint16(resp[2:4], 12)
		binary.BigEndian.PutUint32(resp[4:8], stunMagicCookie)
		copy(resp[8:20], txID[:])

		attr := resp[20:32]
		binary.BigEndian.PutUint16(attr[0:2], stunAttrXORMappedAddr)
		binary.BigEndian.PutUint16(attr[2:4], 8)
		attr[5] = 0x01
		binary.BigEndian.PutUint16(attr[6:8], uint16(wantPort)^uint16(stunMagicCookie>>16))
		var cookie [4]byte
		binary.BigEndian.PutUint32(cookie[:], stunMagicCookie)
		for i := 0; i < 4; i++ {
			attr[8+i] = wantIP4[i] ^ cookie[i]
		}
		_, _ = pc.WriteTo(resp, addr)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	got, err := QuerySTUN(ctx, pc.LocalAddr().String())
	if err != nil {
		t.Fatalf("QuerySTUN: %v", err)
	}
	if !got.IP.Equal(wantIP4) || got.Port != wantPort {
		t.Fatalf("got %s:%d, want %s:%d", got.IP, got.Port, wantIP4, wantPort)
	}

	// Verify IPv6 XOR-MAPPED-ADDRESS parsing.
	var txID [12]byte
	for i := range txID {
		txID[i] = byte(i + 1)
	}
	wantIP6 := net.ParseIP("2001:db8::abcd:1234").To16()
	pkt := make([]byte, stunHeaderSize+24)
	binary.BigEndian.PutUint16(pkt[0:2], stunBindingSuccessResp)
	binary.BigEndian.PutUint16(pkt[2:4], 24)
	binary.BigEndian.PutUint32(pkt[4:8], stunMagicCookie)
	copy(pkt[8:20], txID[:])
	binary.BigEndian.PutUint16(pkt[20:22], stunAttrXORMappedAddr)
	binary.BigEndian.PutUint16(pkt[22:24], 20)
	pkt[25] = 0x02
	binary.BigEndian.PutUint16(pkt[26:28], uint16(9443)^uint16(stunMagicCookie>>16))
	var cookie [4]byte
	binary.BigEndian.PutUint32(cookie[:], stunMagicCookie)
	for i := 0; i < 4; i++ {
		pkt[28+i] = wantIP6[i] ^ cookie[i]
	}
	for i := 0; i < 12; i++ {
		pkt[32+i] = wantIP6[4+i] ^ txID[i]
	}
	got6, err := parseSTUNBindingResponse(pkt, txID)
	if err != nil {
		t.Fatalf("parseSTUNBindingResponse(ipv6): %v", err)
	}
	if !got6.IP.Equal(wantIP6) || got6.Port != 9443 {
		t.Fatalf("got %s:%d, want %s:9443", got6.IP, got6.Port, wantIP6)
	}
}

func TestNATPMPMapAndDelete(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ListenPacket: %v", err)
	}
	defer pc.Close()

	deleted := make(chan bool, 1)
	go func() {
		buf := make([]byte, 64)
		for i := 0; i < 3; i++ {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if n == 2 && buf[1] == 0 {
				resp := make([]byte, 12)
				resp[1] = 128
				copy(resp[8:12], net.IPv4(198, 51, 100, 7).To4())
				_, _ = pc.WriteTo(resp, addr)
			} else if n == 12 && buf[1] == 1 {
				life := binary.BigEndian.Uint32(buf[8:12])
				if life == 0 {
					deleted <- true
				}
				resp := make([]byte, 16)
				resp[1] = 129
				copy(resp[8:10], buf[4:6])
				copy(resp[10:12], buf[6:8])
				binary.BigEndian.PutUint32(resp[12:16], life)
				_, _ = pc.WriteTo(resp, addr)
			}
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	m, err := mapNATPMP(ctx, pc.LocalAddr().String(), "UDP", "192.168.1.42", 9443, 9443, 10*time.Minute)
	if err != nil {
		t.Fatalf("mapNATPMP: %v", err)
	}
	if m.ExternalIP != "198.51.100.7" || m.ExternalPort != 9443 || m.Method != "NAT-PMP" {
		t.Fatalf("unexpected mapping: %+v", m)
	}
	if err := m.Close(ctx); err != nil {
		t.Fatalf("mapping Close: %v", err)
	}
	select {
	case <-deleted:
	case <-time.After(time.Second):
		t.Fatal("expected NAT-PMP delete request (lifetime=0)")
	}
}

func TestUPnPFetchAndSOAPMapping(t *testing.T) {
	var added, deleted bool
	mux := http.NewServeMux()
	mux.HandleFunc("/desc.xml", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<?xml version="1.0"?>
<root><device><deviceList><device><serviceList>
  <service>
    <serviceType>urn:schemas-upnp-org:service:WANIPConnection:1</serviceType>
    <controlURL>/ctl/IPConn</controlURL>
  </service>
</serviceList></device></deviceList></device></root>`))
	})
	mux.HandleFunc("/ctl/IPConn", func(w http.ResponseWriter, r *http.Request) {
		action := r.Header.Get("SOAPAction")
		switch {
		case strings.Contains(action, "AddPortMapping"):
			added = true
			_, _ = w.Write([]byte(`<s:Envelope><s:Body><u:AddPortMappingResponse/></s:Body></s:Envelope>`))
		case strings.Contains(action, "GetExternalIPAddress"):
			_, _ = w.Write([]byte(`<s:Envelope><s:Body><u:GetExternalIPAddressResponse><NewExternalIPAddress>203.0.113.99</NewExternalIPAddress></u:GetExternalIPAddressResponse></s:Body></s:Envelope>`))
		case strings.Contains(action, "DeletePortMapping"):
			deleted = true
			_, _ = w.Write([]byte(`<s:Envelope><s:Body><u:DeletePortMappingResponse/></s:Body></s:Envelope>`))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ctrlURL, svc, err := fetchUPnPControlURL(ctx, ts.Client(), ts.URL+"/desc.xml")
	if err != nil {
		t.Fatalf("fetchUPnPControlURL: %v", err)
	}
	if ctrlURL != ts.URL+"/ctl/IPConn" || svc != upnpWANIPv1 {
		t.Fatalf("unexpected control URL/service: %s / %s", ctrlURL, svc)
	}
	m, err := addUPnPMapping(ctx, ts.Client(), ctrlURL, svc, "UDP", "192.168.1.42", 9443, 9443, 10*time.Minute, "Knit")
	if err != nil {
		t.Fatalf("addUPnPMapping: %v", err)
	}
	if !added || m.ExternalIP != "203.0.113.99" || m.Method != "UPnP" {
		t.Fatalf("unexpected UPnP mapping: %+v added=%v", m, added)
	}
	if err := m.Close(ctx); err != nil {
		t.Fatalf("mapping Close: %v", err)
	}
	if !deleted {
		t.Fatal("expected DeletePortMapping call on Close")
	}
}
