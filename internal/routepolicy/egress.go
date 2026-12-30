package routepolicy

import (
	"net"
	"os"
	"strconv"
)

var interfaceIndex, _ = strconv.Atoi(os.Getenv("CONNECT_OUTBOUND_IFINDEX"))

// PhysicalDialer is nil outside a Windows TUN session.
func PhysicalDialer() *net.Dialer { return physicalDialer }
