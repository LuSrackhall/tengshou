// Package appicon 提供桌面应用的品牌图标。appicon.png 是与网页 favicon、
// 顶栏标记同源的「一笔回环」设计（1024×1024 透明 PNG），作为 Wails
// application.Options.Icon 注入到 Dock / 窗口 / 任务栏。
package appicon

import _ "embed"

// PNG 是 1024×1024 品牌图标，Wails application.Options.Icon 使用。
//
//go:embed appicon.png
var PNG []byte
