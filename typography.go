package main

// 字号阶梯：正文 14，各角色在原阶梯上乘 0.9 并取整到整数。
// 每个常量都是文字实际绘制的字号；名字说明用途，调用处读到的是角色而不是数字。
//
//	11  13  14  16  18  20  32
const (
	textMeta     float32 = 11 // 说明文字、分类、提示
	textSmall    float32 = 13 // 密集界面文字、菜单行、胶囊按钮
	textBody     float32 = 14 // 导航、列表标题、编辑器
	textHeading  float32 = 16 // 对话框标题
	textSection  float32 = 18 // 分区标题、大号数字
	textWordmark float32 = 20 // 小号字标
	textDisplay  float32 = 32 // 空状态字标
)
