package app_test

import (
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

// saveShot 把测试帧写成 PNG；视觉截图与 live 终端测试共用，因此不带
// build tag，单独加 -tags live 时也能编译。
func saveShot(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
