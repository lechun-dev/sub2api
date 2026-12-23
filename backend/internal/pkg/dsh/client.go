package dsh

import (
	"regexp"
	"strings"
)

// 2026-12-23 coder(lq): 版本只作统计，不参与触发判定。只提取数字版本及常见预发布号，
// 不把任意 UA、构建元数据或 profile 写入 Redis。
var releaseVersion = regexp.MustCompile(`^[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}(-(rc|alpha|beta)\.[0-9]{1,5})?$`)

func ClientVersion(ua string) string {
	name, ok := strings.CutPrefix(ua, "deepseek-harness/")
	version, _, _ := strings.Cut(name, " ")
	version, _, _ = strings.Cut(version, "+")
	if !ok || !releaseVersion.MatchString(version) {
		return "other"
	}
	return "version:" + version
}
