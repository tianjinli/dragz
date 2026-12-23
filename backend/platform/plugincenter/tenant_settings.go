package plugincenter

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"dragz-admin/backend/internal/plugin"
	"dragz-admin/backend/internal/store"
)

var (
	settingGroupPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	settingKeySuffix    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,100}$`)
)

// validateTenantSettings checks the declarative contract at startup, before
// anything is written to sys_config. Keys are namespaced by plugin ID so an
// independently packaged plugin cannot collide with core config or another
// plugin, and every declaration carries enough metadata for API and form
// validation without touching core handlers.
func validateTenantSettings(metas []plugin.Meta) error {
	owners := make(map[string]string)
	for _, meta := range metas {
		for _, setting := range meta.TenantSettings {
			prefix := meta.ID + "."
			if !strings.HasPrefix(setting.Key, prefix) ||
				!settingKeySuffix.MatchString(strings.TrimPrefix(setting.Key, prefix)) {
				return fmt.Errorf("plugin %q: invalid tenant setting key %q (must start with %q)",
					meta.ID, setting.Key, prefix)
			}
			if owner, taken := owners[setting.Key]; taken {
				return fmt.Errorf("plugin %q: tenant setting %q already declared by %q",
					meta.ID, setting.Key, owner)
			}
			owners[setting.Key] = meta.ID

			if setting.Group != "" && !settingGroupPattern.MatchString(setting.Group) {
				return fmt.Errorf("plugin %q: invalid tenant setting group %q", meta.ID, setting.Group)
			}
			if setting.Group != "" && (strings.TrimSpace(setting.GroupZH) == "" || strings.TrimSpace(setting.GroupEN) == "") {
				return fmt.Errorf("plugin %q: tenant setting group %q needs GroupZH and GroupEN", meta.ID, setting.Group)
			}
			if strings.TrimSpace(setting.NameZH) == "" || strings.TrimSpace(setting.NameEN) == "" {
				return fmt.Errorf("plugin %q: tenant setting %q needs NameZH and NameEN", meta.ID, setting.Key)
			}
			switch setting.ValueType {
			case "string", "number", "boolean", "json":
			default:
				return fmt.Errorf("plugin %q: tenant setting %q has unsupported value type %q",
					meta.ID, setting.Key, setting.ValueType)
			}
			if setting.Min != nil || setting.Max != nil {
				if setting.ValueType != "number" {
					return fmt.Errorf("plugin %q: tenant setting %q bounds require value type number",
						meta.ID, setting.Key)
				}
				if setting.Min != nil && setting.Max != nil && *setting.Min > *setting.Max {
					return fmt.Errorf("plugin %q: tenant setting %q has min > max", meta.ID, setting.Key)
				}
			}
			if !validTenantSettingDefault(setting) {
				return fmt.Errorf("plugin %q: tenant setting %q default %q is invalid for %s",
					meta.ID, setting.Key, setting.DefaultValue, setting.ValueType)
			}
		}
	}
	return nil
}

func validTenantSettingDefault(setting plugin.TenantSetting) bool {
	if setting.Required && strings.TrimSpace(setting.DefaultValue) == "" {
		return false
	}
	switch setting.ValueType {
	case "number":
		num, err := strconv.ParseFloat(strings.TrimSpace(setting.DefaultValue), 64)
		if err != nil {
			return false
		}
		if setting.Min != nil && num < *setting.Min {
			return false
		}
		if setting.Max != nil && num > *setting.Max {
			return false
		}
	case "boolean":
		if _, err := strconv.ParseBool(strings.TrimSpace(setting.DefaultValue)); err != nil {
			return false
		}
	case "json":
		if !json.Valid([]byte(setting.DefaultValue)) {
			return false
		}
	}
	return true
}

// tenantSettingPlugins returns the plugins whose declared settings should be
// aligned, including plugins that now declare none so their old keys get pruned.
func (s *Service) tenantSettingPlugins(onlyPlugin string) []string {
	ids := make([]string, 0, len(s.metas))
	for _, meta := range s.metas {
		if onlyPlugin != "" && meta.ID != onlyPlugin {
			continue
		}
		if onlyPlugin == "" && !s.Enabled(meta.ID) {
			continue
		}
		ids = append(ids, meta.ID)
	}
	return ids
}

// tenantSettingEntries projects the compiled declarations into store rows.
// onlyPlugin restricts the batch to one plugin (used on Enable); an empty value
// syncs every currently enabled plugin on startup.
func (s *Service) tenantSettingEntries(onlyPlugin string) []store.TenantSettingEntry {
	entries := make([]store.TenantSettingEntry, 0)
	for _, meta := range s.metas {
		if onlyPlugin != "" && meta.ID != onlyPlugin {
			continue
		}
		if onlyPlugin == "" && !s.Enabled(meta.ID) {
			continue
		}
		for _, setting := range meta.TenantSettings {
			group := setting.Group
			groupLabel := store.BilingualText{ZH: setting.GroupZH, EN: setting.GroupEN}
			if group == "" {
				group = meta.ID
				groupLabel.ZH = meta.Name
				groupLabel.EN = meta.ID
			}
			entries = append(entries, store.TenantSettingEntry{
				OwnerPlugin:  meta.ID,
				Key:          setting.Key,
				Group:        group,
				Name:         store.BilingualText{ZH: setting.NameZH, EN: setting.NameEN},
				Remark:       store.BilingualText{ZH: setting.RemarkZH, EN: setting.RemarkEN},
				ValueType:    setting.ValueType,
				DefaultValue: setting.DefaultValue,
				Required:     setting.Required,
				Min:          setting.Min,
				Max:          setting.Max,
				GroupLabel:   groupLabel,
			})
		}
	}
	return entries
}
