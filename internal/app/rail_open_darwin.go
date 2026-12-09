//go:build darwin

package app

import (
	"encoding/base64"
	"errors"
	"os/exec"
	"strings"
)

// pickRailApplicationScript 是「其他方式打开」用的系统选择框：NSOpenPanel
// 限定可选 .app，与 Finder 右键「打开方式 → 其他…」弹的是同一个控件。选中
// 后打印应用路径，取消时 runModal 返回非 OK，脚本以非零退出。
const pickRailApplicationScript = `ObjC.import("AppKit");
var panel = $.NSOpenPanel.openPanel;
panel.setTitle("选择打开方式");
panel.setMessage("选择一个应用程序来打开这个文件。");
panel.setAllowsMultipleSelection(false);
panel.setCanChooseDirectories(false);
panel.setCanChooseFiles(true);
panel.setAllowedFileTypes($.NSArray.arrayWithObject("app"));
panel.setDirectoryURL($.NSURL.fileURLWithPath("/Applications"));
if (panel.runModal != $.NSModalResponseOK) {
	ObjC.import("Foundation");
	$.exit(1);
}
panel.URLs.objectAtIndex(0).path.js;`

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

// listRailOpenerIcons 取每个应用图标的 PNG，按应用路径返回。整批走一次
// osascript：逐个起进程会让菜单晚出现一大截。取不到的应用不出现在返回
// 值里，界面给个占位方块；整批失败返回 nil。图标取 64 像素 —— 菜单里按
// 16 点显示，四倍够覆盖到 4 倍屏，再大只是白占内存。
func listRailOpenerIcons(items []RailOpener) map[string][]byte {
	paths := make([]string, 0, len(items))
	for _, item := range items {
		if item.Path != "" {
			paths = append(paths, item.Path)
		}
	}
	if len(paths) == 0 {
		return nil
	}

	// 应用路径作为命令行参数传进去，不拼进脚本，免得路径里的引号破坏语法。
	// 用 lockFocus 把图标重绘到固定边长：直接缩放 NSImage 的 size 只改
	// 声明尺寸，TIFFRepresentation 还是原图，几十 KB 到几 MB 不等。
	const script = `function run(argv) {
	ObjC.import("AppKit");
	var ws = $.NSWorkspace.sharedWorkspace;
	var size = 64;
	var out = [];
	for (var i = 0; i < argv.length; i++) {
		var icon = ws.iconForFile(argv[i]);
		if (!icon) { continue; }
		var img = $.NSImage.alloc.initWithSize({width: size, height: size});
		img.lockFocus;
		icon.drawInRectFromRectOperationFraction(
			{origin: {x: 0, y: 0}, size: {width: size, height: size}},
			{origin: {x: 0, y: 0}, size: {width: 0, height: 0}},
			$.NSCompositingOperationSourceOver, 1.0);
		img.unlockFocus;
		var tiff = img.TIFFRepresentation;
		var rep = $.NSBitmapImageRep.imageRepWithData(tiff);
		var png = rep.representationUsingTypeProperties($.NSBitmapImageFileTypePNG, $());
		out.push(argv[i] + "\t" + png.base64EncodedStringWithOptions(0).js);
	}
	return out.join("\n");
}`
	args := append([]string{"-l", "JavaScript", "-e", script, "--"}, paths...)
	out, err := exec.Command("/usr/bin/osascript", args...).Output()
	if err != nil {
		return nil
	}

	icons := make(map[string][]byte, len(paths))
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		path, encoded, ok := strings.Cut(line, "\t")
		if !ok || encoded == "" {
			continue
		}
		png, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			continue
		}
		icons[path] = png
	}
	if len(icons) == 0 {
		return nil
	}
	return icons
}
