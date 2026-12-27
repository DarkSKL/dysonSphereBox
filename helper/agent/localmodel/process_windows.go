package localmodel

// 文件职责：管理无窗口 Windows 引擎进程。使用：加载模型时创建独占作业。边界：创建时即加入作业，失败不降级为无人托管的进程。

import (
	"golang.org/x/sys/windows"
	"path/filepath"
	"unsafe"
)

// process 持有引擎与作业句柄，供管理器检测退出及回收，不允许子进程继承。
type process struct {
	job, handle windows.Handle
}

// launch 创建无控制台进程，供模型启动使用，失败时关闭全部已创建句柄。
func launch(exe string, args []string) (*process, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			windows.CloseHandle(job)
		}
	}()
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return nil, err
	}
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return nil, err
	}
	defer attrs.Delete()
	// Windows 的 PROC_THREAD_ATTRIBUTE_JOB_LIST 让系统在执行首条指令前完成关联。
	const jobList = 0x0002000d
	if err = attrs.Update(jobList, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return nil, err
	}
	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.ProcThreadAttributeList = attrs.List()
	si.Flags = windows.STARTF_USESHOWWINDOW
	si.ShowWindow = windows.SW_HIDE
	var pi windows.ProcessInformation
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{exe}, args...)))
	if err != nil {
		return nil, err
	}
	dir, err := windows.UTF16PtrFromString(filepath.Dir(exe))
	if err != nil {
		return nil, err
	}
	if err = windows.CreateProcess(nil, line, nil, nil, false, windows.CREATE_NO_WINDOW|windows.EXTENDED_STARTUPINFO_PRESENT, nil, dir, &si.StartupInfo, &pi); err != nil {
		return nil, err
	}
	windows.CloseHandle(pi.Thread)
	ok = true
	return &process{job, pi.Process}, nil
}

// alive 非阻塞探测进程，供状态刷新使用，句柄失效时视为已退出。
func (p *process) alive() bool {
	result, err := windows.WaitForSingleObject(p.handle, 0)
	return err == nil && result == uint32(windows.WAIT_TIMEOUT)
}

// close 关闭唯一作业句柄并等待资源释放，供卸载和退出使用，最长等待五秒。
func (p *process) close() {
	windows.CloseHandle(p.job)
	windows.WaitForSingleObject(p.handle, 5000)
	windows.CloseHandle(p.handle)
}
