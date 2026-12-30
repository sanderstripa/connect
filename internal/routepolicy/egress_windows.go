package routepolicy

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var physicalDialer = newPhysicalDialer()

func newPhysicalDialer() *net.Dialer {
	if interfaceIndex <= 0 {
		return nil
	}
	dialer := &net.Dialer{Timeout: 8 * time.Second, Control: bindPhysical}
	dnsDialer := &net.Dialer{Timeout: 3 * time.Second, Control: bindPhysical}
	readServers := sync.OnceValues(physicalDNS)
	dialer.Resolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		servers, err := readServers()
		if err != nil {
			return nil, err
		}
		for _, address := range servers {
			conn, err := dnsDialer.DialContext(ctx, network, address)
			if err == nil {
				return conn, nil
			}
		}
		return nil, errors.New("physical DNS servers are unreachable")
	}}
	return dialer
}

func bindPhysical(network, address string, raw syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return err
	}
	if ip.IsLoopback() {
		return nil
	}
	var socketErr error
	err = raw.Control(func(fd uintptr) {
		if ip.Unmap().Is4() {
			var index [4]byte
			binary.BigEndian.PutUint32(index[:], uint32(interfaceIndex))
			socketErr = syscall.SetsockoptInt(syscall.Handle(fd), syscall.IPPROTO_IP, 31, int(binary.NativeEndian.Uint32(index[:])))
		} else {
			socketErr = syscall.SetsockoptInt(syscall.Handle(fd), syscall.IPPROTO_IPV6, 31, interfaceIndex)
		}
	})
	return errors.Join(err, socketErr)
}

func physicalDNS() ([]string, error) {
	size := uint32(15000)
	for range 3 {
		buf := make([]byte, size)
		head := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, 0, 0, head, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err != nil {
			return nil, err
		}
		var servers []string
		for a := head; a != nil; a = a.Next {
			if int(a.IfIndex) != interfaceIndex {
				continue
			}
			for dns := a.FirstDnsServerAddress; dns != nil; dns = dns.Next {
				ip := dns.Address.IP()
				if ip == nil || ip.IsLoopback() || ip.IsUnspecified() {
					continue
				}
				addr := ip.String()
				if ip.To4() == nil && ip.IsLinkLocalUnicast() {
					if inf, err := net.InterfaceByIndex(int(a.Ipv6IfIndex)); err == nil {
						addr += "%" + inf.Name
					}
				}
				servers = append(servers, net.JoinHostPort(addr, "53"))
			}
		}
		if len(servers) != 0 {
			return servers, nil
		}
		break
	}
	return nil, errors.New("physical adapter has no DNS servers")
}
