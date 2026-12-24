// Package javaenv 负责 Java 运行时的检测、按 Minecraft 版本匹配以及自动下载（Adoptium Temurin JRE）。
package javaenv

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	snapshotRe = regexp.MustCompile(`^(\d{2})w\d{1,2}[a-z]$`)
	releaseRe  = regexp.MustCompile(`^(\d+)\.(\d+)(?:\.(\d+))?`)
)

// RequiredMajor 返回运行某 Minecraft 版本所需的最低 Java 主版本（8 / 16 / 17 / 21）；
// 无法识别（空、自定义版本名等）时返回 0，表示不限制。
func RequiredMajor(mcVersion string) int {
	mc := strings.ToLower(strings.TrimSpace(mcVersion))
	if mc == "" {
		return 0
	}
	// 快照版本：如 24w14a（2024 年周更，1.20.5 起需要 Java 21）、23w14a（1.20 线，Java 17）
	if m := snapshotRe.FindStringSubmatch(mc); m != nil {
		yy, _ := strconv.Atoi(m[1])
		switch {
		case yy >= 24:
			return 21
		case yy >= 22:
			return 17
		case yy >= 18:
			return 16
		default:
			return 8
		}
	}
	m := releaseRe.FindStringSubmatch(mc)
	if m == nil {
		return 0
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	patch := 0
	if m[3] != "" {
		patch, _ = strconv.Atoi(m[3])
	}
	if major != 1 {
		return 0 // 不是 1.x 的写法（例如 "1.21.4" 之外的格式），不做限制
	}
	switch {
	case minor >= 21:
		return 21
	case minor == 20:
		if patch >= 5 {
			return 21
		}
		return 17
	case minor >= 18:
		return 17
	case minor == 17:
		return 16
	default:
		return 8
	}
}

// ParseVersion 从 Java 版本号字符串解析主版本号：支持 "21.0.5"、"17"、"1.8.0_412"、"21-ea" 等写法。
func ParseVersion(ver string) int {
	v := strings.TrimSpace(ver)
	if v == "" {
		return 0
	}
	parts := strings.FieldsFunc(v, func(r rune) bool {
		return r == '.' || r == '_' || r == '-' || r == '+'
	})
	if len(parts) == 0 {
		return 0
	}
	first, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0
	}
	// 旧式写法 1.8.0_412 → 主版本是第二段
	if first == 1 && len(parts) > 1 {
		if n, err := strconv.Atoi(parts[1]); err == nil {
			return n
		}
		return 0
	}
	return first
}

// MajorLabel 返回 "Java 21" 这样的展示文案；0 表示不做限制。
func MajorLabel(major int) string {
	if major <= 0 {
		return "任意版本"
	}
	return "Java " + strconv.Itoa(major)
}
