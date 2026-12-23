//go:build linux && !android

package wg

import (
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"strings"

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
			if p.Bits() == 128 {
				return n.ensureRule(p)
			}
			return nil
		}
	}
	return fmt.Errorf("rota %s não persistiu (link index %d)", cidr, link.Attrs().Index)
}

// rulePref fica abaixo do 5270 que o tailscale instala
// (`ip -6 rule ... lookup 52`). Sem a regra, um ip_fixo que cai no
// range fd7a:115c:a1e0::/48 é desviado para tailscale0 e a resposta
// sai pela interface errada — o túnel WG fica assíncrico (RX=0).
const rulePref = 5200

// ensureRule cria `ip -6 rule add to <prefix> lookup main pref 5200`
// para rotas /128 de membros. Garante que o destino consulta a tabela
// main (onde mora a rota via stahc*) antes do catch-all do tailscale
// (rule 5270 → tabela 52). Sem ela, ip_fixo no range fd7a:115c:a1e0::/48
// sai por tailscale0 e o túnel WG fica assíncrono.
//
// Usa iproute2 em vez de netlink.RuleAdd: a lib serializa a tabela em
// rtm_table em vez de FRA_TABLE e o kernel rejeita com EINVAL.
// Idempotente — "File exists" é sucesso.
func (n *Node) ensureRule(p netip.Prefix) error {
	cmd := exec.Command("ip", "-6", "rule", "add",
		"to", p.String(), "lookup", "main", "pref", fmt.Sprint(rulePref))
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	// Regra já existente (msg varia com locale) — confirma via show.
	show := exec.Command("ip", "-6", "rule", "show", "to", p.String())
	if sout, serr := show.CombinedOutput(); serr == nil &&
		strings.Contains(string(sout), fmt.Sprintf("%d:", rulePref)) &&
		strings.Contains(string(sout), "lookup main") {
		return nil
	}
	return fmt.Errorf("ip rule add %s: %v: %s", p, err, strings.TrimSpace(string(out)))
}
