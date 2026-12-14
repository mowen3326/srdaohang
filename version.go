package main

import (
	_ "embed"
	"strings"
)

// 版本号与飞牛 fnOS 打包脚本共用同一个文件（packaging/fnos/version.txt），
// 发布前只需改这一处，安装包清单与程序内的「关于系统」页就会保持一致。
//
//go:embed packaging/fnos/version.txt
var versionFile string

// appVersion 返回去掉首尾空白的版本号；文件异常为空时退回 unknown，
// 避免页面上出现一片空白让人误以为构建出错。
func appVersion() string {
	if v := strings.TrimSpace(versionFile); v != "" {
		return v
	}
	return "unknown"
}
