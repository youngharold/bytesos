package windows

import (
	"fmt"
	"io"
)

// What the numbers of the most frequent blue screens stand for, and where to look first
var stops = map[int64][2]string{
	0x01:       {"APC_INDEX_MISMATCH", "a driver"},
	0x0a:       {"IRQL_NOT_LESS_OR_EQUAL", "a driver, or the memory"},
	0x1a:       {"MEMORY_MANAGEMENT", "the memory"},
	0x1e:       {"KMODE_EXCEPTION_NOT_HANDLED", "a driver"},
	0x24:       {"NTFS_FILE_SYSTEM", "the disk"},
	0x3b:       {"SYSTEM_SERVICE_EXCEPTION", "a driver"},
	0x4e:       {"PFN_LIST_CORRUPT", "the memory"},
	0x50:       {"PAGE_FAULT_IN_NONPAGED_AREA", "a driver, or the memory"},
	0x74:       {"BAD_SYSTEM_CONFIG_INFO", "the registry"},
	0x77:       {"KERNEL_STACK_INPAGE_ERROR", "the disk"},
	0x7a:       {"KERNEL_DATA_INPAGE_ERROR", "the disk or its cable"},
	0x7b:       {"INACCESSIBLE_BOOT_DEVICE", "the setting for the disk in the BIOS, or its driver"},
	0x7e:       {"SYSTEM_THREAD_EXCEPTION_NOT_HANDLED", "a driver"},
	0x7f:       {"UNEXPECTED_KERNEL_MODE_TRAP", "the memory, or heat"},
	0x9c:       {"MACHINE_CHECK_EXCEPTION", "the hardware"},
	0x9f:       {"DRIVER_POWER_STATE_FAILURE", "a driver, when it goes to sleep or wakes up"},
	0xa0:       {"INTERNAL_POWER_ERROR", "sleeping and waking up"},
	0x8e:       {"KERNEL_MODE_EXCEPTION_NOT_HANDLED", "a driver, or the memory"},
	0xbe:       {"ATTEMPTED_WRITE_TO_READONLY_MEMORY", "a driver"},
	0xc2:       {"BAD_POOL_CALLER", "a driver"},
	0xc4:       {"DRIVER_VERIFIER_DETECTED_VIOLATION", "a driver that was being tested"},
	0xc5:       {"DRIVER_CORRUPTED_EXPOOL", "a driver"},
	0xd1:       {"DRIVER_IRQL_NOT_LESS_OR_EQUAL", "a driver, often the one of the network"},
	0xea:       {"THREAD_STUCK_IN_DEVICE_DRIVER", "the graphics card or its driver"},
	0xef:       {"CRITICAL_PROCESS_DIED", "the files of Windows, or the disk"},
	0xf4:       {"CRITICAL_OBJECT_TERMINATION", "the disk or its cable"},
	0xfc:       {"ATTEMPTED_EXECUTE_OF_NOEXECUTE_MEMORY", "a driver"},
	0x101:      {"CLOCK_WATCHDOG_TIMEOUT", "the processor, or its power"},
	0x109:      {"CRITICAL_STRUCTURE_CORRUPTION", "the memory, or a driver"},
	0x116:      {"VIDEO_TDR_FAILURE", "the graphics card or its driver"},
	0x117:      {"VIDEO_TDR_TIMEOUT_DETECTED", "the graphics card or its driver"},
	0x124:      {"WHEA_UNCORRECTABLE_ERROR", "the hardware: processor, heat or power"},
	0x133:      {"DPC_WATCHDOG_VIOLATION", "a driver, or an SSD with old firmware"},
	0x139:      {"KERNEL_SECURITY_CHECK_FAILURE", "a driver, or the memory"},
	0x154:      {"UNEXPECTED_STORE_EXCEPTION", "the disk, or the memory"},
	0x1000007e: {"SYSTEM_THREAD_EXCEPTION_NOT_HANDLED", "a driver"},
	0x1000008e: {"KERNEL_MODE_EXCEPTION_NOT_HANDLED", "a driver, or the memory"},
	0xc000021a: {"WINLOGON_FATAL_ERROR", "the files of Windows"},
	0xc0000218: {"STATUS_CANNOT_LOAD_REGISTRY_FILE", "the registry, or the disk"},
}

// stopName gives a number its name, and where to look first
func stopName(code int64) (name, look string) {
	s, ok := stops[code]
	if !ok {
		return fmt.Sprintf("0x%X", code), ""
	}
	return fmt.Sprintf("0x%X, %s", code, s[0]), s[1]
}

// dumpCode is the number of the blue screen that a file from C:\Windows\Minidump is about
func dumpCode(r io.ReaderAt) (code int64, err error) {
	defer sound(&err)
	b := make(raw, 64)
	if _, err := r.ReadAt(b, 0); err != nil {
		return 0, err
	}
	switch string(b[:8]) {
	case "PAGEDU64":
		return b.u32(0x38), nil
	case "PAGEDUMP":
		return b.u32(0x28), nil
	}
	return 0, fmt.Errorf("%w: no record of a blue screen", errBroken)
}
