package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"

	"cyberstrike-ai/internal/config"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gopkg.in/yaml.v3"
)

// Use the narrow writer only when there are no changes to other sections.
// A new field on UpdateConfigRequest automatically opts into the full path.
func (req UpdateConfigRequest) storageOnly() bool {
	if req.Storage == nil {
		return false
	}
	req.Storage = nil
	return reflect.ValueOf(req).IsZero()
}

func (h *ConfigHandler) updateStoragePolicy(c *gin.Context, patch config.StorageConfig) {
	var base config.StorageConfig
	// An optional baseline keeps older clients compatible. It contains only
	// the previous, non-sensitive policy values for the fields being changed.
	if raw := c.GetHeader("X-Storage-Base"); raw != "" && json.Unmarshal([]byte(raw), &base) != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的存储策略版本"})
		return
	}
	err := h.saveStoragePolicy(patch, base)
	if err != nil {
		if h.audit != nil {
			h.audit.RecordFail(c, "config", "update", "保存存储策略失败", nil)
		}
		if errors.Is(err, errSettingsConflict) {
			c.JSON(http.StatusBadRequest, gin.H{"error": errSettingsConflict.Error()})
			return
		}
		h.logger.Error("保存存储策略失败", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存配置失败"})
		return
	}
	if h.audit != nil {
		h.audit.RecordOK(c, "config", "update", "更新内存配置", "config", "", nil)
	}
	c.JSON(http.StatusOK, gin.H{"message": "配置已更新"})
}

func (h *ConfigHandler) saveStoragePolicy(patch, base config.StorageConfig) error {
	configFileMu.Lock()
	defer configFileMu.Unlock()
	file, err := openSettingsFile(h.configPath)
	if err != nil {
		return err
	}
	return h.persistSettings(file, &patch, base)
}

func storedPolicy(doc *yaml.Node) (config.StorageConfig, error) {
	var row struct {
		Storage config.StorageConfig `yaml:"storage"`
	}
	if err := doc.Decode(&row); err != nil {
		return config.StorageConfig{}, errors.New("无法读取存储保留策略")
	}
	return row.Storage, nil
}

// persistSettings is shared by storage-only and mixed saves. Callers must
// hold configFileMu. An unrelated save leaves the storage subtree untouched.
func (h *ConfigHandler) persistSettings(file *settingsFile, patch *config.StorageConfig, base config.StorageConfig) error {
	if patch == nil {
		return file.save(true, nil)
	}
	current, err := storedPolicy(file.doc)
	if err != nil {
		return err
	}
	if !current.Matches(base) {
		return errSettingsConflict
	}
	next := current.WithPatch(*patch)
	updateStorageConfig(file.doc, next, *patch)
	var saved config.StorageConfig
	err = file.save(true, func(staged *yaml.Node) error {
		read, err := storedPolicy(staged)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(next, read) {
			return errors.New("存储保留策略回读不一致")
		}
		saved = read
		return nil
	})
	if err != nil {
		return err
	}
	h.config.PublishStorage(saved)
	return nil
}

// Patch the existing YAML nodes so unrelated keys, comments and omitted
// defaults survive, including categories from a newer version.
func updateStorageConfig(doc *yaml.Node, next, patch config.StorageConfig) {
	st := ensureMap(doc.Content[0], "storage")
	if patch.AutoClean != nil {
		setBoolInMap(st, "auto_clean", next.AutoCleanEffective())
	}
	if patch.IntervalMinutes != nil {
		setIntInMap(st, "interval_minutes", next.IntervalMinutesEffective())
	}
	if patch.OrphanGraceDays != nil {
		setIntInMap(st, "orphan_grace_days", next.OrphanGraceDaysEffective())
	}
	if patch.ActiveGraceHours != nil {
		setIntInMap(st, "active_grace_hours", next.ActiveGraceHoursEffective())
	}
	for _, key := range config.StorageCategoryOrder {
		c, ok := patch.Categories[key]
		if !ok {
			continue
		}
		node := ensureMap(st, "categories", key)
		if c.Enabled != nil {
			setBoolInMap(node, "enabled", next.CategoryEnabled(key))
		}
		if c.RetentionDays != nil {
			setIntInMap(node, "retention_days", next.CategoryRetentionDays(key))
		}
	}
}
