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
		c.JSON(400, gin.H{"error": "please provide a valid backup encryption passphrase"})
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
			c.JSON(500, gin.H{"error": "unable to confirm whether the instance is idle"})
			return
		}
		if n > 0 {
			c.JSON(409, gin.H{"error": "pause running tasks and disable scheduled jobs before exporting a backup"})
			return
		}
	}
	h.Config.mu.RLock()
	defer h.Config.mu.RUnlock()
	stagingRoot, e := backupStagingDir(h.Config.configPath)
	if e != nil {
		c.JSON(500, gin.H{"error": "unable to prepare backup staging directory"})
		return
	}
	file, e := os.CreateTemp(stagingRoot, "export-*"+backup.EncryptedFileExt)
	if e != nil {
		c.JSON(500, gin.H{"error": "unable to create backup"})
		return
	}
	defer os.Remove(file.Name())
	manifest, e := backup.ExportEncrypted(c.Request.Context(), h.Config.config, h.Config.configPath, file, req.Passphrase)
	file.Close()
	if e != nil {
		c.JSON(500, gin.H{"error": "failed to generate backup: " + e.Error()})
		return
	}
	h.record(c, "backup_export", "Exported encrypted instance backup", gin.H{"files": len(manifest.Entries), "encrypted": true, "secret_key_excluded": true})
	c.FileAttachment(file.Name(), "csai-backup-"+time.Now().Format("20060102-150405")+backup.EncryptedFileExt)
}
func (h *OperationsHandler) BackupInspect(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 50<<30)
	passphrase := c.PostForm("passphrase")
	file, e := c.FormFile("file")
	if e != nil {
		c.JSON(400, gin.H{"error": "please select an encrypted .csai-backup file"})
		return
	}
	src, e := file.Open()
	if e != nil {
		c.JSON(400, gin.H{"error": "unable to open backup"})
		return
	}
	defer src.Close()
	root, e := backupStagingDir(h.Config.configPath)
	if e != nil {
		c.JSON(500, gin.H{"error": "unable to prepare backup directory"})
		return
	}
	path := filepath.Join(root, uuid.NewString()+backup.EncryptedFileExt)
	dst, createErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if createErr != nil {
		c.JSON(500, gin.H{"error": "failed to save backup"})
		return
	}
	_, e = io.Copy(dst, src)
	closeErr := dst.Close()
	if e == nil {
		e = closeErr
	}
	if e != nil {
		os.Remove(path)
		c.JSON(500, gin.H{"error": "failed to save backup"})
		return
	}
	encrypted, encErr := backup.IsEncryptedFile(path)
	if encErr != nil || !encrypted {
		os.Remove(path)
		c.JSON(400, gin.H{"error": "only encrypted .csai-backup files can be verified in the console (for legacy plaintext tar.gz archives, restore offline from the command line)"})
		return
	}
	if strings.TrimSpace(passphrase) == "" {
		os.Remove(path)
		c.JSON(400, gin.H{"error": "please enter the backup decryption passphrase"})
		return
	}
	stage, e := os.MkdirTemp(root, "inspect-")
	if e != nil {
		os.Remove(path)
		c.JSON(500, gin.H{"error": "unable to verify backup"})
		return
	}
	defer os.RemoveAll(stage)
	verify, e := os.Open(path)
	if e != nil {
		os.Remove(path)
		c.JSON(500, gin.H{"error": "failed to open backup"})
		return
	}
	defer verify.Close()
	manifest, e := backup.StageEncrypted(c.Request.Context(), verify, stage, passphrase)
	if e != nil {
		os.Remove(path)
		c.JSON(400, gin.H{"error": "backup verification failed: " + e.Error()})
		return
	}
	h.record(c, "backup_inspect", "Verified encrypted backup ready for restore", gin.H{"files": len(manifest.Entries), "encrypted": true})
	c.JSON(200, gin.H{"manifest": manifest, "staged_path": path, "instructions": fmt.Sprintf("After stopping CSAI, run ./cyberstrike-ai -config %s -restore-backup %s in the deployment directory (the command securely prompts for the backup passphrase, which can also be provided via the CSAI_BACKUP_PASSPHRASE environment variable); ensure the original data/secret.key or CSAI_SECRET_KEY is in place; then start normally. Restore does not automatically start tasks.", shellArg(h.Config.configPath), shellArg(path))})
}

func shellArg(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
