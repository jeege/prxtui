package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultRuleSetTags 是默认路由/DNS 会用到的 sing-box rule-set 名称。
var DefaultRuleSetTags = []string{
	"geosite-cn",
	"geosite-private",
	"geosite-google",
	"geosite-gfw",
	"geosite-greatfire",
	"geosite-geolocation-cn",
	"geosite-category-ads-all",
	"geoip-cn",
	"geoip-private",
	"geoip-google",
	"geoip-facebook",
	"geoip-fastly",
	"geoip-netflix",
	"geoip-telegram",
	"geoip-twitter",
}

// RuleSetDir 返回本地 rule-set 缓存目录。
func RuleSetDir(home string) string {
	return filepath.Join(BinDir(home), "srss")
}

// RuleSetLocalPath 返回本地缓存的 rule-set 文件路径。
func RuleSetLocalPath(home, tag string) string {
	return filepath.Join(RuleSetDir(home), tag+".srs")
}

func ruleSetKind(tag string) string {
	if strings.HasPrefix(tag, "geoip-") {
		return "geoip"
	}
	return "geosite"
}

func ruleSetURL(tag string) string {
	return fmt.Sprintf(singboxRulesetURLTemplate, ruleSetKind(tag), tag)
}

// DownloadRuleSets 下载指定 rule-set 到本地缓存目录，已存在的文件会被覆盖。
func DownloadRuleSets(home string, tags []string, fn ProgressFunc) error {
	dir := RuleSetDir(home)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for i, tag := range tags {
		if !isSafeRuleSetTag(tag) {
			continue
		}
		if fn != nil {
			fn(int64(i), int64(len(tags)), "下载规则集 "+tag)
		}
		tmp := filepath.Join(dir, tag+".srs.tmp")
		if err := downloadToFile(withProxy(ruleSetURL(tag)), tmp, nil); err != nil {
			_ = os.Remove(tmp)
			continue
		}
		_ = os.Rename(tmp, RuleSetLocalPath(home, tag))
	}
	return nil
}

func isSafeRuleSetTag(tag string) bool {
	if tag == "" || tag == "." || tag == ".." {
		return false
	}
	if strings.ContainsAny(tag, `/\:`) {
		return false
	}
	return filepath.Base(tag) == tag
}
