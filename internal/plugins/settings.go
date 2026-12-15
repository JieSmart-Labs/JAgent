package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"jagent/internal/logx"
)

// 插件自带设置项的存储。每个插件一份 JSON 文件，放在
// ~/.jagent/plugin-settings/<插件名>.json，键是清单里声明的设置 key。
//
// 为什么单独放一处而不是塞进 preferences.json：
//   - 插件设置是插件自己的数据，插件进程要能读写（实验期允许它自管理），
//     而 preferences.json 是宿主独占的契约文件，让插件写它会和宿主的原子
//     写入互相踩。
//   - 卸载插件时删掉一个小文件即可，不必回头清洗主偏好。
//
// 文件权限 0600：里面可能有本地路径这类信息，不该被同机其他用户读到。

// SettingsDirName 是插件设置目录名，位于应用家目录下。
const SettingsDirName = "plugin-settings"

// SettingsDir 返回插件设置目录：<home>/.jagent/plugin-settings。home 为空
// 时返回空串，调用方据此跳过读写。
func SettingsDir(home string) string {
	home = strings.TrimSpace(home)
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".jagent", SettingsDirName)
}

// SettingsFile 返回一个插件的设置文件路径：<home>/.jagent/plugin-settings/
// <name>.json。home 或 name 为空时返回空串。
func SettingsFile(home, name string) string {
	dir := SettingsDir(home)
	name = strings.TrimSpace(name)
	if dir == "" || name == "" {
		return ""
	}
	return filepath.Join(dir, name+".json")
}

// ReadSettings 读一个插件的设置值。文件不存在返回空 map 与 nil（插件还没
// 存过任何值，属于正常情况）；文件损坏返回 error，调用方据此提示用户而不是
// 静默当作没设置。
func ReadSettings(path string) (map[string]any, error) {
	if path == "" {
		return map[string]any{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]any{}, nil
		}
		return nil, fmt.Errorf("读取插件设置：%w", err)
	}
	values := map[string]any{}
	if err := json.Unmarshal(data, &values); err != nil {
		return nil, fmt.Errorf("插件设置文件不是合法 JSON：%w", err)
	}
	if values == nil {
		values = map[string]any{}
	}
	return values, nil
}

// WriteSettings 把一个插件的全部设置值写回文件。目录不存在时建（0700）。
// 写入是「先写临时文件再改名」：插件进程可能同时在读，原子替换能保证它
// 永远读到一份完整 JSON，不会读到写了一半的内容。
func WriteSettings(path string, values map[string]any) error {
	if path == "" {
		return errors.New("插件设置路径为空")
	}
	if values == nil {
		values = map[string]any{}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建插件设置目录：%w", err)
	}
	body, err := json.MarshalIndent(values, "", "  ")
	if err != nil {
		return fmt.Errorf("编码插件设置：%w", err)
	}
	body = append(body, '\n')
	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件：%w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		// 成功改名后这个名字已不存在，Remove 会返回 ErrNotExist，忽略即可；
		// 失败路径上它负责清掉残留的临时文件。
		_ = os.Remove(tmpName)
	}()
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return fmt.Errorf("写临时文件：%w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("设置文件权限：%w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭临时文件：%w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("替换插件设置：%w", err)
	}
	return nil
}

// ResolveSettings 把清单声明的设置项与已存的值合并成一份完整配置：每个声明
// 的 key 都有值，没存过的用 Default 填充。已存值与声明类型对不上时丢弃并
// 回落到默认值——类型可能因插件升级而改变，宁可回到默认也不要给插件一个
// 错误类型。
//
// 返回的值里不含未声明的键：插件改过清单删掉某项后，旧值不会继续传给插件。
func ResolveSettings(specs []SettingSpec, saved map[string]any) map[string]any {
	out := make(map[string]any, len(specs))
	for _, spec := range specs {
		if raw, ok := saved[spec.Key]; ok {
			if value, ok := coerceSetting(spec, raw); ok {
				out[spec.Key] = value
				continue
			}
			logx.Warnf("plugin", "setting %q stored value has wrong type, using default", spec.Key)
		}
		out[spec.Key] = spec.Default
	}
	return out
}

// NormalizeSetting 按声明校验并规范化一个待写入的值，供设置页保存时用。
// 返回 ok=false 表示值的类型与声明不符（例如给 bool 项传了字符串），调用方
// 应当报错而不是静默落盘。int 项越界不算类型不符，会夹到声明的 [Min,Max]
// 区间内——界面上拖滑杆或手输都可能略超，夹住比拒绝更符合预期。
func NormalizeSetting(spec SettingSpec, raw any) (any, bool) {
	return coerceSetting(spec, raw)
}

// coerceSetting 校验并规范化一个已存值。JSON 解出来的数字都是 float64，int
// 类型的设置要转回 int；bool / string 类型必须严格匹配。int 超出 min/max 时
// 夹到边界，不报错：用户拖过滑杆或插件写了越界值，夹住比清空更符合预期。
func coerceSetting(spec SettingSpec, raw any) (any, bool) {
	switch spec.Type {
	case SettingBool:
		value, ok := raw.(bool)
		return value, ok
	case SettingInt:
		var n int
		switch v := raw.(type) {
		case float64:
			n = int(v)
			if float64(n) != v {
				return nil, false
			}
		case int:
			n = v
		default:
			return nil, false
		}
		if spec.Min != 0 || spec.Max != 0 {
			if n < spec.Min {
				n = spec.Min
			}
			if spec.Max != 0 && n > spec.Max {
				n = spec.Max
			}
		}
		return n, true
	case SettingString, SettingPath:
		value, ok := raw.(string)
		return value, ok
	case SettingModel:
		value, ok := raw.(string)
		if !ok {
			return nil, false
		}
		return strings.TrimSpace(value), true
	}
	return nil, false
}

// RemoveSettings 删除一个插件的设置文件，卸载插件时调用。文件不存在也算成功。
func RemoveSettings(path string) error {
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("删除插件设置：%w", err)
	}
	return nil
}
