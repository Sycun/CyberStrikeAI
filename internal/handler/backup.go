package handler

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cyberstrike-ai/internal/backup"
	"cyberstrike-ai/internal/maintenance"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (h *OperationsHandler) BackupStatus(c *gin.Context) {
	c.JSON(200, gin.H{"format": 1, "encrypted": true, "secret_key_excluded": true, "min_passphrase_length": backup.MinPassphraseLength, "roots": backup.Roots(h.Config.config, h.Config.configPath), "external_secret_key": strings.TrimSpace(os.Getenv("CSAI_SECRET_KEY")) != "", "restore_mode": "offline", "maintenance": maintenance.Active()})
}
func backupStagingDir(configPath string) (string, error) {
	root := filepath.Join(filepath.Dir(configPath), ".backups")
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	cutoff := time.Now().Add(-24 * time.Hour)
	if entries, err := os.ReadDir(root); err == nil {
		for _, entry := range entries {
			if info, err := entry.Info(); err == nil && info.ModTime().Before(cutoff) {
				_ = os.RemoveAll(filepath.Join(root, entry.Name()))
			}
		}
	}
	return root, nil
}

func (h *OperationsHandler) BackupExport(c *gin.Context) {
	var req struct {
		Passphrase string `json:"passphrase"`
	}
	if e := c.ShouldBindJSON(&req); e != nil {
		c.JSON(400, gin.H{"error": "请提供有效的备份加密口令"})
		return
	}
	if e := backup.ValidatePassphrase(req.Passphrase); e != nil {
		c.JSON(400, gin.H{"error": e.Error()})
		return
	}
	release, e := maintenance.Begin()
	if e != nil {
		c.JSON(409, gin.H{"error": e.Error()})
		return
	}
	defer release()
	for _, query := range []string{`SELECT count(*) FROM deep_assessments WHERE status IN ('running','pausing','cancelling','recovering','waiting_retry','waiting_progress')`, `SELECT count(*) FROM batch_task_queues WHERE status='running' OR schedule_enabled=1 AND schedule_mode='cron'`, `SELECT count(*) FROM agent_async_runs WHERE status='running'`, `SELECT count(*) FROM tool_executions WHERE status='running'`, `SELECT count(*) FROM workflow_runs WHERE status='running'`} {
		var n int
		if e = h.DB.QueryRow(query).Scan(&n); e != nil {
			c.JSON(500, gin.H{"error": "无法确认实例是否空闲"})
			return
		}
		if n > 0 {
			c.JSON(409, gin.H{"error": "请先暂停正在执行的任务并关闭定时任务，再导出备份"})
			return
		}
	}
	h.Config.mu.RLock()
	defer h.Config.mu.RUnlock()
	stagingRoot, e := backupStagingDir(h.Config.configPath)
	if e != nil {
		c.JSON(500, gin.H{"error": "无法准备备份暂存目录"})
		return
	}
	file, e := os.CreateTemp(stagingRoot, "export-*"+backup.EncryptedFileExt)
	if e != nil {
		c.JSON(500, gin.H{"error": "无法创建备份"})
		return
	}
	defer os.Remove(file.Name())
	manifest, e := backup.ExportEncrypted(c.Request.Context(), h.Config.config, h.Config.configPath, file, req.Passphrase)
	file.Close()
	if e != nil {
		c.JSON(500, gin.H{"error": "生成备份失败: " + e.Error()})
		return
	}
	h.record(c, "backup_export", "导出加密实例备份", gin.H{"files": len(manifest.Entries), "encrypted": true, "secret_key_excluded": true})
	c.FileAttachment(file.Name(), "csai-backup-"+time.Now().Format("20060102-150405")+backup.EncryptedFileExt)
}
func (h *OperationsHandler) BackupInspect(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 50<<30)
	passphrase := c.PostForm("passphrase")
	file, e := c.FormFile("file")
	if e != nil {
		c.JSON(400, gin.H{"error": "请选择已加密的 .csai-backup 备份文件"})
		return
	}
	src, e := file.Open()
	if e != nil {
		c.JSON(400, gin.H{"error": "无法打开备份"})
		return
	}
	defer src.Close()
	root, e := backupStagingDir(h.Config.configPath)
	if e != nil {
		c.JSON(500, gin.H{"error": "无法准备备份目录"})
		return
	}
	path := filepath.Join(root, uuid.NewString()+backup.EncryptedFileExt)
	dst, createErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if createErr != nil {
		c.JSON(500, gin.H{"error": "保存备份失败"})
		return
	}
	_, e = io.Copy(dst, src)
	closeErr := dst.Close()
	if e == nil {
		e = closeErr
	}
	if e != nil {
		os.Remove(path)
		c.JSON(500, gin.H{"error": "保存备份失败"})
		return
	}
	encrypted, encErr := backup.IsEncryptedFile(path)
	if encErr != nil || !encrypted {
		os.Remove(path)
		c.JSON(400, gin.H{"error": "仅支持通过控制台检验已加密的 .csai-backup 备份文件（旧版明文 tar.gz 请直接在命令行离线恢复）"})
		return
	}
	if strings.TrimSpace(passphrase) == "" {
		os.Remove(path)
		c.JSON(400, gin.H{"error": "请输入备份解密口令"})
		return
	}
	stage, e := os.MkdirTemp(root, "inspect-")
	if e != nil {
		os.Remove(path)
		c.JSON(500, gin.H{"error": "无法验证备份"})
		return
	}
	defer os.RemoveAll(stage)
	verify, e := os.Open(path)
	if e != nil {
		os.Remove(path)
		c.JSON(500, gin.H{"error": "打开备份失败"})
		return
	}
	defer verify.Close()
	manifest, e := backup.StageEncrypted(c.Request.Context(), verify, stage, passphrase)
	if e != nil {
		os.Remove(path)
		c.JSON(400, gin.H{"error": "备份校验失败: " + e.Error()})
		return
	}
	h.record(c, "backup_inspect", "校验待恢复加密备份", gin.H{"files": len(manifest.Entries), "encrypted": true})
	c.JSON(200, gin.H{"manifest": manifest, "staged_path": path, "instructions": fmt.Sprintf("停止 CSAI 后，在部署目录执行 ./cyberstrike-ai -config %s -restore-backup %s（命令会安全提示输入备份口令，也可通过环境变量 CSAI_BACKUP_PASSPHRASE 提供）；请确保原 data/secret.key 或 CSAI_SECRET_KEY 已就位；完成后正常启动。恢复不会自动开始任务。", shellArg(h.Config.configPath), shellArg(path))})
}

func shellArg(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
