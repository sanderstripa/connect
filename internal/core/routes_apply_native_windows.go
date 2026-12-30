//go:build windows

package core

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
)

var (
	ipHelper     = windows.NewLazySystemDLL("iphlpapi.dll")
	initRoute    = ipHelper.NewProc("InitializeIpForwardEntry")
	createRoute  = ipHelper.NewProc("CreateIpForwardEntry2")
	deleteRoute  = ipHelper.NewProc("DeleteIpForwardEntry2")
	setInterface = ipHelper.NewProc("SetIpInterfaceEntry")
	indexToLuid  = ipHelper.NewProc("ConvertInterfaceIndexToLuid")
	luidToGUID   = ipHelper.NewProc("ConvertInterfaceLuidToGuid")
	getDNS       = ipHelper.NewProc("GetInterfaceDnsSettings")
	setDNS       = ipHelper.NewProc("SetInterfaceDnsSettings")
	freeDNS      = ipHelper.NewProc("FreeInterfaceDnsSettings")
	flushDNS     = windows.NewLazySystemDLL("dnsapi.dll").NewProc("DnsFlushResolverCache")
)

type nativeDNSSettings struct {
	Version                                                                 uint32
	Flags                                                                   uint64
	Domain, NameServer, SearchList                                          *uint16
	RegistrationEnabled, RegisterAdapterName, EnableLLMNR, QueryAdapterName uint32
	ProfileNameServer                                                       *uint16
}

//go:uintptrescapes
func nativeCall(proc *windows.LazyProc, args ...uintptr) error {
	if err := proc.Find(); err != nil {
		return err
	}
	r, _, _ := proc.Call(args...)
	if r != 0 {
		return fmt.Errorf("%s: %w", proc.Name, syscall.Errno(r))
	}
	return nil
}
func nativeIPv4(ip net.IP) windows.RawSockaddrInet {
	a := windows.RawSockaddrInet{Family: windows.AF_INET}
	a.Data[0] = binary.LittleEndian.Uint32(ip.To4())
	return a
}
func nativeSockaddr(ip net.IP) windows.RawSockaddrInet {
	if ip.To4() != nil {
		return nativeIPv4(ip)
	}
	a := windows.RawSockaddrInet{Family: windows.AF_INET6}
	copy((*windows.RawSockaddrInet6)(unsafe.Pointer(&a)).Addr[:], ip.To16())
	return a
}

func nativeRouteRow(index int, destination net.IP, prefix uint8, gateway net.IP, metric uint32) windows.MibIpForwardRow2 {
	var row windows.MibIpForwardRow2
	initRoute.Call(uintptr(unsafe.Pointer(&row)))
	row.InterfaceIndex = uint32(index)
	row.DestinationPrefix.Prefix = nativeSockaddr(destination)
	row.DestinationPrefix.PrefixLength = prefix
	row.NextHop = nativeSockaddr(gateway)
	row.Metric = metric
	row.Protocol = windows.MIB_IPPROTO_NETMGMT
	return row
}
func nativeRoutes() ([]windows.MibIpForwardRow2, error) {
	return nativeRoutesForFamily(windows.AF_INET)
}

func nativeRoutesForFamily(family uint16) ([]windows.MibIpForwardRow2, error) {
	var table *windows.MibIpForwardTable2
	if err := windows.GetIpForwardTable2(family, &table); err != nil {
		return nil, err
	}
	if table == nil {
		return nil, errors.New("empty IPv4 route table")
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	if table.NumEntries > 100000 {
		return nil, errors.New("invalid IPv4 route table")
	}
	return append([]windows.MibIpForwardRow2(nil), table.Rows()...), nil
}
func nativeInterface(index int) (windows.MibIpInterfaceRow, error) {
	row := windows.MibIpInterfaceRow{Family: windows.AF_INET, InterfaceIndex: uint32(index)}
	err := windows.GetIpInterfaceEntry(&row)
	return row, err
}
func nativeMetric(index int, automatic bool, metric uint32) error {
	row, err := nativeInterface(index)
	if err != nil {
		return err
	}
	if (row.UseAutomaticMetric != 0) == automatic && (automatic || row.Metric == metric) {
		return nil
	}
	// Some Windows builds return an unspecified IPv4 site prefix as
	// UINT32_MAX. SetIpInterfaceEntry rejects it as invalid input.
	if row.SitePrefixLength > 32 {
		row.SitePrefixLength = 0
	}
	row.UseAutomaticMetric = 0
	if automatic {
		row.UseAutomaticMetric = 1
	}
	row.Metric = metric
	return nativeCall(setInterface, uintptr(unsafe.Pointer(&row)))
}
func nativeInterfaceGUID(index int) (windows.GUID, error) {
	var luid uint64
	var guid windows.GUID
	if err := nativeCall(indexToLuid, uintptr(index), uintptr(unsafe.Pointer(&luid))); err != nil {
		return guid, err
	}
	err := nativeCall(luidToGUID, uintptr(unsafe.Pointer(&luid)), uintptr(unsafe.Pointer(&guid)))
	return guid, err
}
func nativeGetDNS(index int) (string, error) {
	guid, err := nativeInterfaceGUID(index)
	if err != nil {
		return "", err
	}
	s := nativeDNSSettings{Version: 1}
	if err = nativeCall(getDNS, uintptr(unsafe.Pointer(&guid)), uintptr(unsafe.Pointer(&s))); err != nil {
		return "", err
	}
	defer freeDNS.Call(uintptr(unsafe.Pointer(&s)))
	if s.NameServer == nil {
		return "", nil
	}
	return windows.UTF16PtrToString(s.NameServer), nil
}
func nativeSetDNS(index int, servers string) error {
	guid, err := nativeInterfaceGUID(index)
	if err != nil {
		return err
	}
	value, err := windows.UTF16PtrFromString(servers)
	if err != nil {
		return err
	}
	s := nativeDNSSettings{Version: 1, Flags: 2, NameServer: value}
	return nativeCall(setDNS, uintptr(unsafe.Pointer(&guid)), uintptr(unsafe.Pointer(&s)))
}
func nativeFirewallRule(name string, operation string) (bool, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED)
	if err != nil {
		var oe *ole.OleError
		if !errors.As(err, &oe) || oe.Code() != 1 {
			return false, err
		}
	}
	defer ole.CoUninitialize()
	u, err := oleutil.CreateObject("HNetCfg.FwPolicy2")
	if err != nil {
		return false, err
	}
	defer u.Release()
	policy, err := u.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return false, err
	}
	defer policy.Release()
	rv, err := oleutil.GetProperty(policy, "Rules")
	if err != nil {
		return false, err
	}
	defer rv.Clear()
	rules := rv.ToIDispatch()
	item, err := oleutil.CallMethod(rules, "Item", name)
	exists := err == nil
	if exists {
		item.Clear()
	} else {
		var oe *ole.OleError
		if !errors.As(err, &oe) || oe.Code() != 0x80070002 {
			return false, err
		}
	}
	if operation == "status" {
		return exists, nil
	}
	if operation == "remove" {
		if !exists {
			return false, nil
		}
		v, e := oleutil.CallMethod(rules, "Remove", name)
		if e == nil {
			v.Clear()
		}
		return false, e
	}
	if exists {
		return false, nil
	}
	ru, err := oleutil.CreateObject("HNetCfg.FWRule")
	if err != nil {
		return false, err
	}
	defer ru.Release()
	rule, err := ru.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return false, err
	}
	defer rule.Release()
	for _, p := range []struct {
		name  string
		value any
	}{{"Name", name}, {"Protocol", 17}, {"RemotePorts", "443"}, {"Direction", 2}, {"Action", 0}, {"Profiles", 2147483647}, {"Enabled", true}} {
		v, e := oleutil.PutProperty(rule, p.name, p.value)
		if e != nil {
			return false, e
		}
		v.Clear()
	}
	v, err := oleutil.CallMethod(rules, "Add", rule)
	if err == nil {
		v.Clear()
	}
	return err == nil, err
}
func nativeRouteDelete(row *windows.MibIpForwardRow2) error {
	e := nativeCall(deleteRoute, uintptr(unsafe.Pointer(row)))
	if errors.Is(e, windows.ERROR_NOT_FOUND) || errors.Is(e, windows.ERROR_FILE_NOT_FOUND) {
		return nil
	}
	return e
}
func nativeDeleteTunDefaults(index int) error {
	rows, err := nativeRoutes()
	if err != nil {
		return err
	}
	for _, r := range rows {
		if int(r.InterfaceIndex) == index && r.DestinationPrefix.PrefixLength == 0 {
			if err = nativeRouteDelete(&r); err != nil {
				return err
			}
		}
	}
	return nil
}

// Two half-defaults capture global IPv6 without changing the physical
// adapter's default route or interface metric.
func nativeWindowsIPv6Capture(index int, enable bool) error {
	rows, err := nativeRoutesForFamily(windows.AF_INET6)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if int(row.InterfaceIndex) == index && row.DestinationPrefix.PrefixLength == 1 &&
			row.NextHop == nativeSockaddr(net.IPv6zero) &&
			(row.DestinationPrefix.Prefix == nativeSockaddr(net.IPv6zero) ||
				row.DestinationPrefix.Prefix == nativeSockaddr(net.ParseIP("8000::"))) {
			if err := nativeRouteDelete(&row); err != nil {
				return err
			}
		}
	}
	if !enable {
		return nil
	}
	for _, prefix := range []net.IP{net.IPv6zero, net.ParseIP("8000::")} {
		row := nativeRouteRow(index, prefix, 1, net.IPv6zero, 1)
		if err := nativeCall(createRoute, uintptr(unsafe.Pointer(&row))); err != nil {
			return err
		}
	}
	return nil
}

func nativeBypassExists(ctx *routeContext, ip string) (bool, error) {
	dest := net.ParseIP(ip)
	gw := net.ParseIP(ctx.DefaultGateway)
	if dest == nil || dest.To4() == nil || dest.IsLoopback() || gw == nil || gw.To4() == nil {
		return false, nil
	}
	rows, err := nativeRoutes()
	if err != nil {
		return false, err
	}
	for _, r := range rows {
		if int(r.InterfaceIndex) == ctx.WindowsDefaultIfIndex && r.DestinationPrefix.PrefixLength == 32 && r.DestinationPrefix.Prefix == nativeIPv4(dest) && r.NextHop == nativeIPv4(gw) {
			return true, nil
		}
	}
	return false, nil
}
func nativeCreateBypass(ctx *routeContext) error {
	ip := net.ParseIP(ctx.ServerIP)
	if ip == nil || ip.To4() == nil || ip.IsLoopback() {
		return nil
	}
	gw := net.ParseIP(ctx.DefaultGateway)
	if gw == nil || gw.To4() == nil {
		return errors.New("invalid IPv4 default gateway")
	}
	row := nativeRouteRow(ctx.WindowsDefaultIfIndex, ip, 32, gw, 1)
	e := nativeCall(createRoute, uintptr(unsafe.Pointer(&row)))
	if errors.Is(e, windows.ERROR_OBJECT_ALREADY_EXISTS) || errors.Is(e, windows.ERROR_ALREADY_EXISTS) {
		return nil
	}
	return e
}
func nativeDeleteBypass(ctx *routeContext) error {
	if ctx.WindowsNative != nil && ctx.WindowsNative.BypassPreexisting[ctx.ServerIP] {
		return nil
	}
	ip := net.ParseIP(ctx.ServerIP)
	if ip == nil || ip.To4() == nil || ip.IsLoopback() {
		return nil
	}
	gw := net.ParseIP(ctx.DefaultGateway)
	if gw == nil || gw.To4() == nil {
		return errors.New("invalid IPv4 default gateway")
	}
	row := nativeRouteRow(ctx.WindowsDefaultIfIndex, ip, 32, gw, 1)
	return nativeRouteDelete(&row)
}
func nativeBestDefault() (int, error) {
	rows, err := nativeRoutes()
	if err != nil {
		return 0, err
	}
	best := uint64(^uint64(0))
	idx := 0
	for _, r := range rows {
		if r.DestinationPrefix.PrefixLength != 0 {
			continue
		}
		i, e := nativeInterface(int(r.InterfaceIndex))
		if e != nil || i.Connected == 0 {
			continue
		}
		score := uint64(r.Metric) + uint64(i.Metric)
		if score < best {
			best = score
			idx = int(r.InterfaceIndex)
		}
	}
	if idx == 0 {
		return 0, errors.New("no usable IPv4 default route")
	}
	return idx, nil
}

// The native path is selected only when all required APIs are available and
// the exact pre-change state has been captured. A failure after the durable
// checkpoint is never replayed through the PowerShell fallback.
func setupNativeWindowsRoutes(operation context.Context, ctx *routeContext, tun TunSettings, prepared func(*routeContext) error, logf func(string)) (bool, error) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return false, nil
	}
	for _, proc := range []*windows.LazyProc{initRoute, createRoute, deleteRoute, setInterface} {
		if proc.Find() != nil {
			return false, nil
		}
	}
	dns := tun.MapDNSEnabled && ctx.DNSOverrideAddress != ""
	if dns {
		for _, proc := range []*windows.LazyProc{indexToLuid, luidToGUID, getDNS, setDNS, freeDNS} {
			if proc.Find() != nil {
				return false, nil
			}
		}
	}
	saved := &nativeWindowsRouteState{DNSConfigured: dns, BypassPreexisting: map[string]bool{}}
	existed, e := nativeBypassExists(ctx, ctx.ServerIP)
	if e != nil {
		return false, nil
	}
	saved.BypassPreexisting[ctx.ServerIP] = existed
	if dns {
		tr, err := nativeInterface(ctx.TunIndex)
		if err != nil {
			return false, nil
		}
		pr, err := nativeInterface(ctx.WindowsDefaultIfIndex)
		if err != nil {
			return false, nil
		}
		saved.TunAutomatic = tr.UseAutomaticMetric != 0
		saved.TunMetric = tr.Metric
		saved.PhysicalAutomatic = pr.UseAutomaticMetric != 0
		saved.PhysicalMetric = pr.Metric
		saved.DNS, err = nativeGetDNS(ctx.TunIndex)
		if err != nil {
			if logf != nil {
				logf("[route] native DNS snapshot unavailable: " + err.Error())
			}
			return false, nil
		}
	}
	if tun.BlockQUIC {
		exists, err := nativeFirewallRule(ctx.WindowsFirewallRule, "status")
		if err != nil {
			if logf != nil {
				logf("[route] native firewall API unavailable: " + err.Error())
			}
			return false, nil
		}
		saved.RemoveFirewall = !exists
	}
	if err := operation.Err(); err != nil {
		return true, err
	}
	ctx.WindowsNative = saved
	if prepared != nil {
		if err := prepared(ctx); err != nil {
			ctx.WindowsNative = nil
			return true, err
		}
	}
	if err := nativeCreateBypass(ctx); err != nil {
		return true, err
	}
	if dns {
		if err := nativeSetDNS(ctx.TunIndex, ctx.DNSOverrideAddress); err != nil {
			return true, err
		}
		if err := nativeMetric(ctx.TunIndex, false, 1); err != nil {
			return true, err
		}
		if err := nativeMetric(ctx.WindowsDefaultIfIndex, false, 5000); err != nil {
			return true, err
		}
		if flushDNS.Find() == nil {
			flushDNS.Call()
		}
	}
	if err := nativeDeleteTunDefaults(ctx.TunIndex); err != nil {
		return true, err
	}
	row := nativeRouteRow(ctx.TunIndex, net.IPv4zero, 0, net.IPv4zero, 1)
	if err := nativeCall(createRoute, uintptr(unsafe.Pointer(&row))); err != nil {
		return true, err
	}
	if err := nativeWindowsIPv6Capture(ctx.TunIndex, true); err != nil {
		return true, err
	}
	if saved.RemoveFirewall {
		if _, err := nativeFirewallRule(ctx.WindowsFirewallRule, "add"); err != nil {
			return true, err
		}
	}
	idx, err := nativeBestDefault()
	if err != nil {
		return true, err
	}
	if idx != ctx.TunIndex {
		return true, fmt.Errorf("native IPv4 default route is still on interface %d", idx)
	}
	if logf != nil {
		logf("[route] Windows IP Helper and firewall APIs configured")
	}
	return true, operation.Err()
}
func teardownNativeWindowsRoutes(ctx *routeContext, logf func(string)) error {
	s := ctx.WindowsNative
	if s == nil {
		return errors.New("missing native route checkpoint")
	}
	// Restore the physical route metric before removing the tunnel route.
	// If an operation fails leave the checkpoint available for a retry.
	if s.DNSConfigured {
		if err := nativeMetric(ctx.WindowsDefaultIfIndex, s.PhysicalAutomatic, s.PhysicalMetric); err != nil {
			return err
		}
		// A crash can remove the ephemeral Wintun adapter before startup
		// recovery. Only restore its settings if the adapter still exists.
		if _, err := net.InterfaceByIndex(int(ctx.TunIndex)); err == nil {
			if err := nativeSetDNS(ctx.TunIndex, s.DNS); err != nil && !errors.Is(err, windows.ERROR_NOT_FOUND) && !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
				return err
			}
			if err := nativeMetric(ctx.TunIndex, s.TunAutomatic, s.TunMetric); err != nil && !errors.Is(err, windows.ERROR_NOT_FOUND) && !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
				return err
			}
		}
		if flushDNS.Find() == nil {
			flushDNS.Call()
		}
	}
	if err := nativeDeleteTunDefaults(ctx.TunIndex); err != nil {
		return err
	}
	if err := nativeWindowsIPv6Capture(ctx.TunIndex, false); err != nil {
		return err
	}
	if err := nativeDeleteBypass(ctx); err != nil {
		return err
	}
	if s.RemoveFirewall {
		if _, err := nativeFirewallRule("Connect Block QUIC (UDP/443)", "remove"); err != nil {
			return err
		}
	}
	idx, err := nativeBestDefault()
	if err != nil {
		gw := net.ParseIP(ctx.DefaultGateway)
		if gw == nil || gw.To4() == nil {
			return err
		}
		row := nativeRouteRow(ctx.WindowsDefaultIfIndex, net.IPv4zero, 0, gw, 25)
		if e := nativeCall(createRoute, uintptr(unsafe.Pointer(&row))); e != nil {
			return errors.Join(err, e)
		}
		idx, err = nativeBestDefault()
		if err != nil {
			return err
		}
	}
	if idx == ctx.TunIndex {
		return errors.New("physical default route was not restored")
	}
	if logf != nil {
		logf("[route] Windows native routes, DNS and firewall restored")
	}
	return nil
}

func switchNativeWindowsHostRoute(route *routeContext, ip string, add bool) error {
	clone := *route
	clone.ServerIP = ip
	if add {
		exists, err := nativeBypassExists(route, ip)
		if err != nil {
			return err
		}
		if route.WindowsNative.BypassPreexisting == nil {
			route.WindowsNative.BypassPreexisting = map[string]bool{}
		}
		route.WindowsNative.BypassPreexisting[ip] = exists
		return nativeCreateBypass(&clone)
	}
	return nativeDeleteBypass(&clone)
}
