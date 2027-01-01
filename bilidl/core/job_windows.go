//go:build windows

package core

import (
	"syscall"
	"unsafe"
)

// Assign the CLI process to a Job Object with KILL_ON_JOB_CLOSE. Child
// processes such as ffmpeg inherit the job, so if bilidl.exe is force-killed
// or exits, Windows terminates any remaining recording/remux ffmpeg process
// instead of leaving an orphan reading the live stream in the background.
var (
	jobKernel32                  = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW         = jobKernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = jobKernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = jobKernel32.NewProc("AssignProcessToJobObject")
	jobHandleKeepAlive           uintptr
)

const (
	jobObjectExtendedLimitInfo = 9
	jobObjectLimitKillOnClose  = 0x00002000
)

type jobBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	_                       uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	_                       uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type jobIOCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobExtendedLimitInformation struct {
	BasicLimitInformation jobBasicLimitInformation
	IoInfo                jobIOCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

func initKillOnCloseJob() {
	h, _, _ := procCreateJobObjectW.Call(0, 0)
	if h == 0 {
		return
	}
	var info jobExtendedLimitInformation
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnClose
	ok, _, _ := procSetInformationJobObject.Call(
		h, jobObjectExtendedLimitInfo, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info),
	)
	if ok == 0 {
		return
	}
	proc, err := syscall.GetCurrentProcess()
	if err != nil {
		return
	}
	assigned, _, _ := procAssignProcessToJobObject.Call(h, uintptr(proc))
	if assigned == 0 {
		return
	}
	// Keep the handle open for the whole process lifetime. When the CLI exits,
	// the OS closes it and terminates every process still in the job.
	jobHandleKeepAlive = h
}
