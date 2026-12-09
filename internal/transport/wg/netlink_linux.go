//go:build linux

package wg

import (
	"fmt"
	"net"
	"net/netip"

	"github.com/vishvananda/netlink"
)

// Configure aplica endereço IPv6 e rotas na interface TUN via netlink.
// addrCIDR: "fd00:57ac::1/128". routes: prefixes CIDR roteados via a iface.
func (n *Node) Configure(addrCIDR string, routes []string) error {
	link, err := netlink.LinkByName(n.name)
	if err != nil {
		return fmt.Errorf("link %s: %w", n.name, err)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		return fmt.Errorf("link up: %w", err)
	}

	addr, err := netip.ParsePrefix(addrCIDR)
	if err != nil {
		return fmt.Errorf("addr inválido: %w", err)
	}
	ip16 := addr.Addr().As16()
	la := &netlink.Addr{
		IPNet: &net.IPNet{IP: ip16[:], Mask: net.CIDRMask(addr.Bits(), 128)},
	}
	if err := netlink.AddrAdd(link, la); err != nil {
		return fmt.Errorf("addr add: %w", err)
	}

	for _, r := range routes {
		if err := n.AddRoute(r); err != nil {
			return err
		}
	}
	return nil
}

// AddRoute adiciona (ou substitui) uma rota CIDR via a interface do nó.
// Usado no configure inicial e no hot-add de peers via PEER_EXCHANGE.
func (n *Node) AddRoute(cidr string) error {
	link, err := netlink.LinkByName(n.name)
	if err != nil {
		return fmt.Errorf("link %s: %w", n.name, err)
	}
	p, err := netip.ParsePrefix(cidr)
	if err != nil {
		return fmt.Errorf("rota inválida %q: %w", cidr, err)
	}
	raw := p.Addr().As16()
	route := &netlink.Route{
		Dst:       &net.IPNet{IP: raw[:], Mask: net.CIDRMask(p.Bits(), 128)},
		LinkIndex: link.Attrs().Index,
	}
	if err := netlink.RouteReplace(route); err != nil {
		return fmt.Errorf("route %s: %w", cidr, err)
	}
	// Verifica se a rota persistiu
	routes, err := netlink.RouteListFiltered(netlink.FAMILY_V6,
		&netlink.Route{LinkIndex: link.Attrs().Index}, netlink.RT_FILTER_OIF)
	if err != nil {
		return fmt.Errorf("route list: %w", err)
	}
	for _, rt := range routes {
		if rt.Dst != nil && rt.Dst.String() == p.String() {
			return nil
		}
	}
	return fmt.Errorf("rota %s não persistiu (link index %d)", cidr, link.Attrs().Index)
}
