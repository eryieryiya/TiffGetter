package contract

// ComputeStatus 按结果项计算运行状态与退出码。
//
// Args:
//
//	items: 全部 release 结果项。
//	cancelled: 是否被取消。
//
// Returns:
//
//	(status, exitCode)。
func ComputeStatus(items []ItemResult, cancelled bool) (string, int) {
	if cancelled {
		return RunCancelled, ExitCancelled
	}
	if len(items) == 0 {
		return RunFailed, ExitFailed
	}
	failed := 0
	allInterfaceChanged := true
	for _, item := range items {
		if item.Status != StatusFailed {
			continue
		}
		failed++
		if item.FailureKind == nil || *item.FailureKind != FailureInterfaceChanged {
			allInterfaceChanged = false
		}
	}
	if failed == 0 {
		return RunSuccess, ExitSuccess
	}
	if failed == len(items) {
		if allInterfaceChanged {
			return RunFailed, ExitInterfaceChanged
		}
		return RunFailed, ExitFailed
	}
	return RunPartial, ExitPartial
}

// SummaryStatus 按运行汇总计算状态与退出码。
//
// Args:
//
//	success: 成功日期版本数。
//	failed: 失败日期版本数。
//	total: 总日期版本数；未知时传 nil。
//	failureCounts: 瓦片级失败分类计数。
//	cancelled: 是否被取消。
//
// Returns:
//
//	(status, exitCode)。
func SummaryStatus(success int, failed int, total *int, failureCounts map[string]int, cancelled bool) (string, int) {
	if cancelled {
		return RunCancelled, ExitCancelled
	}
	if failed == 0 {
		return RunSuccess, ExitSuccess
	}
	if total != nil && *total > failed {
		return RunPartial, ExitPartial
	}
	if len(failureCounts) == 1 {
		if _, ok := failureCounts[string(FailureInterfaceChanged)]; ok {
			return RunFailed, ExitInterfaceChanged
		}
	}
	return RunFailed, ExitFailed
}
