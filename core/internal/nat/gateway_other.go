//go:build !linux

package nat

import "net"

func defaultGatewayIPv4() net.IP {
	return nil
}
