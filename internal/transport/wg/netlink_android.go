//go:build android

package wg

// No Android quem configura endereço/rotas é o VpnService.Builder
// (lado Java, antes do establish()) — netlink não existe para apps.
// Configure/AddRoute são no-op: as rotas dos peers precisam entrar no
// Builder.addRoute() no momento do establish (hot-add de peers novos
// exige refazer o túnel — limitação conhecida do VpnService).
func (n *Node) Configure(addrCIDR string, routes []string) error {
	return nil
}

func (n *Node) AddRoute(cidr string) error {
	return nil
}
