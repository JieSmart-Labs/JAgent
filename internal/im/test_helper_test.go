package im

import (
	"encoding/json"
	"io"
)

// jsonEncode 是测试里用的 JSON 编码，避免每个测试都写一遍。
func jsonEncode(w io.Writer, v any) error {
	return json.NewEncoder(w).Encode(v)
}
