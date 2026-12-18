//go:build linux

package hw

import (
	"os"
	"strings"
)

// collectSignals — sinais estáveis do Linux (docs/protocolo.md §3.2):
// product_uuid, board_serial, machine-id, serial de disco (secundário).
func collectSignals(plat string) map[string]string {
	s := map[string]string{}
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}

	if v := read("/sys/class/dmi/id/product_uuid"); v != "" && !strings.EqualFold(v, "00000000-0000-0000-0000-000000000000") {
		s["product_uuid"] = v
	}
	if v := read("/sys/class/dmi/id/board_serial"); v != "" {
		s["board_serial"] = v
	}
	if v := read("/etc/machine-id"); v != "" {
		s["machine_id"] = v
	}
	// MAC primário como sinal fraco (auxiliar no matching 2-de-3).
	if v := primaryMAC(); v != "" {
		s["mac"] = v
	}
	return s
}

// vmEvidence detecta hipervisor via DMI sys_vendor/product_name e
// flag /sys/hypervisor (docs/protocolo.md §3.4).
func vmEvidence() []byte {
	vendors := []string{}
	for _, p := range []string{
		"/sys/class/dmi/id/sys_vendor",
		"/sys/class/dmi/id/product_name",
		"/sys/class/dmi/id/chassis_vendor",
	} {
		if b, err := os.ReadFile(p); err == nil {
			vendors = append(vendors, strings.ToLower(strings.TrimSpace(string(b))))
		}
	}
	blob := strings.Join(vendors, "|")
	vmHints := []string{"qemu", "vmware", "virtualbox", "vbox", "xen", "kvm", "microsoft corporation", "parallels", "bochs", "bhyve"}
	for _, h := range vmHints {
		if strings.Contains(blob, h) {
			return []byte(h)
		}
	}
	// /sys/hypervisor existe em guests Xen/KVM com drivers.
	if _, err := os.Stat("/sys/hypervisor/type"); err == nil {
		if b, err := os.ReadFile("/sys/hypervisor/type"); err == nil {
			return []byte(strings.TrimSpace(string(b)))
		}
	}
	return nil
}

// primaryMAC retorna o MAC da primeira interface não-loopback.
func primaryMAC() string {
	ifaces, err := os.ReadDir("/sys/class/net")
	if err != nil {
		return ""
	}
	for _, it := range ifaces {
		name := it.Name()
		if name == "lo" || strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "veth") || strings.HasPrefix(name, "br-") {
			continue
		}
		if b, err := os.ReadFile("/sys/class/net/" + name + "/address"); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return ""
}
