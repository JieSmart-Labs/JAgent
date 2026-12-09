// Package tools 实现内置的文件、命令与网页工具。
//
// 执行器是自由函数，工作区根目录作为参数传入，不依赖应用状态；审批与
// 分发由 internal/app 的 agent 与工具分发负责。
package tools

// ResultLimit 是工具结果回给模型的字节预算；命令输出按它保留。
const ResultLimit = 32 << 10
