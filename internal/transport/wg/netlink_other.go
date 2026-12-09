//go:build !linux

package wg

// Stub — Configure via netlink só existe no Linux por ora.
func (n *Node) Configure(addrCIDR string, routes []string) error {
	return errNotSupported
}

// Stub — AddRoute via netlink só existe no Linux por ora.
func (n *Node) AddRoute(cidr string) error {
	return errNotSupported
}
