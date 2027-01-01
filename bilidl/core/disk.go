package core

// checkDiskSpace prints a warning when free space on the target volume falls
// below warnGB GiB. Failures to query the filesystem are ignored.
func checkDiskSpace(dir string, warnGB int) {
	if warnGB <= 0 {
		return
	}
	free, err := freeDiskBytes(dir)
	if err != nil {
		return
	}
	threshold := uint64(warnGB) * 1024 * 1024 * 1024
	if free < threshold {
		logInfof("  警告: 磁盘剩余空间 %s 低于提醒阈值 %d GB，下载可能失败\n", formatSize(int64(free)), warnGB)
	}
}
