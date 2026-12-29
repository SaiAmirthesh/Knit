package nat

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"
)

const (
	stunMagicCookie        uint32 = 0x2112A442
	stunBindingRequest     uint16 = 0x0001
	stunBindingSuccessResp uint16 = 0x0101
	stunAttrMappedAddr     uint16 = 0x0001
	stunAttrXORMappedAddr  uint16 = 0x0020
	stunHeaderSize                = 20
)

// DefaultSTUNServers lists public RFC 5389 STUN servers tried in order.
var DefaultSTUNServers = []string{
	"stun.l.google.com:19302",
	"stun1.l.google.com:19302",
	"stun.cloudflare.com:3478",
}

// DiscoverPublicEndpoint queries STUN servers in order and returns the first
// discovered reflexive public UDP address (IP + port).
func DiscoverPublicEndpoint(ctx context.Context, servers []string) (*net.UDPAddr, string, error) {
	if len(servers) == 0 {
		servers = DefaultSTUNServers
	}
	var lastErr error
	for _, srv := range servers {
		addr, err := QuerySTUN(ctx, srv)
		if err == nil {
			return addr, srv, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
	}
	if lastErr == nil {
		lastErr = errors.New("nat: no STUN servers configured")
	}
	return nil, "", fmt.Errorf("nat: STUN discovery failed: %w", lastErr)
}

// QuerySTUN sends a single RFC 5389 Binding Request over UDP to server and parses
// XOR-MAPPED-ADDRESS (preferred) or MAPPED-ADDRESS.
func QuerySTUN(ctx context.Context, server string) (*net.UDPAddr, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp", server)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	deadline := time.Now().Add(2500 * time.Millisecond)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)

	req, txID, err := buildSTUNBindingRequest()
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(req); err != nil {
		return nil, err
	}

	buf := make([]byte, 1500)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, err
	}
	return parseSTUNBindingResponse(buf[:n], txID)
}

func buildSTUNBindingRequest() ([]byte, [12]byte, error) {
	var txID [12]byte
	if _, err := rand.Read(txID[:]); err != nil {
		return nil, txID, err
	}
	msg := make([]byte, stunHeaderSize)
	binary.BigEndian.PutUint16(msg[0:2], stunBindingRequest)
	binary.BigEndian.PutUint16(msg[2:4], 0) // body length
	binary.BigEndian.PutUint32(msg[4:8], stunMagicCookie)
	copy(msg[8:20], txID[:])
	return msg, txID, nil
}

func parseSTUNBindingResponse(pkt []byte, txID [12]byte) (*net.UDPAddr, error) {
	if len(pkt) < stunHeaderSize {
		return nil, errors.New("nat: STUN packet too short")
	}
	if binary.BigEndian.Uint16(pkt[0:2]) != stunBindingSuccessResp {
		return nil, fmt.Errorf("nat: unexpected STUN message type 0x%04x", binary.BigEndian.Uint16(pkt[0:2]))
	}
	if binary.BigEndian.Uint32(pkt[4:8]) != stunMagicCookie {
		return nil, errors.New("nat: STUN magic cookie mismatch")
	}
	if !bytes.Equal(pkt[8:20], txID[:]) {
		return nil, errors.New("nat: STUN transaction ID mismatch")
	}
	msgLen := int(binary.BigEndian.Uint16(pkt[2:4]))
	if stunHeaderSize+msgLen > len(pkt) {
		return nil, errors.New("nat: truncated STUN message body")
	}

	var fallback *net.UDPAddr
	body := pkt[stunHeaderSize : stunHeaderSize+msgLen]
	for len(body) >= 4 {
		attrType := binary.BigEndian.Uint16(body[0:2])
		attrLen := int(binary.BigEndian.Uint16(body[2:4]))
		body = body[4:]
		if attrLen > len(body) {
			break
		}
		val := body[:attrLen]
		// Attributes are padded to 4-byte boundaries.
		pad := (4 - (attrLen % 4)) % 4
		if attrLen+pad <= len(body) {
			body = body[attrLen+pad:]
		} else {
			body = nil
		}

		switch attrType {
		case stunAttrXORMappedAddr:
			if addr, err := parseSTUNAddr(val, true, txID); err == nil {
				return addr, nil
			}
		case stunAttrMappedAddr:
			if addr, err := parseSTUNAddr(val, false, txID); err == nil && fallback == nil {
				fallback = addr
			}
		}
	}
	if fallback != nil {
		return fallback, nil
	}
	return nil, errors.New("nat: no mapped address in STUN response")
}

func parseSTUNAddr(val []byte, xored bool, txID [12]byte) (*net.UDPAddr, error) {
	if len(val) < 8 {
		return nil, errors.New("nat: STUN address attribute too short")
	}
	family := val[1]
	port := binary.BigEndian.Uint16(val[2:4])
	if xored {
		port ^= uint16(stunMagicCookie >> 16)
	}

	var cookieBytes [4]byte
	binary.BigEndian.PutUint32(cookieBytes[:], stunMagicCookie)

	switch family {
	case 0x01: // IPv4
		if len(val) < 8 {
			return nil, errors.New("nat: invalid IPv4 STUN attribute")
		}
		ip := make([]byte, 4)
		copy(ip, val[4:8])
		if xored {
			for i := 0; i < 4; i++ {
				ip[i] ^= cookieBytes[i]
			}
		}
		return &net.UDPAddr{IP: net.IP(ip), Port: int(port)}, nil

	case 0x02: // IPv6
		if len(val) < 20 {
			return nil, errors.New("nat: invalid IPv6 STUN attribute")
		}
		ip := make([]byte, 16)
		copy(ip, val[4:20])
		if xored {
			for i := 0; i < 4; i++ {
				ip[i] ^= cookieBytes[i]
			}
			for i := 0; i < 12; i++ {
				ip[4+i] ^= txID[i]
			}
		}
		return &net.UDPAddr{IP: net.IP(ip), Port: int(port)}, nil

	default:
		return nil, fmt.Errorf("nat: unknown STUN address family 0x%02x", family)
	}
}
