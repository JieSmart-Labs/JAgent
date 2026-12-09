//go:build darwin

package app

import (
	"errors"
	"os/exec"
	"strings"
)

// listRailOpeners 用 macOS 的 LaunchServices 查这个文件能被哪些应用打开，
// 并按系统给出的顺序返回，第一项是默认应用。查询走 osascript 的 JavaScript，
// 不额外装工具；系统没有对应程序时返回空清单。
func listRailOpeners(path string) ([]RailOpener, error) {
	const script = `function run(argv) {
	ObjC.import("AppKit");
	var ws = $.NSWorkspace.sharedWorkspace;
	var url = $.NSURL.fileURLWithPath(argv[0]);
	var out = [];
	var def = ws.URLForApplicationToOpenURL(url);
	var defPath = def ? def.path.js : "";
	var apps = ws.URLsForApplicationsToOpenURL(url);
	if (apps) {
		for (var i = 0; i < apps.count; i++) {
			var p = apps.objectAtIndex(i).path.js;
			var name = p.substring(p.lastIndexOf("/") + 1).replace(/\.app$/, "");
			out.push(name + "\t" + p + "\t" + (p === defPath ? "1" : "0"));
		}
	}
	return out.join("\n");
}`
	cmd := exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e", script, path)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var items []RailOpener
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 3 {
			continue
		}
		items = append(items, RailOpener{
			Name:    fields[0],
			Path:    fields[1],
			Default: fields[2] == "1",
		})
	}
	if len(items) == 0 {
		return nil, errors.New("系统没有注册能打开这个文件的应用")
	}
	return items, nil
}
