//go:build !windows

package routepolicy

import "net"

var physicalDialer *net.Dialer
