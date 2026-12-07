//go:build windows

package server

import (
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// portsClass is the device setup class of serial and parallel ports
// ("Ports (COM & LPT)").
var portsClass = windows.GUID{Data1: 0x4d36e978, Data2: 0xe325, Data3: 0x11ce, Data4: [8]byte{0xbf, 0xc1, 0x08, 0x00, 0x2b, 0xe1, 0x03, 0x18}}

// maxPortDevices bounds the walk through the present ports.
const maxPortDevices = 256

// systemBluetoothPorts returns, by COM port name, what the device instance
// ids of the ports present say about Bluetooth (parseBluetoothInstance). A
// port whose id says nothing about Bluetooth is left out, and so is every
// port when Windows cannot be asked. Nothing is opened or sent: the ids and
// port names are read from the device setup records.
func systemBluetoothPorts() map[string]btPort {
	set, err := windows.SetupDiGetClassDevsEx(&portsClass, "", 0, windows.DIGCF_PRESENT, 0, "")
	if err != nil {
		return nil
	}
	defer set.Close()
	out := map[string]btPort{}
	for i := 0; i < maxPortDevices; i++ {
		data, err := set.EnumDeviceInfo(i)
		if err != nil {
			break
		}
		id, err := set.DeviceInstanceID(data)
		if err != nil {
			continue
		}
		bt, ok := parseBluetoothInstance(id)
		if !ok {
			continue
		}
		h, err := set.OpenDevRegKey(data, windows.DICS_FLAG_GLOBAL, 0, windows.DIREG_DEV, windows.KEY_READ)
		if err != nil {
			continue
		}
		k := registry.Key(h)
		name, _, err := k.GetStringValue("PortName")
		k.Close()
		if err != nil || name == "" {
			continue
		}
		out[name] = bt
	}
	return out
}
