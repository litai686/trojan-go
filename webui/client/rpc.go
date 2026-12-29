package client

import (
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/p4gefau1t/trojan-go/version"
	shared "github.com/p4gefau1t/trojan-go/webui/internal"
)

func decodeArg(args []json.RawMessage, i int, v interface{}) error {
	if i >= len(args) {
		return errors.New("缺少参数")
	}
	return json.Unmarshal(args[i], v)
}

func (a *App) dispatch(method string, args []json.RawMessage) (interface{}, error) {
	switch method {
	case "main.ProfileService.List":
		return a.store.Profiles()
	case "main.ProfileService.Get":
		var id string
		if err := decodeArg(args, 0, &id); err != nil {
			return nil, err
		}
		return a.store.Profile(id)
	case "main.ProfileService.Save":
		var p shared.Profile
		if err := decodeArg(args, 0, &p); err != nil {
			return nil, err
		}
		return a.store.SaveProfile(p)
	case "main.ProfileService.Delete":
		var id string
		if err := decodeArg(args, 0, &id); err != nil {
			return nil, err
		}
		if a.runtime.State().ProfileID == id {
			_, _ = a.runtime.Stop()
		}
		return nil, a.store.DeleteProfile(id)
	case "main.ProfileService.ExportConfig":
		var id string
		if err := decodeArg(args, 0, &id); err != nil {
			return nil, err
		}
		p, err := a.store.Profile(id)
		if err != nil {
			return nil, err
		}
		return shared.EncodeProfile(p.Name, p.Config)
	case "main.ProfileService.DecodeConfig":
		var token string
		if err := decodeArg(args, 0, &token); err != nil {
			return nil, err
		}
		name, cfg, err := shared.DecodeProfile(token)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"name": name, "config": cfg}, nil
	case "main.ProfileService.Duplicate":
		var id string
		if err := decodeArg(args, 0, &id); err != nil {
			return nil, err
		}
		return a.store.DuplicateProfile(id)
	case "main.RuntimeService.GetState":
		return a.runtime.State(), nil
	case "main.RuntimeService.Activate":
		var id string
		if err := decodeArg(args, 0, &id); err != nil {
			return nil, err
		}
		return a.runtime.Activate(id)
	case "main.RuntimeService.Stop":
		return a.runtime.Stop()
	case "main.RuntimeService.Restart":
		return a.runtime.Restart()
	case "main.RuntimeService.MeasureLatency":
		id := a.runtime.State().ProfileID
		if len(args) > 0 {
			_ = decodeArg(args, 0, &id)
		}
		if id == "" {
			return nil, errors.New("当前没有配置")
		}
		return a.runtime.Measure(id)
	case "main.RuntimeService.GetLogs":
		limit := 200
		if len(args) > 0 {
			_ = decodeArg(args, 0, &limit)
		}
		items, _, err := a.logs.Query(0, limit, "", "", 0, 0)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]interface{}, 0, len(items))
		for _, e := range items {
			out = append(out, map[string]interface{}{"seq": e.ID, "time": e.TS, "stream": e.Stream, "level": e.Level, "text": e.Text})
		}
		return out, nil
	case "main.RuntimeService.ClearLogs":
		if err := a.logs.Clear(); err != nil {
			return nil, err
		}
		a.hub.Broadcast("runtime:cleared", nil)
		return nil, nil
	case "main.SettingsService.Get":
		return a.store.Settings()
	case "main.SettingsService.Save":
		var s shared.Settings
		if err := decodeArg(args, 0, &s); err != nil {
			return nil, err
		}
		saved, err := a.store.SaveSettings(s)
		if err != nil {
			return nil, err
		}
		_ = a.logs.SetRetention(saved.LogRetentionDays)
		return saved, nil
	case "main.SettingsService.SetTheme":
		var theme string
		if err := decodeArg(args, 0, &theme); err != nil {
			return nil, err
		}
		s, err := a.store.Settings()
		if err != nil {
			return nil, err
		}
		s.Theme = theme
		return a.store.SaveSettings(s)
	case "main.UpdateService.VersionInfo", "main.SystemService.GetInfo":
		return a.versionInfo(), nil
	case "main.UpdateService.Check":
		v := a.versionInfo()
		return map[string]interface{}{"currentVersion": v.AppVersion, "available": false}, nil
	case "main.UpdateService.Install", "main.UpdateService.Restart":
		return nil, errors.New("Web 模式不支持自动更新")
	case "main.UpdateService.OpenReleasePage":
		return nil, nil
	case "main.SystemService.FrontendReady":
		return nil, nil
	case "main.SystemService.OpenDataDir", "main.SystemService.OpenInstallDir", "main.SystemService.OpenURL":
		return nil, errors.New("Web 模式不支持打开本机目录")
	default:
		return nil, errors.New("未知方法: " + method)
	}
}

func (a *App) versionInfo() shared.VersionInfo {
	exe, _ := os.Executable()
	return shared.VersionInfo{
		AppVersion:    strings.TrimPrefix(version.Version, "v"),
		TrojanVersion: version.Version,
		GoVersion:     runtime.Version(),
		Platform:      runtime.GOOS + "/" + runtime.GOARCH,
		WailsVersion:  "web",
		DataDir:       a.dataDir,
		InstallDir:    "",
		BinaryPath:    exe,
	}
}

var _ = strconv.Itoa
