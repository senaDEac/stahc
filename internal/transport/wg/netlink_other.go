//go:build !linux

package wg

// Stub — Configure via netlink só existe no Linux por ora.
func (n *Node) Configure(addrCIDR string, routes []string) error {
	return errNotSupported
}
