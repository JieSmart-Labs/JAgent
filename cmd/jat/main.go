// Command jat 是 JAgent 插件包（.jat）的打包、检视与安装命令行工具。
//
// 用法：
//
//	go run ./cmd/jat pack <插件目录> [输出文件.jat]
//	go run ./cmd/jat inspect <插件包.jat>
//	go run ./cmd/jat install <插件包.jat> [目标插件根目录]
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"jagent/internal/plugins"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "jat: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return usageError()
	}
	switch args[0] {
	case "pack":
		if len(args) < 2 || len(args) > 3 {
			return fmt.Errorf("用法：jat pack <插件目录> [输出文件.jat]")
		}
		srcDir := args[1]
		outPath := ""
		if len(args) == 3 {
			outPath = args[2]
		} else {
			outPath = defaultPackOutput(srcDir)
		}
		info, err := plugins.Pack(srcDir, outPath)
		if err != nil {
			return err
		}
		fmt.Printf("已打包 %s@%s -> %s（%d 个文件，%d 字节）\n",
			info.Manifest.Name, info.Manifest.Version, outPath, info.Files, info.TotalBytes)
		return nil
	case "inspect":
		if len(args) != 2 {
			return fmt.Errorf("用法：jat inspect <插件包.jat>")
		}
		info, err := plugins.InspectPackage(args[1])
		if err != nil {
			return err
		}
		fmt.Printf("插件：%s %s\n状态：%s\n文件数：%d（%d 字节）\n",
			info.Manifest.Name, info.Manifest.Version, info.State, info.Files, info.TotalBytes)
		if info.Manifest.Description != "" {
			fmt.Printf("说明：%s\n", info.Manifest.Description)
		}
		for _, diag := range info.Diagnostics {
			fmt.Printf("诊断：%s\n", diag.String())
		}
		return nil
	case "install":
		if len(args) < 2 || len(args) > 3 {
			return fmt.Errorf("用法：jat install <插件包.jat> [目标插件根目录]")
		}
		targetRoot := ""
		if len(args) == 3 {
			targetRoot = args[2]
		} else {
			home, err := os.UserHomeDir()
			if err != nil {
				return fmt.Errorf("获取用户目录失败：%w", err)
			}
			targetRoot = filepath.Join(home, ".jagent", "plugins")
		}
		res, err := plugins.InstallPackage(args[1], targetRoot)
		if err != nil {
			return err
		}
		verb := "已安装"
		if res.Replaced {
			verb = "已更新"
		}
		fmt.Printf("%s %s@%s -> %s\n", verb, res.Name, res.Version, res.Dir)
		return nil
	default:
		return usageError()
	}
}

func defaultPackOutput(srcDir string) string {
	clean := filepath.Clean(strings.TrimSpace(srcDir))
	base := filepath.Base(clean)
	if base == "" || base == "." || base == string(filepath.Separator) {
		base = "plugin"
	}
	return base + plugins.PackageExt
}

func usageError() error {
	return fmt.Errorf("用法：\n  jat pack <插件目录> [输出文件.jat]\n  jat inspect <插件包.jat>\n  jat install <插件包.jat> [目标插件根目录]")
}
