package main

import "golang.org/x/sys/windows/registry"

func deleteTestKey() error {
	return registry.DeleteKey(registry.LOCAL_MACHINE, `SOFTWARE\BytesOS helper test`)
}
