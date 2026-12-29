package core

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"
)

type trafficSampleState struct {
	lastTx        uint64
	lastRx        uint64
	lastAt        time.Time
	lastDirectDec uint64
	lastProxyDec  uint64

	coreTrafficActive   bool
	coreTrafficFile     string
	coreLastDirectTx    uint64
	coreLastDirectRx    uint64
	coreLastProxyTx     uint64
	coreLastProxyRx     uint64
	coreLastTrafficAt   time.Time
	coreLastTrafficSeen bool
}

func lookupInterfaceCounters(name string) (uint64, uint64, bool) {
	counters, err := gnet.IOCounters(true)
	if err != nil {
		return 0, 0, false
	}
	name = strings.TrimSpace(strings.ToLower(name))
	for _, c := range counters {
		if strings.ToLower(c.Name) == name {
			return c.BytesSent, c.BytesRecv, true
		}
	}
	return 0, 0, false
}

func topConnections(m map[string]*ActiveConnection, max int) []ActiveConnection {
	if max <= 0 {
		max = 200
	}
	out := make([]ActiveConnection, 0, len(m))
	for _, v := range m {
		if v == nil {
			continue
		}
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].LastSeen.After(out[j].LastSeen)
	})
	if len(out) > max {
		out = out[:max]
	}
	return out
}

// A socket snapshot is authoritative for established TCP connections of both
// engines. Multiplexed tunnel destinations and connectionless UDP endpoints
// are not exposed by the OS: never infer a route or destination from a log.
func liveCoreConnections(pid int, now time.Time) (map[string]*ActiveConnection, error) {
	out := map[string]*ActiveConnection{}
	if pid <= 0 {
		return out, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	rows, err := gnet.ConnectionsPidWithContext(ctx, "tcp", int32(pid))
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		if row.Status != "ESTABLISHED" || row.Raddr.Port == 0 || row.Raddr.IP == "" {
			continue
		}
		source := net.JoinHostPort(row.Laddr.IP, strconv.FormatUint(uint64(row.Laddr.Port), 10))
		destination := net.JoinHostPort(row.Raddr.IP, strconv.FormatUint(uint64(row.Raddr.Port), 10))
		id := fmt.Sprintf("%d|tcp|%s|%s", pid, source, destination)
		out[id] = &ActiveConnection{ID: id, Network: "TCP", Source: source, Destination: destination, LastSeen: now}
	}
	return out, nil
}
