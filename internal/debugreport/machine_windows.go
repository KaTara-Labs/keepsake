package debugreport

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	ntdll                = syscall.NewLazyDLL("ntdll.dll")
	globalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	getProcessMemoryInfo = kernel32.NewProc("K32GetProcessMemoryInfo")
	getProcessIoCounters = kernel32.NewProc("GetProcessIoCounters")
	getCurrentProcess    = kernel32.NewProc("GetCurrentProcess")
	rtlGetVersion        = ntdll.NewProc("RtlGetVersion")
)

// osVersionInfo is OSVERSIONINFOW.
type osVersionInfo struct {
	size, major, minor, build, platform uint32
	servicePack                         [128]uint16
}

func osVersion() string {
	v := osVersionInfo{}
	v.size = uint32(unsafe.Sizeof(v))
	if rtlGetVersion.Find() != nil {
		return ""
	}
	if r, _, _ := rtlGetVersion.Call(uintptr(unsafe.Pointer(&v))); r != 0 {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", v.major, v.minor, v.build)
}

// memoryStatus is MEMORYSTATUSEX.
type memoryStatus struct {
	length, load                                                              uint32
	totalPhys, availPhys, totalPage, availPage, totalVirt, availVirt, extVirt uint64
}

func totalMemory() int64 {
	m := memoryStatus{}
	m.length = uint32(unsafe.Sizeof(m))
	if globalMemoryStatusEx.Find() != nil {
		return 0
	}
	if r, _, _ := globalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m))); r == 0 {
		return 0
	}
	return int64(m.totalPhys)
}

// processMemory is PROCESS_MEMORY_COUNTERS.
type processMemory struct {
	size, faults                                                         uint32
	peakWorkingSet, workingSet, peakPaged, paged, peakNonPaged, nonPaged uintptr
	pagefile, peakPagefile                                               uintptr
}

func peakMemory() int64 {
	p := processMemory{}
	p.size = uint32(unsafe.Sizeof(p))
	if getProcessMemoryInfo.Find() != nil {
		return 0
	}
	h, _, _ := getCurrentProcess.Call()
	if r, _, _ := getProcessMemoryInfo.Call(h, uintptr(unsafe.Pointer(&p)), uintptr(p.size)); r == 0 {
		return 0
	}
	return int64(p.peakWorkingSet)
}

// ioCounters is IO_COUNTERS.
type ioCounters struct {
	reads, writes, others             uint64
	readBytes, writeBytes, otherBytes uint64
}

func fileBytes() (read, written int64, ok bool) {
	var c ioCounters
	if getProcessIoCounters.Find() != nil {
		return 0, 0, false
	}
	h, _, _ := getCurrentProcess.Call()
	if r, _, _ := getProcessIoCounters.Call(h, uintptr(unsafe.Pointer(&c))); r == 0 {
		return 0, 0, false
	}
	return int64(c.readBytes), int64(c.writeBytes), true
}
