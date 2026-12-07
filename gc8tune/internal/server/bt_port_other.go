//go:build !windows

package server

// systemBluetoothPorts says nothing about Bluetooth on systems other than
// Windows: the program reads the direction of a Bluetooth port only from
// the device records of Windows.
func systemBluetoothPorts() btInventory { return btInventory{} }
