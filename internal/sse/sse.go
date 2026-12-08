// Package sse 解析 server-sent events：事件名与若干 data 行，直到空行。
// 对话流与 MCP 的 HTTP 传输共用这一实现。
package sse

import (
	"bufio"
	"errors"
	"io"
	"strings"
)

// ErrStreamDone 在提供商发出终止事件后结束读取，避免服务器保持连接不关
// 而把回复挂住。调用方用它和真正的错误区分。
var ErrStreamDone = errors.New("stream done")

// Read 读取事件并忽略 id。
func Read(r io.Reader, handle func(event string, data []byte) error) error {
	return ReadWithID(r, func(event, _ string, data []byte) error {
		return handle(event, data)
	})
}

// ReadWithID 也报告每个事件的 id，MCP 的可续读流把它当游标。
func ReadWithID(r io.Reader, handle func(event, id string, data []byte) error) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	var event, id string
	var data strings.Builder
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if data.Len() > 0 {
				if err := handle(event, id, []byte(data.String())); err != nil {
					return err
				}
				data.Reset()
			}
			event = ""
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			event = value
		case "id":
			id = value
		case "data":
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(value)
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if data.Len() > 0 {
		return handle(event, id, []byte(data.String()))
	}
	return nil
}
