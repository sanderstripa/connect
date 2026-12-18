//go:build windows

package core

import (
	"golang.org/x/sys/windows"
	"net"
	"testing"
	"unsafe"
)

func TestNativeRouteAPIShapes(t *testing.T) {
	if unsafe.Sizeof(nativeDNSSettings{}) != 64 {
		t.Fatal("DNS settings ABI mismatch")
	}
	if unsafe.Sizeof(windows.MibIpForwardRow2{}) != 104 {
		t.Fatal("route row ABI mismatch")
	}
	ip := nativeIPv4(net.ParseIP("192.0.2.1"))
	if ip.Family != windows.AF_INET || ip.Data[0] != 0x010200c0 {
		t.Fatal(ip)
	}
}
func TestNativeRouteReadOnlySnapshot(t *testing.T) {
	_, index, err := nativeWindowsDefaultRoute(0)
	if err != nil {
		t.Skip("no physical IPv4 route")
	}
	row, err := nativeInterface(index)
	if err != nil {
		t.Fatal(err)
	}
	if int(row.InterfaceIndex) != index || row.Family != windows.AF_INET {
		t.Fatal("interface data was not populated")
	}
	if getDNS.Find() == nil {
		guid, err := nativeInterfaceGUID(index)
		if err != nil {
			t.Fatal(err)
		}
		if guid == (windows.GUID{}) {
			t.Fatal("interface GUID was not populated")
		}
		if _, err = nativeGetDNS(index); err != nil {
			t.Fatalf("DNS snapshot failed: %v", err)
		}
	}
}
