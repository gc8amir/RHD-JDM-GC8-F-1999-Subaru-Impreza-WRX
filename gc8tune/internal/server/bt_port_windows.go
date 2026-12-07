//go:build windows

package server

import (
	"errors"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// portsClass is the device setup class of serial and parallel ports
// ("Ports (COM & LPT)").
var portsClass = windows.GUID{Data1: 0x4d36e978, Data2: 0xe325, Data3: 0x11ce, Data4: [8]byte{0xbf, 0xc1, 0x08, 0x00, 0x2b, 0xe1, 0x03, 0x18}}

// maxPortDevices bounds the walk through the present ports. A walk that
// reaches it is cut short, and what it read is incomplete.
const maxPortDevices = 256

// errTooManyPorts ends a walk through more present ports than
// maxPortDevices.
var errTooManyPorts = errors.New("more present ports than the walk reads")

// systemBluetoothPorts reads, from the device setup records of the ports
// present, which belong to Windows' own Bluetooth serial service
// (parseBluetoothInstance), the port name of each, and whether every record
// could be read (readBluetoothRecords). Windows ends the walk with ERROR_NO_MORE_ITEMS
// (Microsoft's documentation of SetupDiEnumDeviceInfo); any other error
// cuts it short. Where Windows cannot be asked, known is false. Nothing is
// opened or sent: the ids and port names are read from the records.
func systemBluetoothPorts() btInventory {
	set, err := windows.SetupDiGetClassDevsEx(&portsClass, "", 0, windows.DIGCF_PRESENT, 0, "")
	if err != nil {
		return btInventory{}
	}
	defer set.Close()
	var records []portRecord
	var end error
	for i := 0; ; i++ {
		data, err := set.EnumDeviceInfo(i)
		if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
			break
		}
		if err != nil {
			end = err
			break
		}
		if i == maxPortDevices {
			end = errTooManyPorts
			break
		}
		var r portRecord
		r.id, r.idErr = set.DeviceInstanceID(data)
		if r.idErr == nil {
			// The name of every port is read, not only of those of the
			// Bluetooth serial service: a name another record gives too
			// leaves it unknown which device the port leads to
			// (readBluetoothRecords). A port of another device for which
			// Windows keeps no name gives none.
			r.name, r.nameErr = portName(set, data)
			if r.nameErr != nil && !isBluetoothInstance(r.id) && noName(r.nameErr) {
				r.name, r.nameErr = "", nil
			}
		}
		records = append(records, r)
	}
	return readBluetoothRecords(records, end)
}

// noName says whether err, from portName, says that Windows keeps no port
// name for the device: its device key or the value is not there.
func noName(err error) bool {
	return errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_KEY_DOES_NOT_EXIST)
}

// portName reads the COM port name Windows keeps for a device.
func portName(set windows.DevInfo, data *windows.DevInfoData) (string, error) {
	h, err := set.OpenDevRegKey(data, windows.DICS_FLAG_GLOBAL, 0, windows.DIREG_DEV, windows.KEY_READ)
	if err != nil {
		return "", err
	}
	k := registry.Key(h)
	defer k.Close()
	name, _, err := k.GetStringValue("PortName")
	return name, err
}
