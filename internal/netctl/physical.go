package netctl

import "sync/atomic"

var physicalIPv4 atomic.Uint32
var physicalIPv6 atomic.Uint32

// SetPhysicalInterfaceIndices selects the physical interfaces used for outbound
// sockets while a full-tunnel route is installed. A zero index disables binding
// for that address family. Call it before starting the tunnel and reset it only
// after host routes have been restored.
func SetPhysicalInterfaceIndices(ipv4, ipv6 uint32) {
	physicalIPv4.Store(ipv4)
	physicalIPv6.Store(ipv6)
}

func physicalInterfaceIndices() (uint32, uint32) {
	return physicalIPv4.Load(), physicalIPv6.Load()
}
