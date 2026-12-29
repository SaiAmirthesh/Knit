//go:build linux

package nat

import (
	"bufio"
	"encoding/binary"
	"net"
	"os"
	"strconv"
	"strings"
)

func defaultGatewayIPv4() net.IP {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return nil
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	// Skip header line.
	if !scanner.Scan() {
		return nil
	}
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 3 {
			continue
		}
		if fields[1] != "00000000" {
			continue
		}
		val, err := strconv.ParseUint(fields[2], 16, 32)
		if err != nil || val == 0 {
			continue
		}
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(val))
		return net.IPv4(b[0], b[1], b[2], b[3]).To4()
	}
	return nil
}
