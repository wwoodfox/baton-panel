package interfaces

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSnapshotReadsNetworkAndUSBInterfaces(t *testing.T) {
	root := t.TempDir()
	netRoot := filepath.Join(root, "class", "net")
	usbRoot := filepath.Join(root, "bus", "usb", "devices")
	writeFile(t, filepath.Join(netRoot, "wwan1", "address"), "02:11:22:33:44:55\n")
	writeFile(t, filepath.Join(netRoot, "wwan1", "operstate"), "up\n")
	writeFile(t, filepath.Join(netRoot, "wwan1", "carrier"), "1\n")
	writeFile(t, filepath.Join(netRoot, "wwan1", "mtu"), "1500\n")
	writeFile(t, filepath.Join(netRoot, "wwan1", "statistics", "rx_bytes"), "1234\n")
	writeFile(t, filepath.Join(netRoot, "wwan1", "statistics", "tx_bytes"), "5678\n")
	writeFile(t, filepath.Join(netRoot, "lo", "address"), "00:00:00:00:00:00\n")
	writeFile(t, filepath.Join(netRoot, "lo", "operstate"), "unknown\n")
	writeFile(t, filepath.Join(netRoot, "lo", "mtu"), "65536\n")

	writeFile(t, filepath.Join(usbRoot, "1-1", "idVendor"), "2c7c\n")
	writeFile(t, filepath.Join(usbRoot, "1-1", "idProduct"), "0125\n")
	writeFile(t, filepath.Join(usbRoot, "1-1", "manufacturer"), "Quectel\n")
	writeFile(t, filepath.Join(usbRoot, "1-1", "product"), "EC25 LTE Modem\n")
	writeFile(t, filepath.Join(usbRoot, "1-1", "busnum"), "001\n")
	writeFile(t, filepath.Join(usbRoot, "1-1", "devnum"), "004\n")
	if err := os.Symlink("/sys/bus/usb/drivers/qmi_wwan", filepath.Join(usbRoot, "1-1", "driver")); err != nil {
		t.Fatalf("create driver symlink: %v", err)
	}

	svc := NewService(
		WithNetRoot(netRoot),
		WithUSBRoot(usbRoot),
		WithRunner(func(name string, args ...string) ([]byte, error) {
			switch {
			case name == "ip" && len(args) == 3 && args[0] == "-j" && args[1] == "addr":
				return []byte(`[
					{"ifname":"wwan1","addr_info":[{"family":"inet","local":"10.33.0.2","prefixlen":30},{"family":"inet6","local":"fe80::1","prefixlen":64}]},
					{"ifname":"lo","addr_info":[{"family":"inet","local":"127.0.0.1","prefixlen":8}]}
				]`), nil
			case name == "ip" && len(args) == 3 && args[0] == "route" && args[1] == "show":
				return []byte("default via 10.33.0.1 dev wwan1 proto dhcp src 10.33.0.2\n"), nil
			default:
				t.Fatalf("unexpected command: %s %v", name, args)
				return nil, nil
			}
		}),
	)

	got, err := svc.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}

	if len(got.Network) != 2 {
		t.Fatalf("len(Network) = %d, want 2", len(got.Network))
	}
	wwan := got.Network[0]
	if wwan.Name != "wwan1" || wwan.Type != "cellular" || !wwan.Up || !wwan.Carrier || !wwan.DefaultRoute {
		t.Fatalf("wwan summary = %+v, want cellular up carrier default", wwan)
	}
	if wwan.MAC != "02:11:22:33:44:55" || wwan.MTU != 1500 || wwan.RXBytes != 1234 || wwan.TXBytes != 5678 {
		t.Fatalf("wwan counters = %+v", wwan)
	}
	if len(wwan.IPv4) != 1 || wwan.IPv4[0] != "10.33.0.2/30" {
		t.Fatalf("wwan IPv4 = %v, want 10.33.0.2/30", wwan.IPv4)
	}
	if len(wwan.IPv6) != 1 || wwan.IPv6[0] != "fe80::1/64" {
		t.Fatalf("wwan IPv6 = %v, want fe80::1/64", wwan.IPv6)
	}

	if len(got.USB) != 1 {
		t.Fatalf("len(USB) = %d, want 1", len(got.USB))
	}
	usb := got.USB[0]
	if usb.Bus != "001" || usb.Device != "004" || usb.VendorID != "2c7c" || usb.ProductID != "0125" {
		t.Fatalf("usb IDs = %+v", usb)
	}
	if usb.Manufacturer != "Quectel" || usb.Product != "EC25 LTE Modem" || usb.Driver != "qmi_wwan" {
		t.Fatalf("usb details = %+v", usb)
	}
}

func TestSnapshotFollowsSysfsSymlinkEntries(t *testing.T) {
	root := t.TempDir()
	netRoot := filepath.Join(root, "class", "net")
	netDevice := filepath.Join(root, "devices", "net", "wwan1")
	writeFile(t, filepath.Join(netDevice, "address"), "02:aa:bb:cc:dd:ee\n")
	writeFile(t, filepath.Join(netDevice, "operstate"), "up\n")
	writeFile(t, filepath.Join(netDevice, "mtu"), "1500\n")
	writeFile(t, filepath.Join(netDevice, "statistics", "rx_bytes"), "100\n")
	writeFile(t, filepath.Join(netDevice, "statistics", "tx_bytes"), "200\n")
	if err := os.MkdirAll(netRoot, 0o755); err != nil {
		t.Fatalf("mkdir net root: %v", err)
	}
	if err := os.Symlink(netDevice, filepath.Join(netRoot, "wwan1")); err != nil {
		t.Fatalf("symlink net device: %v", err)
	}

	usbRoot := filepath.Join(root, "bus", "usb", "devices")
	usbDevice := filepath.Join(root, "devices", "usb", "1-1")
	writeFile(t, filepath.Join(usbDevice, "idVendor"), "1d6b\n")
	writeFile(t, filepath.Join(usbDevice, "idProduct"), "0002\n")
	writeFile(t, filepath.Join(usbDevice, "product"), "USB Hub\n")
	if err := os.MkdirAll(usbRoot, 0o755); err != nil {
		t.Fatalf("mkdir usb root: %v", err)
	}
	if err := os.Symlink(usbDevice, filepath.Join(usbRoot, "1-1")); err != nil {
		t.Fatalf("symlink usb device: %v", err)
	}

	svc := NewService(
		WithNetRoot(netRoot),
		WithUSBRoot(usbRoot),
		WithRunner(func(name string, args ...string) ([]byte, error) {
			switch {
			case name == "ip" && len(args) == 3 && args[0] == "-j" && args[1] == "addr":
				return []byte(`[{"ifname":"wwan1","addr_info":[{"family":"inet","local":"10.0.0.2","prefixlen":24}]}]`), nil
			case name == "ip" && len(args) == 3 && args[0] == "route" && args[1] == "show":
				return []byte(""), nil
			default:
				t.Fatalf("unexpected command: %s %v", name, args)
				return nil, nil
			}
		}),
	)

	got, err := svc.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(got.Network) != 1 || got.Network[0].Name != "wwan1" {
		t.Fatalf("Network = %+v, want symlinked wwan1", got.Network)
	}
	if len(got.USB) != 1 || got.USB[0].Path != "1-1" {
		t.Fatalf("USB = %+v, want symlinked USB device", got.USB)
	}
}

func writeFile(t *testing.T, path string, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
