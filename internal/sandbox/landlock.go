package sandbox

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// LandlockStatus summarizes host Linux Landlock LSM support when container isolation is disabled.
type LandlockStatus struct {
	Configured bool     `json:"configured"`
	Supported  bool     `json:"supported"`
	OS         string   `json:"os"`
	ActiveLSMs []string `json:"active_lsms,omitempty"`
	Note       string   `json:"note"`
}

// LandlockPolicySpec describes the filesystem confinement rules applied to local CLI sub-processes
// on Linux hosts when Landlock is enabled.
type LandlockPolicySpec struct {
	Enabled         bool     `json:"enabled"`
	ReadWritePaths  []string `json:"read_write_paths"`
	ReadOnlyPaths   []string `json:"read_only_paths"`
	DeniedDataPaths []string `json:"denied_data_paths"`
}

// ProbeLandlockStatus checks whether the current OS kernel exposes Landlock in /sys/kernel/security/lsm.
func ProbeLandlockStatus(configured bool) LandlockStatus {
	st := LandlockStatus{
		Configured: configured,
		OS:         runtime.GOOS,
	}
	if runtime.GOOS != "linux" {
		st.Note = "Landlock LSM 仅适用于 Linux 内核 5.13+；当前宿主机建议使用 Docker 任务沙箱进行文件系统隔离"
		return st
	}
	raw, err := os.ReadFile("/sys/kernel/security/lsm")
	if err != nil {
		st.Note = "未能读取 /sys/kernel/security/lsm，无法确认内核 Landlock 状态"
		return st
	}
	parts := strings.Split(strings.TrimSpace(string(raw)), ",")
	for _, p := range parts {
		clean := strings.TrimSpace(p)
		if clean == "" {
			continue
		}
		st.ActiveLSMs = append(st.ActiveLSMs, clean)
		if strings.EqualFold(clean, "landlock") {
			st.Supported = true
		}
	}
	if st.Supported {
		st.Note = "内核已启用 Landlock LSM，可对非容器本机工具施加工作区写隔离与敏感数据目录不可读约束"
	} else {
		st.Note = "当前 Linux 内核未启用 Landlock LSM（需 CONFIG_SECURITY_LANDLOCK=y）"
	}
	return st
}

// BuildLandlockPolicySpec returns the deterministic filesystem boundary spec for a task workspace.
func BuildLandlockPolicySpec(workspaceDir, appDataDir string, enabled bool) LandlockPolicySpec {
	ws := filepath.Clean(strings.TrimSpace(workspaceDir))
	spec := LandlockPolicySpec{
		Enabled:        enabled && ProbeLandlockStatus(enabled).Supported,
		ReadWritePaths: []string{"/tmp"},
		ReadOnlyPaths:  []string{"/usr", "/bin", "/sbin", "/lib", "/lib64", "/etc/resolv.conf", "/etc/ssl", "/etc/ca-certificates"},
	}
	if ws != "" && ws != "." {
		spec.ReadWritePaths = append([]string{ws}, spec.ReadWritePaths...)
	}
	if data := strings.TrimSpace(appDataDir); data != "" {
		spec.DeniedDataPaths = []string{filepath.Clean(data)}
	}
	return spec
}
