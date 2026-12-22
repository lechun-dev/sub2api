package dsh

import "strings"

// 2026-12-22 coder(lq): 只接受通过真实客户端回放的协议版本。未验证的版本仍进入
// 覆盖率分母，但不能仅凭相似的 UA 就向客户端发出不可撤回的 overflow。
func ClientVersion(ua string) (string, bool) {
	name, ok := strings.CutPrefix(ua, "deepseek-harness/")
	if !ok {
		return "other", false
	}
	version, _, _ := strings.Cut(name, " ")
	switch version {
	case "0.2.1-rc.5":
		return "v021rc5", true
	case "0.3.0-rc.2":
		return "rc2", true
	case "0.3.0-rc.3":
		return "rc3", true
	case "0.3.0-rc.4":
		return "rc4", true
	}
	if version == "0.2.1" || strings.HasPrefix(version, "0.2.1-") {
		return "v021", false
	}
	return "other", false
}
