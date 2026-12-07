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

// systemBluetoothPorts reads, from the device setup records of the ports
// present, which belong to Windows' own Bluetooth serial service
// (parseBluetoothInstance), the port name of each, and whether every record
// could be read (walkPortRecords, readBluetoothRecords). Windows ends the
// walk with ERROR_NO_MORE_ITEMS (Microsoft's documentation of
// SetupDiEnumDeviceInfo); any other error cuts it short. Where Windows
// cannot be asked, known is false. Nothing is opened or sent: the ids and
// port names are read from the records.
func systemBluetoothPorts() btInventory {
	set, err := windows.SetupDiGetClassDevsEx(&portsClass, "", 0, windows.DIGCF_PRESENT, 0, "")
	if err != nil {
		return btInventory{}
	}
	defer set.Close()
	var data *windows.DevInfoData
	records, end := walkPortRecords(portRecordSource{
		next: func(i int) (bool, error) {
			var err error
			data, err = set.EnumDeviceInfo(i)
			if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
				return false, nil
			}
			return err == nil, err
		},
		id:     func() (string, error) { return set.DeviceInstanceID(data) },
		name:   func() (string, error) { return portName(set, data) },
		noName: noName,
	})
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
