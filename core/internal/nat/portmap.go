package nat

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Mapping represents an active NAT port mapping obtained via NAT-PMP or UPnP IGD.
type Mapping struct {
	Protocol     string // "UDP" or "TCP"
	Method       string // "NAT-PMP" or "UPnP"
	InternalIP   string
	InternalPort int
	ExternalIP   string
	ExternalPort int
	Lifetime     time.Duration

	closeFn func(context.Context) error
}

// Close removes the port mapping from the router. Safe to call multiple times or on nil.
func (m *Mapping) Close(ctx context.Context) error {
	if m == nil || m.closeFn == nil {
		return nil
	}
	fn := m.closeFn
	m.closeFn = nil
	return fn(ctx)
}

// MapPort attempts to create a port mapping on the local router using NAT-PMP first,
// then UPnP IGD. Zero external dependencies.
func MapPort(ctx context.Context, proto, internalIP string, internalPort, externalPort int, ttl time.Duration, desc string) (*Mapping, error) {
	proto = strings.ToUpper(strings.TrimSpace(proto))
	if proto != "UDP" && proto != "TCP" {
		return nil, fmt.Errorf("nat: unsupported protocol %q", proto)
	}
	if externalPort <= 0 {
		externalPort = internalPort
	}
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	if desc == "" {
		desc = "Knit P2P"
	}

	var errs []string
	if gw := resolveGateway(internalIP); gw != nil {
		gwAddr := net.JoinHostPort(gw.String(), "5351")
		m, err := mapNATPMP(ctx, gwAddr, proto, internalIP, internalPort, externalPort, ttl)
		if err == nil {
			return m, nil
		}
		errs = append(errs, "NAT-PMP: "+err.Error())
	} else {
		errs = append(errs, "NAT-PMP: no default gateway detected")
	}

	m, err := mapUPnP(ctx, proto, internalIP, internalPort, externalPort, ttl, desc)
	if err == nil {
		return m, nil
	}
	errs = append(errs, "UPnP: "+err.Error())
	return nil, errors.New("nat: port forwarding failed (" + strings.Join(errs, "; ") + ")")
}

func resolveGateway(localIP string) net.IP {
	if gw := defaultGatewayIPv4(); gw != nil {
		return gw
	}
	ip := net.ParseIP(localIP).To4()
	if ip == nil {
		return nil
	}
	return net.IPv4(ip[0], ip[1], ip[2], 1).To4()
}

// mapNATPMP implements RFC 6886 external IP lookup (opcode 0) and port mapping (opcode 1=UDP, 2=TCP).
func mapNATPMP(ctx context.Context, gatewayAddr, proto, internalIP string, internalPort, externalPort int, ttl time.Duration) (*Mapping, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp4", gatewayAddr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	deadline := time.Now().Add(2 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)

	// 1. Request external IPv4 address.
	if _, err := conn.Write([]byte{0, 0}); err != nil {
		return nil, err
	}
	buf := make([]byte, 16)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, err
	}
	if n < 12 || buf[1] != 128 {
		return nil, fmt.Errorf("unexpected external IP response")
	}
	if rc := binary.BigEndian.Uint16(buf[2:4]); rc != 0 {
		return nil, fmt.Errorf("gateway error code %d", rc)
	}
	extIP := net.IPv4(buf[8], buf[9], buf[10], buf[11]).String()

	// 2. Request port mapping.
	opcode := byte(1) // UDP
	if proto == "TCP" {
		opcode = 2
	}
	req := make([]byte, 12)
	req[0] = 0
	req[1] = opcode
	binary.BigEndian.PutUint16(req[4:6], uint16(internalPort))
	binary.BigEndian.PutUint16(req[6:8], uint16(externalPort))
	binary.BigEndian.PutUint32(req[8:12], uint32(ttl.Seconds()))

	if _, err := conn.Write(req); err != nil {
		return nil, err
	}
	n, err = conn.Read(buf)
	if err != nil {
		return nil, err
	}
	if n < 16 || buf[1] != 128+opcode {
		return nil, fmt.Errorf("unexpected mapping response")
	}
	if rc := binary.BigEndian.Uint16(buf[2:4]); rc != 0 {
		return nil, fmt.Errorf("mapping rejected with code %d", rc)
	}
	mappedExtPort := int(binary.BigEndian.Uint16(buf[10:12]))
	grantedSecs := binary.BigEndian.Uint32(buf[12:16])

	return &Mapping{
		Protocol:     proto,
		Method:       "NAT-PMP",
		InternalIP:   internalIP,
		InternalPort: internalPort,
		ExternalIP:   extIP,
		ExternalPort: mappedExtPort,
		Lifetime:     time.Duration(grantedSecs) * time.Second,
		closeFn: func(cctx context.Context) error {
			var cd net.Dialer
			c, err := cd.DialContext(cctx, "udp4", gatewayAddr)
			if err != nil {
				return err
			}
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(1500 * time.Millisecond))
			del := make([]byte, 12)
			del[0] = 0
			del[1] = opcode
			binary.BigEndian.PutUint16(del[4:6], uint16(internalPort))
			_, err = c.Write(del)
			return err
		},
	}, nil
}

const (
	ssdpAddr     = "239.255.255.250:1900"
	upnpWANIPv1  = "urn:schemas-upnp-org:service:WANIPConnection:1"
	upnpWANIPv2  = "urn:schemas-upnp-org:service:WANIPConnection:2"
	upnpWANPPPv1 = "urn:schemas-upnp-org:service:WANPPPConnection:1"
)

func mapUPnP(ctx context.Context, proto, internalIP string, internalPort, externalPort int, ttl time.Duration, desc string) (*Mapping, error) {
	loc, err := discoverIGD(ctx)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 3 * time.Second}
	controlURL, serviceType, err := fetchUPnPControlURL(ctx, client, loc)
	if err != nil {
		return nil, err
	}
	return addUPnPMapping(ctx, client, controlURL, serviceType, proto, internalIP, internalPort, externalPort, ttl, desc)
}

func discoverIGD(ctx context.Context) (string, error) {
	conn, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return "", err
	}
	defer conn.Close()

	dst, err := net.ResolveUDPAddr("udp4", ssdpAddr)
	if err != nil {
		return "", err
	}

	msearch := strings.Join([]string{
		"M-SEARCH * HTTP/1.1",
		"HOST: " + ssdpAddr,
		`MAN: "ssdp:discover"`,
		"MX: 2",
		"ST: urn:schemas-upnp-org:device:InternetGatewayDevice:1",
		"",
		"",
	}, "\r\n")

	if _, err := conn.WriteTo([]byte(msearch), dst); err != nil {
		return "", err
	}

	deadline := time.Now().Add(2500 * time.Millisecond)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetReadDeadline(deadline)

	buf := make([]byte, 4096)
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			return "", fmt.Errorf("no UPnP IGD router found")
		}
		for _, line := range strings.Split(string(buf[:n]), "\r\n") {
			if len(line) > 9 && strings.EqualFold(line[:9], "location:") {
				return strings.TrimSpace(line[9:]), nil
			}
		}
	}
}

type upnpRoot struct {
	Device upnpDevice `xml:"device"`
}

type upnpDevice struct {
	Services []upnpService `xml:"serviceList>service"`
	Devices  []upnpDevice  `xml:"deviceList>device"`
}

type upnpService struct {
	ServiceType string `xml:"serviceType"`
	ControlURL  string `xml:"controlURL"`
}

func findWANService(d upnpDevice) (string, string) {
	for _, s := range d.Services {
		switch s.ServiceType {
		case upnpWANIPv1, upnpWANIPv2, upnpWANPPPv1:
			if s.ControlURL != "" {
				return s.ControlURL, s.ServiceType
			}
		}
	}
	for _, sub := range d.Devices {
		if cu, st := findWANService(sub); cu != "" {
			return cu, st
		}
	}
	return "", ""
}

func fetchUPnPControlURL(ctx context.Context, client *http.Client, location string) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return "", "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("description HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return "", "", err
	}

	var root upnpRoot
	if err := xml.Unmarshal(body, &root); err != nil {
		return "", "", err
	}
	ctrl, svc := findWANService(root.Device)
	if ctrl == "" {
		return "", "", fmt.Errorf("no WANIPConnection/WANPPPConnection service found")
	}

	base, err := url.Parse(location)
	if err != nil {
		return "", "", err
	}
	ref, err := url.Parse(ctrl)
	if err != nil {
		return "", "", err
	}
	return base.ResolveReference(ref).String(), svc, nil
}

func upnpSOAP(ctx context.Context, client *http.Client, controlURL, serviceType, action, bodyXML string) ([]byte, error) {
	env := fmt.Sprintf(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:%s xmlns:u="%s">%s</u:%s></s:Body></s:Envelope>`,
		action, serviceType, bodyXML, action)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, controlURL, bytes.NewBufferString(env))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", fmt.Sprintf(`"%s#%s"`, serviceType, action))

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("SOAP %s HTTP %d", action, resp.StatusCode)
	}
	return data, nil
}

func addUPnPMapping(ctx context.Context, client *http.Client, controlURL, serviceType, proto, internalIP string, internalPort, externalPort int, ttl time.Duration, desc string) (*Mapping, error) {
	lease := int(ttl.Seconds())
	body := fmt.Sprintf(
		"<NewRemoteHost></NewRemoteHost><NewExternalPort>%d</NewExternalPort><NewProtocol>%s</NewProtocol><NewInternalPort>%d</NewInternalPort><NewInternalClient>%s</NewInternalClient><NewEnabled>1</NewEnabled><NewPortMappingDescription>%s</NewPortMappingDescription><NewLeaseDuration>%d</NewLeaseDuration>",
		externalPort, proto, internalPort, escapeXML(internalIP), escapeXML(desc), lease,
	)
	if _, err := upnpSOAP(ctx, client, controlURL, serviceType, "AddPortMapping", body); err != nil {
		return nil, err
	}

	extIP := ""
	if ipXML, err := upnpSOAP(ctx, client, controlURL, serviceType, "GetExternalIPAddress", ""); err == nil {
		extIP = extractXMLTag(string(ipXML), "NewExternalIPAddress")
	}

	return &Mapping{
		Protocol:     proto,
		Method:       "UPnP",
		InternalIP:   internalIP,
		InternalPort: internalPort,
		ExternalIP:   extIP,
		ExternalPort: externalPort,
		Lifetime:     time.Duration(lease) * time.Second,
		closeFn: func(cctx context.Context) error {
			delBody := fmt.Sprintf("<NewRemoteHost></NewRemoteHost><NewExternalPort>%d</NewExternalPort><NewProtocol>%s</NewProtocol>", externalPort, proto)
			_, err := upnpSOAP(cctx, client, controlURL, serviceType, "DeletePortMapping", delBody)
			return err
		},
	}, nil
}

func escapeXML(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func extractXMLTag(doc, tag string) string {
	open := "<" + tag + ">"
	closeTag := "</" + tag + ">"
	i := strings.Index(doc, open)
	if i < 0 {
		return ""
	}
	rest := doc[i+len(open):]
	j := strings.Index(rest, closeTag)
	if j < 0 {
		return ""
	}
	return strings.TrimSpace(rest[:j])
}

// FormatHostPort safely joins host and port for display (including IPv6).
func FormatHostPort(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}
